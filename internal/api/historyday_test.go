package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/store"
)

// dayWriter has the text of a day written by answer, and gives what it was told of each.
func (k *kit) dayWriter(answer func(in factory.DayInput) (factory.DayText, error)) *[]factory.DayInput {
	var asked []factory.DayInput
	k.s.DayWriter = func(_ context.Context, in factory.DayInput) (factory.DayText, error) {
		asked = append(asked, in)
		return answer(in)
	}
	return &asked
}

func (k *kit) due() {
	k.t.Helper()
	if err := k.s.writeDue(context.Background()); err != nil {
		k.t.Fatal(err)
	}
}

// aDay gives yesterday a work in two projects, and says it was about them.
func (k *kit) aDay() *[]factory.DayInput {
	k.t.Helper()
	at := historyNow.AddDate(0, 0, -1)
	k.ended("00000001", store.Done, at.Add(-time.Hour), map[string]any{"text": "Search with accents"})
	k.closed("acme/web", 5, "", "ann", "main", at)
	k.release("acme/web", "v3", at.Add(time.Hour), 5)
	return k.dayWriter(func(factory.DayInput) (factory.DayText, error) {
		return factory.DayText{Headline: "Search and prices", Summary: "The search finds more.",
			Projects: []factory.DayProject{{Name: "api", Headline: "Search", Summary: "It finds more."}},
			Topics:   []factory.DayTopic{{Name: "Search", Works: []string{"task:00000001"}}, {Name: "Gone", Works: []string{"task:00000009"}}},
			Works:    []factory.DaySaid{{Key: "task:00000001", Title: "The search takes accents", Says: "Also in plural."}}}, nil
	})
}

func TestTheTextOfADayIsWrittenOnceItIsOver(t *testing.T) {
	k := setupHistory(t)
	asked := k.aDay()
	// Until half an hour into the next day, GitHub may still tell of what merged at its end.
	k.at(historyNow.Add(-5*time.Hour + 29*time.Minute))
	if k.due(); len(*asked) != 0 {
		t.Fatalf("29 minutes after it was over it was written: %+v", *asked)
	}
	k.at(historyNow.Add(-5*time.Hour + 30*time.Minute))
	k.due()
	k.at(historyNow)
	k.due()
	k.due()
	if len(*asked) != 1 {
		t.Fatalf("it was written %d times", len(*asked))
	}
	in := (*asked)[0]
	if in.Day != "2026-12-21" || len(in.Works) != 2 || in.Works[0].Title != "Pull 5" || in.Works[1].Project != "api" || strings.Join(in.Else, "") != "Released v3 of acme/web" {
		t.Errorf("its agent was told %+v", in)
	}

	v := k.history("")
	day := v.Days[0]
	if day.About != "Search and prices" || v.Recent[12].About != day.About || day.Text == nil || day.Text.Summary != "The search finds more." || day.Asks {
		t.Errorf("the day says %+v, %+v", day.historyHead, day.Text)
	}
	if len(day.Text.Topics) != 1 || fmt.Sprint(day.Text.Topics[0]) != "{Search [task:00000001]}" {
		t.Errorf("its topics are %+v", day.Text.Topics)
	}
	for _, r := range day.Rows {
		if r.Key == "task:00000001" && (r.Short != "The search takes accents" || r.Gist != "Also in plural." || r.Title != "Search with accents") {
			t.Errorf("the work says %q, %q and %q", r.Short, r.Gist, r.Title)
		}
	}
	// It is found by either of its titles.
	for _, words := range []string{"takes", "with+accents"} {
		if got := keysOf(k.history("?q=" + words).Days); got != "task:00000001=done" {
			t.Errorf("by %s it finds %q", words, got)
		}
	}
	// With a project, what was written of it, and nothing of the others.
	if d := k.history("?project=api").Days[0]; d.About != "Search" || d.Text.Summary != "It finds more." {
		t.Errorf("of its project it says %+v, %+v", d.historyHead, d.Text)
	}
	if d := k.history("?project=web").Days[0]; d.About != "" || d.Text != nil {
		t.Errorf("of the other project it says %+v, %+v", d.historyHead, d.Text)
	}
}

