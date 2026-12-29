package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

func (k *kit) performance(query string) performanceView {
	k.t.Helper()
	code, body := k.do("GET", "/api/performance"+query, "")
	var v performanceView
	if err := json.Unmarshal([]byte(body), &v); code != http.StatusOK || err != nil {
		k.t.Fatalf("the performance%s = %d %s", query, code, body)
	}
	return v
}

// setupPerformance is a kamar as setupHistory has it, at a Tuesday, whose week began on 2026-12-21.
func setupPerformance(t *testing.T) *kit {
	k := setupHistory(t)
	k.t = t
	return k
}

// goodRound is a round that was approved at first, and cost usd.
func goodRound(usd float64) string {
	return fmt.Sprintf(`{"Agent":{"CostUSD":%g},"Gates":[{"OK":true}],"Review":{"findings":[]}}`, usd)
}

// endedWork writes a task that ended at, with its rounds, created when more says or an hour before, and keeps its measure as
// kamar does on opening the database.
func (k *kit) endedWork(id string, state store.State, at time.Time, rounds string, more map[string]any) {
	k.t.Helper()
	k.addRaw(id, state, `{"Rounds":[`+rounds+`]}`, at.Add(-time.Hour), more)
	k.exec(`UPDATE tasks SET finished_at = ?, first_started_at = started_at WHERE id = ?`, at.UTC().Format(time.RFC3339), id)
	if created, ok := more["created"].(time.Time); ok {
		k.exec(`UPDATE tasks SET created_at = ? WHERE id = ?`, created.UTC().Format(time.RFC3339), id)
	}
	k.remeasure()
}

func (k *kit) remeasure() {
	k.t.Helper()
	again, err := store.Open(k.s.Store.Folder() + "/kamar.db")
	if err != nil {
		k.t.Fatal(err)
	}
	again.Close()
}

func (v performanceView) week(day string) performanceWeek {
	for _, w := range v.Weeks {
		if w.Week == day {
			return w
		}
	}
	return performanceWeek{}
}

const (
	thisWeek = "2026-12-21"
	lastWeek = "2026-12-14"
)

func TestAWorkCountsInTheWeekItEnded(t *testing.T) {
	k := setupPerformance(t)
	// It was created and ended the week before, and its pull request went in on Monday.
	before := historyNow.AddDate(0, 0, -6)
	k.endedWork("00000001", store.Done, before, goodRound(2), pr("acme/api", 1))
	k.closed("acme/api", 1, "00000001", "kamar", "main", historyNow.AddDate(0, 0, -1))
	v := k.performance("")
	if v.Week != thisWeek || v.Now != thisWeek || len(v.Weeks) != performanceWeeks || v.Weeks[7].Week != thisWeek || v.Weeks[0].Week != "2026-11-02" || v.Before.Week != lastWeek {
		t.Errorf("the weeks are %+v, of %s and now %s, after %s", v.Weeks, v.Week, v.Now, v.Before.Week)
	}
	one := share{N: 1, Of: 1}
	if w := v.week(thisWeek); w.Untouched != one || w.First != one || w.Alone != (share{Of: 1}) || w.Cost == nil || *w.Cost != 2 {
		t.Errorf("this week is %+v", w)
	}
	if v.Before.Untouched.Of != 0 || v.Before.Cost != nil {
		t.Errorf("the week it was created in has %+v", v.Before)
	}
}