func TestTheTextOfADayWaitsForThePlanAndForTheUser(t *testing.T) {
	k := setupHistory(t)
	asked := k.aDay()
	k.full()
	if k.due(); len(*asked) != 0 {
		t.Errorf("with the plan full it was written")
	}
	k.s.Tools.Pause = func() plan.Limits { return plan.Limits{} }
	if err := k.s.Store.SetPaused(true); err != nil {
		t.Fatal(err)
	}
	if k.due(); len(*asked) != 0 {
		t.Errorf("with kamar paused it was written")
	}
	// The user may still ask for it, of any day before today.
	if d := k.history("").Days[0]; !d.Asks {
		t.Errorf("a day with no text cannot be asked for: %+v", d)
	}
	for day, want := range map[string]int{"2026-12-22": http.StatusConflict, "yesterday": http.StatusBadRequest, "2026-12-21": http.StatusOK} {
		if code, body := k.do("POST", "/api/history/text", `{"day":"`+day+`"}`); code != want {
			t.Errorf("asking for %s = %d %s", day, code, body)
		}
	}
	waitFor(t, "its text", func() bool { return k.history("").Days[0].About != "" })
}

func TestTheTextOfADayThatFailsIsTriedAgainALittle(t *testing.T) {
	k := setupHistory(t)
	k.aDay()
	asked := k.dayWriter(func(factory.DayInput) (factory.DayText, error) { return factory.DayText{}, errors.New("it broke") })
	for hour := range 8 {
		k.at(historyNow.Add(time.Duration(hour) * 61 * time.Minute))
		k.due()
		k.due()
	}
	if len(*asked) != dayTries {
		t.Errorf("it was tried %d times", len(*asked))
	}
	if d := k.history("").Days[0]; !d.Asks || d.Text == nil || d.Text.Error != "it broke" || d.Top != "Pull 5" {
		t.Errorf("the day says %+v, %+v", d.historyHead, d.Text)
	}
}

func TestTheTextOfADayNoAgentCouldRunForSaysWhyAndIsTriedOnceOneCan(t *testing.T) {
	for want, err := range map[string]error{
		"plan":   factory.ErrPlanSpent,
		"claude": agent.ErrSignedOut,
	} {
		k := setupHistory(t)
		k.aDay()
		asked := k.dayWriter(func(factory.DayInput) (factory.DayText, error) { return factory.DayText{}, err })
		for hour := range dayTries + 2 {
			k.at(historyNow.Add(time.Duration(hour) * 61 * time.Minute))
			k.due()
		}
		if d := k.history("").Days[0]; d.Text == nil || d.Text.Why != want || !d.Asks {
			t.Errorf("after %v the day says %+v", err, d.Text)
		}
		if len(*asked) != dayTries+2 {
			t.Errorf("after %v it was tried %d times", err, len(*asked))
		}
	}
}

func TestAReportAndThePageItPublishedAreOneThing(t *testing.T) {
	k := setupHistory(t)
	k.ended("00000001", store.Done, historyNow.Add(-2*time.Hour), map[string]any{"text": "Compare the shops", "report_only": true})
	page := func(id, title string, at time.Time) {
		k.page(id, "00000001", "", 1, at)
		k.exec(`UPDATE pages SET title = ? WHERE id = ?`, title, id)
	}
	page("p1", "The shops in numbers", historyNow.Add(-time.Hour))
	page("p2", "The shops, a day later", historyNow.AddDate(0, 0, -1))
	v := k.history("")
	d := v.Days[0]
	if len(d.Rows) != 1 || d.Rows[0].Key != "task:00000001" || d.Rows[0].Page != "p1" || d.Reports != 1 || d.Things != 1 {
		t.Errorf("the day has %d reports in %+v", d.Reports, d.Rows)
	}
	if v.Days[1].Reports != 1 || v.Counts.Report != 2 {
		t.Errorf("the day it has a page alone has %d reports, and the two weeks %d", v.Days[1].Reports, v.Counts.Report)
	}
	if got := keysOf(k.history("?q=in+numbers").Days); got != "task:00000001=report" {
		t.Errorf("by the title of its page it finds %q", got)
	}
}