func TestWhatDidNotEndOrWasGivenUpOnDoesNotCount(t *testing.T) {
	k := setupPerformance(t)
	at := historyNow.Add(-time.Hour)
	k.endedWork("00000001", store.Done, at, goodRound(1), pr("acme/api", 1))
	k.exec(`INSERT INTO pulls (repo, number, pull, files, task_id, updated_at) VALUES ('acme/api', 1, '{"number":1,"state":"open"}', '[]', '00000001', '2026-12-22T10:00:00Z')`)
	if v := k.performance(""); v.week(thisWeek).Untouched.Of != 0 || v.Cost.USD != nil || len(v.Rows) != 0 {
		t.Errorf("one whose pull request is open counts: %+v", v.week(thisWeek))
	}
	// One cancelled, one closed on purpose: they only cost. The pull request of a person and that of a robot are no work.
	k.endedWork("00000002", store.Cancelled, at, goodRound(3), map[string]any{"stopped": `{"by":"user"}`})
	k.endedWork("00000003", store.Done, at, goodRound(5), pr("acme/api", 3))
	k.closed("acme/api", 3, "00000003", "kamar", "", at)
	k.closed("acme/api", 4, "", "ana", "main", at)
	k.closed("acme/api", 5, "", "dependabot[bot]", "main", at)
	v := k.performance("")
	if w := v.week(thisWeek); w.Untouched.Of != 0 || w.First.Of != 0 || w.Alone.Of != 0 || w.Cost == nil || *w.Cost != 8 {
		t.Errorf("this week is %+v", w)
	}
	if v.Cost.Works != 2 || *v.Cost.Median != 4 || len(v.Top) != 2 || v.Top[0].Task != "00000003" || len(v.Rows) != 1 || v.Rows[0].Untouched.Of != 0 {
		t.Errorf("the cost is %+v, the costliest %+v and the rows %+v", v.Cost, v.Top, v.Rows)
	}
}

func TestOneThatStoppedDidNotMakeItUntilItsPullRequestGoesIn(t *testing.T) {
	k := setupPerformance(t)
	k.endedWork("00000001", store.NeedsHuman, historyNow.AddDate(0, 0, -7), `{"Agent":{"CostUSD":1},"Gates":[{"OK":false}]}`, pr("acme/api", 1))
	k.exec(`INSERT INTO pulls (repo, number, pull, files, task_id, updated_at) VALUES ('acme/api', 1, '{"number":1,"state":"open"}', '[]', '00000001', '2026-12-22T10:00:00Z')`)
	if v := k.performance(""); v.week(lastWeek).Untouched != (share{Of: 1}) || v.week(lastWeek).Alone.Of != 0 {
		t.Errorf("while its pull request is open the week it stopped has %+v", v.week(lastWeek))
	}
	k.closed("acme/api", 1, "00000001", "kamar", "main", historyNow.Add(-time.Hour))
	v := k.performance("")
	if w := v.week(thisWeek); w.Untouched != (share{N: 1, Of: 1}) || w.First != (share{Of: 1}) || w.Alone != (share{Of: 1}) || v.week(lastWeek).Untouched.Of != 0 {
		t.Errorf("once it went in as it was, this week has %+v and the last %+v", w, v.week(lastWeek))
	}
	// The user told it something: it needed them.
	k.exec(`INSERT INTO task_messages (task, text, at, sender) VALUES ('00000001', 'Hurry', '2026-12-22T09:00:00Z', '')`)
	if w := k.performance("").week(thisWeek); w.Untouched != (share{Of: 1}) {
		t.Errorf("once the user said something, this week has %+v", w)
	}
}

func TestOnlyWhatTheUserSaysIsSteppingIn(t *testing.T) {
	k := setupPerformance(t)
	for i, told := range []string{"Kamar: the CI of your pull request failed", store.ComputerBack, "Make it blue", reason.DecisionsAgainst.Text() + "decisions it made"} {
		id := fmt.Sprintf("0000000%d", i+1)
		at := historyNow.Add(-time.Hour)
		k.endedWork(id, store.Done, at, goodRound(1)+`,{"Agent":{"CostUSD":2},"Told":"`+told+`"}`, pr("acme/web", i+1))
		k.closed("acme/web", i+1, id, "kamar", "main", at)
	}
	if err := k.s.Store.SetFlag(watch.MergedAlone+"00000001", "acme/web#1"); err != nil {
		t.Fatal(err)
	}
	v := k.performance("")
	if w := v.week(thisWeek); w.Untouched != (share{N: 3, Of: 4}) || w.First != (share{N: 4, Of: 4}) || w.Alone != (share{N: 1, Of: 4}) {
		t.Errorf("this week is %+v", w)
	}
	got := []string{}
	for _, p := range v.Cost.Parts {
		got = append(got, fmt.Sprintf("%s=%g", p.Part, p.USD))
	}
	if want := "build=6 fix=2 pull=2 asked=2"; strings.Join(got, " ") != want {
		t.Errorf("it went on %v, not %s", got, want)
	}
}

func TestAWeekStartsOnMondayInTheZoneOfKamarAlsoAsTheClocksChange(t *testing.T) {
	k := setupPerformance(t)
	if err := k.s.Config.Update(func(c *config.Config) error { c.Strange.Zone = "Europe/Madrid"; return nil }); err != nil {
		t.Fatal(err)
	}
	k.at(time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC))
	// The clocks went back on Sunday 25 October: Monday began at 23:00 in UTC, an hour later than the one before.
	k.endedWork("00000001", store.Failed, time.Date(2026, 10, 25, 22, 59, 0, 0, time.UTC), "", nil)
	k.endedWork("00000002", store.Failed, time.Date(2026, 10, 25, 23, 0, 0, 0, time.UTC), "", nil)
	k.endedWork("00000003", store.Failed, time.Date(2026, 10, 18, 22, 0, 0, 0, time.UTC), "", nil)
	k.endedWork("00000004", store.Failed, time.Date(2026, 10, 18, 21, 59, 0, 0, time.UTC), "", nil)
	v := k.performance("")
	for day, n := range map[string]int{"2026-10-26": 1, "2026-10-19": 2, "2026-10-12": 1} {
		if got := v.week(day).Untouched.Of; got != n {
			t.Errorf("the week of %s has %d works, not %d", day, got, n)
		}
	}
}

func TestFromAnIssueToProductionCountsTheWeekItsReleaseCarriesIt(t *testing.T) {
	k := setupPerformance(t)
	// Noted on 20 October, started two days later, at work for an hour, merged the day after and released in December.
	noted := time.Date(2026, 10, 20, 10, 0, 0, 0, time.UTC)
	merged := noted.Add(72 * time.Hour)
	k.endedWork("00000001", store.Done, noted.Add(49*time.Hour), goodRound(1), pr("acme/api", 1))
	k.exec(`UPDATE tasks SET created_at = '2026-10-22T09:00:00Z', first_started_at = '2026-10-22T10:00:00Z', worked = 3600, own_issue = 'KAM-1' WHERE id = '00000001'`)
	k.exec(`INSERT INTO own_issues (ref, title, project, created_at, edited) VALUES ('KAM-1', 'The issue', 'api', '2026-10-20T10:00:00Z', '2026-10-20T10:00:00Z')`)
	k.closed("acme/api", 1, "00000001", "kamar", "main", merged)
	if v := k.performance(""); v.week(thisWeek).Lead.N != 0 {
		t.Errorf("before its release, this week has %+v", v.week(thisWeek).Lead)
	}
	shipped := historyNow.Add(-2 * time.Hour)
	k.release("acme/api", "v1.0.0", shipped, 1)
	k.release("acme/api", "v1.0.1", shipped.Add(time.Hour), 1)
	v := k.performance("")
	want := lead{N: 1, Seconds: int64(shipped.Sub(noted) / time.Second), Stretch: stretchRelease, StretchSeconds: int64(shipped.Sub(merged) / time.Second)}
	if w := v.week(thisWeek); w.Lead != want || w.Untouched.Of != 0 {
		t.Errorf("this week has %+v, not %+v", w.Lead, want)
	}

	// acme/web ships each merge, and acme/shop with what goes into live, which only names the pull request that went there.
	at := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	k.endedWork("00000002", store.Done, at.Add(-time.Hour), goodRound(1), pr("acme/web", 2))
	k.closed("acme/web", 2, "00000002", "kamar", "main", at)
	if l := k.performance("").week(lastWeek).Lead; l.N != 1 || l.Seconds != 7200 || l.Stretch == stretchRelease {
		t.Errorf("where each merge ships, the week of the merge has %+v", l)
	}
	k.endedWork("00000003", store.Done, at.Add(-time.Hour), goodRound(1), pr("acme/shop", 3))
	k.exec(`UPDATE tasks SET source = ? WHERE id = '00000003'`, shopSource)
	k.closed("acme/shop", 3, "00000003", "kamar", "main", at)
	k.closed("acme/shop", 4, "", "ana", "live", historyNow.Add(-3*time.Hour))
	k.release("acme/shop", "#4", historyNow.Add(-3*time.Hour), 4)
	k.release("acme/shop", "#5", historyNow.Add(-time.Hour), 5)
	if l := k.performance("?project=shop").week(thisWeek).Lead; l.N != 1 || l.Stretch != stretchRelease || l.StretchSeconds != int64(historyNow.Add(-3*time.Hour).Sub(at)/time.Second) {
		t.Errorf("where a branch ships, the week of its release has %+v", l)
	}
}