func TestADayTellsWhatKamarReviewedOfOthers(t *testing.T) {
	k := setupHistory(t)
	open := func(name string, number int) {
		if err := k.s.Store.SavePull(store.Pull{Repo: name, Pull: github.Pull{Number: number, Title: fmt.Sprintf("Pull %d", number), Author: "ann", State: "open", Base: "main",
			Updated: historyNow, URL: "https://github.com/" + name}}); err != nil {
			t.Fatal(err)
		}
	}
	review := func(name string, number int, state, result string, at time.Time) {
		k.exec(`INSERT INTO pull_reviews (repo, number, sha, base, task, ask, state, result, asked_at, ended_at) VALUES (?, ?, 'a', 'main', '', '{}', ?, ?, '', ?)`,
			name, number, state, result, at.Format(time.RFC3339))
	}
	open("acme/api", 8)
	open("acme/api", 9)
	asks := `{"verdict":"change","summary":"It loses the drafts.","findings":[{},{}]}`
	review("acme/api", 8, "done", asks, historyNow.AddDate(0, 0, -1))
	review("acme/api", 8, "done", asks, historyNow.Add(-2*time.Hour))
	review("acme/api", 8, "done", `{"verdict":"merge","summary":"All is well.","findings":[]}`, historyNow.Add(-time.Hour))
	review("acme/api", 9, "failed", "", historyNow.Add(-time.Hour))
	review("acme/gone", 1, "done", asks, historyNow.Add(-time.Hour))
	v := k.history("")
	var got []string
	for _, d := range v.Days {
		for _, r := range d.Rows {
			got = append(got, fmt.Sprintf("%s %s %s %q by %s: %s, %d, %s", d.Day, r.Type, r.Pull, r.Title, r.Author, r.Verdict, r.Findings, r.Gist))
		}
	}
	if got, want := strings.Join(got, "\n"), `2026-12-22 review acme/api#8 "Pull 8" by ann: merge, 0, All is well.`+"\n"+
		`2026-12-21 review acme/api#8 "Pull 8" by ann: change, 2, It loses the drafts.`; got != want {
		t.Errorf("the reviews are\n%s\nnot\n%s", got, want)
	}
	if v.Days[0].Reviews != 1 || v.Days[0].Works != 0 || len(k.history("?project=web").Days) != 0 {
		t.Errorf("the header says %+v", v.Days[0].historyHead)
	}
}

func TestAReportOfTheHistorySaysWhatItAnswersAndWhichScheduledTaskItIsOf(t *testing.T) {
	k := setupHistory(t)
	weekly := config.When{Kind: config.WhenWeek, Days: []string{"mon"}, At: "09:00"}
	sc, err := k.s.Store.AddSchedule(store.Schedule{Name: "Weekly look", Source: listSource, Text: "Look at it", When: weekly, Start: store.Auto, On: true, Next: historyNow})
	if err != nil {
		t.Fatal(err)
	}
	k.addRaw("00000001", store.Done, `{"Written":"# Weekly\n\nEight of ten were solved. The rest wait."}`, historyNow.Add(-2*time.Minute), map[string]any{"report_only": 1, "schedule": sc.ID})
	r := k.history("").Days[0].Rows[0]
	if r.Schedule != "Weekly look" || r.Gist != "Eight of ten were solved." {
		t.Errorf("the report says %q and %q", r.Schedule, r.Gist)
	}
}

func TestAWorkOfTheHistoryHasItsFirstCapture(t *testing.T) {
	k := setupHistory(t)
	report, _ := json.Marshal(factory.Report{Rounds: []factory.Round{{Number: 1}, {Number: 2}}})
	k.addRaw("00000001", store.Done, string(report), historyNow.Add(-2*time.Minute), nil)
	k.s.Data = t.TempDir()
	dir := factory.EvidenceDir(k.s.Data, "00000001", 1)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"log.txt", "the-page.png"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if r := k.history("").Days[0].Rows[0]; r.Image == nil || r.Image.URL != "/api/tasks/00000001/evidence/1/the-page.png" {
		t.Errorf("its capture is %+v", r.Image)
	}
}