func TestAWeekWithNothingSaysSo(t *testing.T) {
	k := setupPerformance(t)
	v := k.performance("")
	if len(v.Weeks) != performanceWeeks || v.Weeks[7].Untouched.Of != 0 || v.Weeks[7].Cost != nil || v.Weeks[7].Lead.N != 0 || v.Cost.USD != nil || v.Cost.Median != nil ||
		len(v.Rows) != 0 || len(v.Top) != 0 || len(v.Cost.Parts) != 0 || v.First != thisWeek {
		t.Errorf("with nothing done it says %+v", v)
	}
}

func TestThePageGoesByTheChosenWeekProjectAndRepository(t *testing.T) {
	k := setupPerformance(t)
	if err := k.s.Config.Update(func(c *config.Config) error {
		c.Repos[1].Project, c.Repos[2].Project = "site", "site"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	old := time.Date(2026, 9, 9, 10, 0, 0, 0, time.UTC)
	k.endedWork("00000001", store.Done, old, goodRound(1), pr("acme/web", 1))
	k.closed("acme/web", 1, "00000001", "kamar", "main", old)
	k.endedWork("00000002", store.Done, old, goodRound(2), pr("acme/docs", 2))
	k.closed("acme/docs", 2, "00000002", "kamar", "main", old)
	k.endedWork("00000003", store.Done, old, goodRound(4), pr("acme/gone", 3))
	k.closed("acme/gone", 3, "00000003", "kamar", "main", old)
	k.exec(`UPDATE tasks SET source = CASE id WHEN '00000001' THEN ? WHEN '00000002' THEN ? ELSE 'https://github.com/acme/gone.git' END`, webSource, docsSource)
	if err := k.s.Store.AddUsageRead(store.UsageRead{At: old, USD: 0.25}); err != nil {
		t.Fatal(err)
	}

	v := k.performance("?week=2026-09-10")
	if v.Week != "2026-09-07" || v.Weeks[7].Week != "2026-09-07" || v.Before.Week != "2026-08-31" || v.Now != thisWeek || v.First != "2026-09-07" {
		t.Errorf("a week out of the last eight gives %s, with %s last and %s before", v.Week, v.Weeks[7].Week, v.Before.Week)
	}
	if v.By != "project" || len(v.Rows) != 2 || v.Rows[0].Name != "site" || v.Rows[0].Untouched.Of != 2 || !v.Rows[1].Gone || *v.Rows[1].Cost != 4 || *v.Cost.USD != 7 {
		t.Errorf("by project it is %+v, and cost %v", v.Rows, v.Cost)
	}
	if v.Cost.Reads != 1 || v.Cost.ReadsUSD != 0.25 || !v.AloneOff {
		t.Errorf("the readings of the plan are %+v, and none merges alone: %v", v.Cost, v.AloneOff)
	}
	if v := k.performance("?week=2026-12-15"); v.Week != lastWeek || v.Weeks[7].Week != thisWeek {
		t.Errorf("one of the last eight moves them: %s, with %s last", v.Week, v.Weeks[7].Week)
	}
	if v := k.performance("?week=2030-01-01"); v.Week != thisWeek {
		t.Errorf("a week to come gives %s", v.Week)
	}

	v = k.performance("?project=site&week=2026-09-07")
	if v.By != "repo" || len(v.Rows) != 2 || v.Rows[0].Name != "acme/docs" || *v.Cost.USD != 3 || v.Cost.Reads != 0 {
		t.Errorf("of a project it is %+v, and cost %+v", v.Rows, v.Cost)
	}
	v = k.performance("?project=site&repo=acme/web&week=2026-09-07")
	if v.Repo != "acme/web" || len(v.Rows) != 2 || *v.Cost.USD != 1 || v.Weeks[7].Untouched.Of != 1 {
		t.Errorf("of a repository it is %q %+v, and cost %+v", v.Repo, v.Rows, v.Cost)
	}
	if v := k.performance("?project=api&repo=acme/web&week=2026-09-07"); v.Repo != "" || v.By != "" || len(v.Rows) != 0 {
		t.Errorf("a repository of another project filters by %q, with %+v", v.Repo, v.Rows)
	}
	if v := k.performance("?repo=acme/web&week=2026-09-07"); v.Repo != "" || *v.Cost.USD != 7 || v.Weeks[7].Untouched.Of != 3 || v.Cost.Reads != 1 {
		t.Errorf("with no project chosen, a repository filters by %q, with %+v and cost %+v", v.Repo, v.Weeks[7], v.Cost)
	}
	for _, bad := range []string{"?project=nope", "?week=soon"} {
		if code, body := k.do("GET", "/api/performance"+bad, ""); code != http.StatusBadRequest {
			t.Errorf("%s = %d %s", bad, code, body)
		}
	}
}

func TestAProjectWithOnlyWhatNeverStartedHasNoRow(t *testing.T) {
	k := setupPerformance(t)
	at := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	k.endedWork("00000001", store.Cancelled, at, "", nil)
	if v := k.performance(""); len(v.Rows) != 0 || v.Weeks[7].Untouched.Of != 0 {
		t.Errorf("what was given up on before it started has %+v", v.Rows)
	}
	k.endedWork("00000002", store.Cancelled, at, goodRound(2), nil)
	if v := k.performance(""); len(v.Rows) != 1 || v.Rows[0].Untouched.Of != 0 || *v.Rows[0].Cost != 2 {
		t.Errorf("what was given up on after it cost something has %+v", v.Rows)
	}
}

func TestThePageSaysThatMergingAloneIsOffOnlyWhereItIsEverywhere(t *testing.T) {
	k := setupPerformance(t)
	at := historyNow.Add(-time.Hour)
	k.endedWork("00000001", store.Done, at, goodRound(1), pr("acme/api", 1))
	k.closed("acme/api", 1, "00000001", "kamar", "main", at)
	if v := k.performance(""); !v.AloneOff || !v.Rows[0].Off {
		t.Error("with it off everywhere, the page does not say so")
	}
	if err := k.s.Config.Update(func(c *config.Config) error { c.Repos[1].AutoMerge = config.AutoMergeSafe; return nil }); err != nil {
		t.Fatal(err)
	}
	if v := k.performance(""); v.AloneOff || !v.Rows[0].Off || v.week(thisWeek).Alone != (share{Of: 1}) {
		t.Error("with it on in one, the page says it is off, or leaves out those where it is")
	}
	if v := k.performance("?project=api"); !v.AloneOff {
		t.Error("the project where it is off does not say so")
	}
	if err := k.s.Store.SetFlag(watch.MergedAlone+"00000001", "acme/api#1"); err != nil {
		t.Fatal(err)
	}
	if v := k.performance("?project=api"); v.AloneOff || v.week(thisWeek).Alone.N != 1 {
		t.Error("one went in alone, and the page says it is off")
	}
}

func TestEachWeekSaysWhatItsWorkInTheMiddleCost(t *testing.T) {
	k := setupPerformance(t)
	at := historyNow.Add(-time.Hour)
	for i, usd := range []float64{1, 2, 9} {
		k.endedWork(fmt.Sprintf("0000000%d", i+1), store.Failed, at, goodRound(usd), nil)
	}
	k.endedWork("00000004", store.Failed, at, "", nil)
	k.endedWork("00000005", store.Failed, at.AddDate(0, 0, -7), goodRound(4), nil)
	v := k.performance("")
	if w := v.week(thisWeek); w.Median == nil || *w.Median != 2 || *w.Median != *v.Cost.Median || w.Priced != 3 {
		t.Errorf("this week is %+v", w)
	}
	if w := v.week(lastWeek); w.Median == nil || *w.Median != 4 || w.Priced != 1 || *v.Before.Median != 4 {
		t.Errorf("the week before is %+v", w)
	}
	if w := v.week("2026-12-07"); w.Median != nil || w.Priced != 0 {
		t.Errorf("a week with nothing is %+v", w)
	}
}

func TestTheStepsOfAWeekAreTheAverageOfTheWorksKamarKeptThemOf(t *testing.T) {
	k := setupPerformance(t)
	timed := func(build, check, try, review time.Duration) string {
		return fmt.Sprintf(`{"Agent":{"CostUSD":1,"Duration":%d},"Gates":[{"OK":true,"Duration":%d}],"Trial":{"Duration":%d},"Review":{"Agent":{"Duration":%d},"findings":[]}}`,
			build*time.Minute, check*time.Minute, try*time.Minute, review*time.Minute)
	}
	at := historyNow.Add(-time.Hour)
	// One round, two rounds, one of before kamar kept how long they took, and one cancelled, which does not count.
	k.endedWork("00000001", store.Failed, at, timed(10, 4, 6, 8), nil)
	k.endedWork("00000002", store.Failed, at, timed(20, 4, 0, 8)+","+timed(10, 8, 2, 0), nil)
	k.endedWork("00000003", store.Failed, at, goodRound(1), nil)
	k.endedWork("00000004", store.Cancelled, at, timed(500, 500, 500, 500), nil)
	k.endedWork("00000005", store.Failed, at.AddDate(0, 0, -7), timed(3, 1, 0, 1), nil)
	k.endedWork("00000006", store.Failed, at.AddDate(0, 0, -14), goodRound(1), nil)
	k.remeasure()
	want := performanceSteps{Works: 2, Took: store.Took{Build: 20 * 60, Check: 8 * 60, Try: 4 * 60, Review: 8 * 60}}
	if got := k.performance("").Steps; got == nil || *got != want {
		t.Errorf("this week took %+v, not %+v", got, want)
	}
	if got := k.performance("?week=" + lastWeek).Steps; got == nil || got.Works != 1 || got.Build != 180 {
		t.Errorf("the week before took %+v", got)
	}
	if got := k.performance("?week=2026-12-07").Steps; got != nil {
		t.Errorf("a week whose works did not keep it took %+v", got)
	}
}

// TestThePerformanceReadsNoWholeReport takes the whole reports away: the page is the same without them.
func TestThePerformanceReadsNoWholeReport(t *testing.T) {
	k := setupPerformance(t)
	at := historyNow.Add(-time.Hour)
	k.endedWork("00000001", store.Done, at, goodRound(1)+`,{"Agent":{"CostUSD":2},"Told":"Make it blue"}`, pr("acme/web", 1))
	k.closed("acme/web", 1, "00000001", "kamar", "main", at)
	k.endedWork("00000002", store.Failed, at, `{"Agent":{"CostUSD":1,"Duration":60000000000}}`, nil)
	if v := k.performance(""); v.Steps == nil || v.Steps.Build != 60 {
		t.Errorf("with the whole reports, the steps are %+v", v.Steps)
	}
	_, want := k.do("GET", "/api/performance", "")
	k.exec(`ALTER TABLE tasks RENAME COLUMN report TO gone`)
	if code, got := k.do("GET", "/api/performance", ""); code != http.StatusOK || got != want {
		t.Errorf("without the whole reports the page is %d\n%s\nand with them\n%s", code, got, want)
	}
}

// TestMeasurePerformance says how long the page takes over 1,500 tasks that ended in its weeks, more than kamar has done
// in as many, and that it is under 200 ms. It runs only when asked with KAMAR_MEASURE_LISTS=1.
func TestMeasurePerformance(t *testing.T) {
	if os.Getenv("KAMAR_MEASURE_LISTS") == "" {
		t.Skip("KAMAR_MEASURE_LISTS=1 measures the page")
	}
	k := setupPerformance(t)
	report := reportJSON(t, longReport(3, 10_500))
	for i := range 1500 {
		id := fmt.Sprintf("%08d", i+1)
		at := historyNow.Add(-time.Duration(i) * time.Hour)
		k.addRaw(id, store.Done, report, at.Add(-time.Hour), pr("acme/api", i+1))
		k.closed("acme/api", i+1, id, "kamar", "main", at)
	}
	k.remeasure()
	if v := k.performance(""); v.Weeks[0].Untouched.Of < 100 {
		t.Fatalf("the first week has only %d works", v.Weeks[0].Untouched.Of)
	}
	if took := k.measured("/api/performance"); took > 200*time.Millisecond {
		t.Errorf("the page takes %v", took)
	}
}
