package api

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
	"github.com/17tayyy/kamar/internal/watch"
)

func (k *kit) history(query string) historyView {
	k.t.Helper()
	code, body := k.do("GET", "/api/history"+query, "")
	var v historyView
	if err := json.Unmarshal([]byte(body), &v); code != http.StatusOK || err != nil {
		k.t.Fatalf("the history%s = %d %s", query, code, body)
	}
	return v
}

func (k *kit) toRelease(query string) historyToReleaseView {
	k.t.Helper()
	code, body := k.do("GET", "/api/history/to-release"+query, "")
	var v historyToReleaseView
	if err := json.Unmarshal([]byte(body), &v); code != http.StatusOK || err != nil {
		k.t.Fatalf("what waits for a release%s = %d %s", query, code, body)
	}
	return v
}

// keysOf are the rows of days by their keys, in their order, each with how it ended.
func keysOf(days []historyDay) string {
	var out []string
	for _, d := range days {
		for _, r := range d.Rows {
			out = append(out, r.Key+"="+r.Kind)
		}
	}
	return strings.Join(out, " ")
}

const (
	webSource  = "https://github.com/acme/web.git"
	docsSource = "https://github.com/acme/docs.git"
	shopSource = "https://github.com/acme/shop.git"
)

// historyNow is noon in UTC, a Tuesday.
var historyNow = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

// setupHistory is a kamar at historyNow, in UTC, with a repository of each way to reach production: acme/api makes
// releases, acme/web ships each merge into main, acme/docs has no releases and acme/shop ships from the branch live.
func setupHistory(t *testing.T) *kit {
	t.Helper()
	k := setupLists(t)
	k.at(historyNow)
	yes := true
	if err := k.s.Config.Update(func(c *config.Config) error {
		c.Strange.Zone = "UTC"
		c.Repos = []config.Repo{{Source: listSource, Base: "main"}, {Source: webSource, Base: "main", Release: config.Release{OnMerge: &yes}},
			{Source: docsSource, Base: "main"}, {Source: shopSource, Base: "main", Release: config.Release{Branch: "live"}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return k
}

func (k *kit) at(now time.Time) { k.s.Now = func() time.Time { return now } }

// ended writes a task that ended at.
func (k *kit) ended(id string, state store.State, at time.Time, more map[string]any) {
	k.t.Helper()
	k.addRaw(id, state, "", at.Add(-2*time.Minute), more)
}

// pr is what a task has of its pull request.
func pr(name string, number int) map[string]any {
	return map[string]any{"pr_number": number, "pr_url": fmt.Sprintf("https://github.com/%s/pull/%d", name, number)}
}

// closed has kamar follow a pull request that closed at, merged into base unless it is empty.
func (k *kit) closed(name string, number int, task, author, base string, at time.Time) {
	k.t.Helper()
	p := github.Pull{Number: number, Title: fmt.Sprintf("Pull %d", number), Author: author, State: "closed", Base: base, Created: at.Add(-time.Hour), Updated: at.Add(72 * time.Hour),
		Closed: &at, URL: fmt.Sprintf("https://github.com/%s/pull/%d", name, number)}
	if p.Merged = &at; base == "" {
		p.Merged = nil
	}
	if err := k.s.Store.SavePull(store.Pull{Repo: name, TaskID: task, Pull: p, Files: []github.File{{Path: "a.go", Additions: 7, Deletions: 2}}}); err != nil {
		k.t.Fatal(err)
	}
}

func (k *kit) release(name, version string, at time.Time, pulls ...int) {
	k.t.Helper()
	if err := k.s.Store.SaveRelease(store.Release{Repo: name, Name: version, At: at, Pulls: pulls}); err != nil {
		k.t.Fatal(err)
	}
}

func (k *kit) exec(query string, args ...any) {
	k.t.Helper()
	if _, err := k.s.Store.DB().Exec(query, args...); err != nil {
		k.t.Fatal(err)
	}
}

func (k *kit) page(id, task, chat string, version int, at time.Time) {
	k.t.Helper()
	k.exec(`INSERT INTO pages (id, title, task, chat, version, created_at, updated_at) VALUES (?, 'The page', ?, ?, ?, ?, ?)`, id, task, chat, version,
		at.AddDate(0, 0, -9).Format(time.RFC3339Nano), at.Format(time.RFC3339Nano))
}

func TestTheHistoryTellsHowEachThingEndedAndInWhichFilterItIs(t *testing.T) {
	k := setupHistory(t)
	n := 0
	// next is a time of today, each before the last.
	next := func() time.Time { n++; return historyNow.Add(-time.Duration(n) * time.Minute) }
	merged := func(id, name string, number int, base string, state store.State) {
		at := next()
		k.ended(id, state, at.Add(-time.Hour), pr(name, number))
		k.closed(name, number, id, "kamar", base, at)
	}
	merged("00000002", "acme/api", 2, "main", store.Done)
	merged("00000003", "acme/api", 3, "feature", store.Done)
	merged("00000004", "acme/web", 4, "main", store.Done)
	merged("00000005", "acme/web", 5, "feature", store.Done)
	merged("00000006", "acme/docs", 6, "main", store.Done)
	merged("00000008", "acme/shop", 8, "main", store.Done)
	merged("00000009", "acme/api", 9, "", store.Done)
	merged("00000010", "acme/web", 10, "main", store.Cancelled)
	// These did not make it, and somebody merged them after.
	merged("00000024", "acme/web", 24, "main", store.Failed)
	merged("00000025", "acme/api", 25, "main", store.NotDone)
	merged("00000026", "acme/docs", 26, "main", store.Failed)
	k.exec(`UPDATE tasks SET error = 'it broke' WHERE id IN ('00000024', '00000025', '00000026')`)
	k.ended("00000011", store.Failed, next(), map[string]any{"error": "it broke"})
	k.ended("00000012", store.NotDone, next(), nil)
	k.ended("00000013", store.NeedsHuman, next(), nil)
	k.ended("00000014", store.Done, next(), map[string]any{"report_only": 1})
	k.ended("00000015", store.Done, next(), nil)
	k.ended("00000016", store.Cancelled, next(), map[string]any{"stopped": `{"by":"user","name":"phone","at":"2026-12-22T11:00:00Z","reason":"not now"}`})
	k.ended("00000017", store.Cancelled, next(), nil)
	k.ended("00000018", store.Cancelled, next(), map[string]any{"stopped": `{"by":"kamar","name":"worker","at":"2026-12-22T11:00:00Z","reason":"it went off"}`})
	// None of these ended: one has its pull request open, one its own just opened and not read yet, and the others go on.
	k.ended("00000019", store.Done, next(), pr("acme/api", 19))
	k.pull(19, "00000019", "abc")
	k.ended("00000020", store.Done, next(), pr("acme/api", 20))
	k.ended("00000021", store.Running, next(), nil)
	k.ended("00000022", store.Waiting, next(), nil)
	k.ended("00000023", store.Queued, next(), nil)
	k.closed("acme/api", 30, "", "ann", "main", next())
	k.closed("acme/web", 31, "", "ann", "main", next())
	k.closed("acme/docs", 32, "", "ann", "main", next())
	k.closed("acme/api", 33, "", "ann", "", next())
	k.closed("acme/gone", 34, "", "ann", "main", next())
	k.page("page0001", "00000014", "", 3, next())
	// Those released went in before the ones that wait.
	merged("00000001", "acme/api", 1, "main", store.Done)
	merged("00000007", "acme/shop", 7, "live", store.Done)
	k.release("acme/api", "v1", historyNow, 1)
	k.release("acme/shop", "#7", historyNow.Add(-time.Duration(n)*time.Minute), 7)

	want := map[string]string{
		"production": "task:00000004 task:00000010 task:00000024 pull:acme/web#31 task:00000001 task:00000007",
		"to_release": "task:00000002 task:00000008 task:00000025 pull:acme/api#30",
		"failed":     "task:00000011 task:00000012 task:00000013 task:00000018",
		"report":     "task:00000014 page:page0001",
		"cancelled":  "task:00000016 task:00000017 pull:acme/api#33 task:00000009",
		// Only in the whole history.
		"merged": "task:00000003 task:00000005 task:00000006 task:00000026 pull:acme/docs#32",
		"done":   "task:00000015",
	}
	kinds := map[string]string{}
	for kind, keys := range want {
		for key := range strings.FieldsSeq(keys) {
			kinds[key] = kind
		}
	}
	all := k.history("")
	if len(all.Days) != 1 || all.Days[0].Day != "2026-12-22" {
		t.Fatalf("the days are %+v", all.Days)
	}
	seen := 0
	for _, r := range all.Days[0].Rows {
		if r.Type == rowRelease {
			continue
		}
		seen++
		if r.Kind == historyCancelled || kinds[r.Key] != r.Kind {
			t.Errorf("%s ended %q, not %q", r.Key, r.Kind, kinds[r.Key])
		}
	}
	if whole := len(kinds) - 4; seen != whole {
		t.Errorf("the whole history has %d rows, not %d: %s", seen, whole, keysOf(all.Days))
	}
	counts := map[string]int{"production": all.Counts.Production, "to_release": all.Counts.ToRelease, "failed": all.Counts.Failed, "report": all.Counts.Report, "cancelled": all.Counts.Cancelled}
	for filter, n := range counts {
		var got []string
		for _, d := range k.history("?filter=" + filter).Days {
			for _, r := range d.Rows {
				got = append(got, r.Key)
			}
		}
		if strings.Join(got, " ") != want[filter] || n != len(got) {
			t.Errorf("%s has, and counts %d,\n%s\nnot\n%s", filter, n, strings.Join(got, " "), want[filter])
		}
	}
	by := map[string]historyRow{}
	for _, d := range k.history("?filter=cancelled").Days {
		for _, r := range d.Rows {
			by[r.Key] = r
		}
	}
	if r := by["task:00000016"]; r.By == nil || r.By.By != store.StopByUser || r.By.Name != "phone" || r.Why != "not now" {
		t.Errorf("what a person cancelled says %+v by %+v", r, r.By)
	}
	if r := by["task:00000017"]; r.By != nil || r.Why != "" {
		t.Errorf("what nobody knows who cancelled says %+v by %+v", r, r.By)
	}
	// The board says the same of what went in, and of what did not make it.
	cards := map[string]boardEnded{}
	for _, c := range k.board("").Ended {
		cards[c.Task] = c
		kind := kinds["task:"+c.Task]
		if c.Task == "" {
			kind = kinds["pull:"+c.Pull]
		}
		if (c.Kind == endedProduction) != (kind == historyProduction) || (c.Kind == endedFailed) != (kind == historyFailed) || c.Kind == endedMerged && kind != historyToRelease && kind != historyMerged {
			t.Errorf("the board says %s%s is %s, and the history %s", c.Task, c.Pull, c.Kind, kind)
		}
	}
	for id, kind := range map[string]string{"00000024": endedProduction, "00000025": endedMerged, "00000026": endedMerged} {
		if c := cards[id]; c.Kind != kind || c.Why != "" || c.WhyCode != "" || c.CanGoOn || c.Ended == nil {
			t.Errorf("the card of %s, merged after it failed, is %+v, not %s", id, c, kind)
		}
	}
}

func TestEachThingIsOnTheDayItMergedOrElseEnded(t *testing.T) {
	k := setupHistory(t)
	day := func(ago int) time.Time { return historyNow.AddDate(0, 0, -ago) }
	// Done four days ago, merged two days ago and released today.
	k.ended("00000001", store.Done, day(4), pr("acme/api", 1))
	k.closed("acme/api", 1, "00000001", "kamar", "main", day(2))
	k.release("acme/api", "v1", day(0), 1)
	// Its pull request closed with no merge: the day it ended.
	k.ended("00000002", store.Done, day(4), pr("acme/api", 2))
	k.closed("acme/api", 2, "00000002", "kamar", "", day(1))
	k.closed("acme/api", 3, "", "ann", "", day(5))
	// It went on, and failed yesterday: once, by its last end.
	k.addRaw("00000004", store.Failed, "", day(6), nil)
	k.exec(`UPDATE tasks SET finished_at = ? WHERE id = '00000004'`, day(1).Format(time.RFC3339))
	// These went on with what the user asked after their pull request merged, and did not make it: the day they last ended, not
	// the one it merged.
	for number, state := range map[int]store.State{5: store.Failed, 6: store.NeedsHuman, 7: store.NotDone} {
		id := fmt.Sprintf("%08d", number)
		k.ended(id, state, day(1), pr("acme/api", number))
		k.closed("acme/api", number, id, "kamar", "main", day(3))
		k.replied(id, store.Failed, store.ByUser, 2, day(2).Format(time.RFC3339))
	}
	// And these did not make it, and their pull request merged days after: the day it merged.
	for number, state := range map[int]store.State{8: store.Failed, 9: store.NotDone} {
		id := fmt.Sprintf("%08d", number)
		k.ended(id, state, day(3), pr("acme/api", number))
		k.closed("acme/api", number, id, "kamar", "main", day(1))
	}
	k.page("page0001", "", "", 2, day(3))
	got := map[string]string{}
	for _, query := range []string{"", "?filter=cancelled"} {
		for _, d := range k.history(query).Days {
			for _, r := range d.Rows {
				if got[r.Key] != "" {
					t.Errorf("%s is twice, on %s and %s", r.Key, got[r.Key], d.Day)
				}
				got[r.Key] = d.Day
			}
		}
	}
	want := map[string]string{"task:00000001": "2026-12-20", "release:acme/api@v1": "2026-12-22", "task:00000002": "2026-12-18", "pull:acme/api#3": "2026-12-17",
		"task:00000004": "2026-12-21", "task:00000005": "2026-12-21", "task:00000006": "2026-12-21", "task:00000007": "2026-12-21",
		"task:00000008": "2026-12-21", "task:00000009": "2026-12-21", "page:page0001": "2026-12-19"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("the days are\n%v\nnot\n%v", got, want)
	}
	recent := k.history("").Recent
	if first, last := recent[historyRecent-4], recent[historyRecent-2]; first.Works != 0 || last.Works != 6 || last.Failed != 4 || k.board("").EndedYesterday != 6 {
		t.Errorf("the first of their two days has %+v, the last %+v, and the board says %d ended", first, last, k.board("").EndedYesterday)
	}
	// Once it goes on it has not ended.
	if err := k.s.Store.Answer("00000004", "try again"); err != nil {
		t.Fatal(err)
	}
	if got := keysOf(k.history("?day=2026-12-21&q=number+4").Days); got != "" {
		t.Errorf("a task that goes on is still told: %s", got)
	}
}

func TestTheDaysOfTheHistoryChangeWhereTheUserIs(t *testing.T) {
	k := setupHistory(t)
	if err := k.s.Config.Update(func(c *config.Config) error { c.Strange.Zone = "Asia/Tokyo"; return nil }); err != nil {
		t.Fatal(err)
	}
	// Midnight in Tokyo is 15:00 in UTC.
	midnight := time.Date(2026, 12, 22, 15, 0, 0, 0, time.UTC)
	k.ended("00000001", store.Done, midnight, nil)
	k.ended("00000002", store.Done, midnight.Add(-time.Second), nil)
	k.closed("acme/web", 3, "", "ann", "main", midnight)
	k.closed("acme/web", 4, "", "ann", "main", midnight.Add(-time.Nanosecond))
	k.at(midnight.Add(time.Hour))
	v := k.history("")
	if len(v.Days) != 2 || v.Days[0].Day != "2026-12-23" || v.Days[1].Day != "2026-12-22" {
		t.Fatalf("the days are %+v", v.Days)
	}
	if got, want := keysOf(v.Days[:1]), "pull:acme/web#3=production task:00000001=done"; got != want {
		t.Errorf("today has %s, not %s", got, want)
	}
	if got, want := keysOf(v.Days[1:]), "pull:acme/web#4=production task:00000002=done"; got != want {
		t.Errorf("yesterday has %s, not %s", got, want)
	}
	if n := k.board("").EndedYesterday; n != 2 {
		t.Errorf("the board says %d ended yesterday, not 2", n)
	}
	k.at(midnight.Add(-time.Hour))
	if v := k.history(""); v.Days[0].Day != "2026-12-22" || v.Recent[historyRecent-1].Day != "2026-12-22" {
		t.Errorf("before midnight today is %s", v.Days[0].Day)
	}
}

// The clocks of Chile go forward at midnight: 2026-09-06 starts there at one, 04:00 in UTC.
func TestADayWithNoMidnightIsADayLikeAnyOther(t *testing.T) {
	k := setupHistory(t)
	if err := k.s.Config.Update(func(c *config.Config) error { c.Strange.Zone = "America/Santiago"; return nil }); err != nil {
		t.Fatal(err)
	}
	starts := time.Date(2026, 9, 6, 4, 0, 0, 0, time.UTC)
	k.ended("00000001", store.Done, starts.Add(-time.Second), nil)
	k.ended("00000002", store.Done, starts, nil)
	k.ended("00000003", store.Failed, starts.Add(22*time.Hour), nil)
	k.ended("00000004", store.Done, starts.Add(23*time.Hour), nil)
	k.ended("00000005", store.Done, starts.Add(48*time.Hour), nil)
	days := map[string]string{"2026-09-05": "task:00000001=done", "2026-09-06": "task:00000003=failed task:00000002=done", "2026-09-07": "task:00000004=done", "2026-09-08": "task:00000005=done"}
	// The day itself, the one after, and with the day the clocks change as the last of two weeks.
	for now, last := range map[time.Time]string{starts.Add(22 * time.Hour): "2026-09-06", starts.Add(24 * time.Hour): "2026-09-07", starts.Add(50 * time.Hour): "2026-09-08", starts.AddDate(0, 0, 13).Add(time.Hour): "2026-09-19"} {
		k.at(now)
		v := k.history("?days=31")
		if len(v.Recent) != historyRecent || v.Recent[historyRecent-1].Day != last {
			t.Fatalf("on %s the last two weeks are %+v", last, v.Recent)
		}
		day, _ := time.Parse(time.DateOnly, last)
		for i, b := range v.Recent {
			if want := day.AddDate(0, 0, i+1-historyRecent).Format(time.DateOnly); b.Day != want {
				t.Errorf("on %s bar %d is of %s, not %s", last, i, b.Day, want)
			}
		}
		for _, d := range v.Days {
			if got := keysOf([]historyDay{d}); d.Day <= last && got != days[d.Day] {
				t.Errorf("on %s, %s has %s, not %s", last, d.Day, got, days[d.Day])
			}
		}
		if b := k.board("").EndedYesterday; b != v.Recent[historyRecent-2].Works {
			t.Errorf("on %s the board says %d ended yesterday, and the history %d", last, b, v.Recent[historyRecent-2].Works)
		}
	}
	for day, want := range days {
		if v := k.history("?day=" + day); len(v.Days) != 1 || v.Days[0].Day != day || keysOf(v.Days) != want {
			t.Errorf("%s is %+v, not %s", day, v.Days, want)
		}
	}
	if got, want := keysOf(k.history("?before=2026-09-07").Days), days["2026-09-06"]+" "+days["2026-09-05"]; got != want {
		t.Errorf("before the 7th there is %s, not %s", got, want)
	}
	if got, want := keysOf(k.history("?before=2026-09-06").Days), days["2026-09-05"]; got != want {
		t.Errorf("before the 6th there is %s, not %s", got, want)
	}
}

func TestADayStartsAtItsFirstMoment(t *testing.T) {
	for _, zone := range []string{"UTC", "Europe/Madrid", "America/Santiago", "America/Havana", "Atlantic/Azores", "Asia/Beirut", "Africa/Cairo", "America/Asuncion", "America/Sao_Paulo", "Australia/Lord_Howe", "Asia/Tokyo"} {
		loc, err := time.LoadLocation(zone)
		if err != nil {
			t.Fatal(err)
		}
		for d := time.Date(2016, 1, 1, 0, 0, 0, 0, time.UTC); d.Year() < 2028; d = d.AddDate(0, 0, 1) {
			at := startOf(d, loc)
			if !dateOf(at, loc).Equal(d) || !dateOf(at.Add(-time.Nanosecond), loc).Equal(d.AddDate(0, 0, -1)) {
				t.Errorf("in %s, %s starts at %s", zone, d.Format(time.DateOnly), at)
			}
		}
	}
}

func TestATaskThatFailedAndWasMergedAfterWentIn(t *testing.T) {
	k := setupHistory(t)
	yesterday := historyNow.AddDate(0, 0, -1)
	k.closed("acme/api", 1, "", "ann", "main", yesterday.AddDate(0, 0, -9))
	k.release("acme/api", "v1", yesterday.AddDate(0, 0, -9), 1)
	for number, state := range map[int]store.State{2: store.Failed, 3: store.NotDone, 4: store.NeedsHuman} {
		id := fmt.Sprintf("%08d", number)
		more := pr("acme/api", number)
		more["error"] = "it broke"
		k.ended(id, state, yesterday.AddDate(0, 0, -3), more)
		k.closed("acme/api", number, id, "kamar", "main", yesterday.Add(-time.Duration(number)*time.Minute))
	}
	// This one went on with what the user asked after it merged, and failed.
	k.ended("00000005", store.Failed, yesterday, pr("acme/api", 5))
	k.replied("00000005", store.Failed, store.ByUser, 2, yesterday.Add(-time.Hour).Format(time.RFC3339))
	k.closed("acme/api", 5, "00000005", "kamar", "main", yesterday.AddDate(0, 0, -2))
	says := func(kind string) {
		t.Helper()
		v := k.history("")
		want := fmt.Sprintf("task:00000005=failed task:00000002=%s task:00000003=%[1]s task:00000004=%[1]s", kind)
		if got := keysOf(v.Days[len(v.Days)-2 : len(v.Days)-1]); got != want {
			t.Errorf("yesterday has %s, not %s", got, want)
		}
		if b := v.Recent[historyRecent-2]; b.Works != 4 || b.Failed != 1 || v.Counts.Failed != 1 || k.board("").EndedYesterday != 4 {
			t.Errorf("yesterday is %+v, with %d failed in all", b, v.Counts.Failed)
		}
		for _, d := range v.Days {
			for _, r := range d.Rows {
				if r.Kind == kind && (r.Why != "" || r.WhyCode != "") {
					t.Errorf("%s went in, and says %q", r.Key, r.Why)
				}
			}
		}
	}
	says("to_release")
	var got []string
	list := k.toRelease("")
	for _, r := range list.Repos[0].Rows {
		got = append(got, r.Key)
	}
	if got, want := strings.Join(got, " "), "task:00000002 task:00000003 task:00000004 pull:acme/api#5"; got != want || list.Count != 4 || k.history("").Counts.ToRelease != 4 {
		t.Errorf("%d wait for a release: %s, not %s", list.Count, got, want)
	}
	k.release("acme/api", "v2", historyNow, 2, 3, 4, 5)
	says("production")
	if n := k.history("").Counts.Production; n != 4 {
		t.Errorf("%d are in production, not 4", n)
	}
	// Nor has the board those merged before today, however long ago: only the one that failed after.
	k.ended("00000006", store.Failed, historyNow.AddDate(0, 0, -30), pr("acme/api", 6))
	k.closed("acme/api", 6, "00000006", "kamar", "main", historyNow.AddDate(0, 0, -20))
	var cards []string
	for _, c := range k.board("").Ended {
		cards = append(cards, c.Task+"="+c.Kind)
	}
	if got, want := strings.Join(cards, " "), "00000005=failed"; got != want {
		t.Errorf("the board has %s, not %s", got, want)
	}
}

func TestADayWithNothingIsOnlyInTheLastTwoWeeks(t *testing.T) {
	k := setupHistory(t)
	if v := k.history(""); len(v.Days) != 0 || len(v.Recent) != historyRecent || v.Next != "" {
		t.Errorf("a history with nothing = %+v", v)
	}
	k.ended("00000001", store.Done, historyNow, nil)
	k.ended("00000002", store.Done, historyNow.AddDate(0, 0, -2), nil)
	v := k.history("")
	if len(v.Days) != 2 || v.Days[1].Day != "2026-12-20" {
		t.Errorf("the days are %+v", v.Days)
	}
	if len(v.Recent) != historyRecent || v.Recent[0].Day != "2026-12-09" || !reflect.DeepEqual(v.Recent[12], historyHead{Day: "2026-12-21"}) || v.Recent[13].Works != 1 {
		t.Errorf("the last two weeks are %+v", v.Recent)
	}
	one := k.history("?day=2026-12-21")
	if len(one.Days) != 1 || !reflect.DeepEqual(one.Days[0].historyHead, historyHead{Day: "2026-12-21"}) || one.Days[0].Rows == nil || len(one.Days[0].Rows) != 0 {
		t.Errorf("the day with nothing = %+v", one.Days)
	}
}

// busyDay gives yesterday something of each kind that counts or does not, and says what its header is.
func (k *kit) busyDay() historyHead {
	k.t.Helper()
	at := historyNow.AddDate(0, 0, -1)
	spent := func(usd float64) string {
		return reportJSON(k.t, factory.Report{Rounds: []factory.Round{{Number: 1, Agent: agent.Result{Subtype: "success", CostUSD: usd}}, {Number: 2}},
			Changes: []repo.Change{{Path: "a.go", Additions: 30, Deletions: 4}, {Path: "b.go", Additions: 1}}})
	}
	finish := func(state store.State, usd float64) string {
		t := k.add(store.Task{Text: "Costs " + fmt.Sprint(usd)})
		if err := k.s.Store.Start(t.ID); err != nil {
			k.t.Fatal(err)
		}
		if state == store.Cancelled {
			if _, err := k.s.Store.Cancel(t.ID, store.Stop{By: store.StopByUser}); err != nil {
				k.t.Fatal(err)
			}
		}
		if err := k.s.Store.Finish(t.ID, state, json.RawMessage(spent(usd)), ""); err != nil {
			k.t.Fatal(err)
		}
		k.exec(`UPDATE tasks SET finished_at = ?, worked = 90, ran_on = 'desk' WHERE id = ?`, at.Format(time.RFC3339), t.ID)
		return t.ID
	}
	alone := finish(store.Done, 1.5)
	if err := k.s.Store.SetPR(alone, 1, "https://github.com/acme/api/pull/1"); err != nil {
		k.t.Fatal(err)
	}
	if err := k.s.Store.SetFlag(watch.MergedAlone+alone, "acme/api#1"); err != nil {
		k.t.Fatal(err)
	}
	k.closed("acme/api", 1, alone, "kamar", "main", at)
	k.exec(`UPDATE tasks SET worked = 120 WHERE id = ?`, alone)
	finish(store.Failed, 0.25)
	finish(store.Done, 0)
	finish(store.Cancelled, 8)
	k.ended("00000004", store.Done, at, map[string]any{"report_only": 1})
	k.closed("acme/web", 5, "", "ann", "main", at)
	k.closed("acme/web", 6, "", "ann", "", at)
	k.closed("acme/web", 7, "", "dependabot[bot]", "main", at)
	k.page("page0001", "00000004", "", 1, at)
	k.release("acme/api", "v1", at)
	cost := 1.75
	return historyHead{Day: "2026-12-21", Works: 5, Alone: 1, Failed: 1, Cost: &cost, Merged: 2, Reports: 2, Versions: []string{"v1"}, Things: 8, Worked: 300,
		Additions: 100, Deletions: 14, Projects: []string{"api", "web"}, Top: "Costs 1.5"}
}

func sameHead(a, b historyHead) bool {
	// Which of them have no cost is of another test.
	a.Unpriced, b.Unpriced = 0, 0
	return reflect.DeepEqual(a, b)
}

func TestTheHeaderOfADayCountsItsWorksWhateverFilterIsOn(t *testing.T) {
	k := setupHistory(t)
	want := k.busyDay()
	for _, query := range []string{"", "?filter=failed", "?filter=cancelled", "?q=pull+5", "?repo=acme/web", "?day=2026-12-21&filter=report"} {
		v := k.history(query)
		if len(v.Days) != 1 || !sameHead(v.Days[0].historyHead, want) || !sameHead(v.Recent[12], want) {
			t.Errorf("%s: the header is %+v and the bar %+v, not %+v", query, v.Days, v.Recent[12], want)
		}
	}
	if v := k.history("?project=web"); v.Days[0].Works != 1 || v.Days[0].Cost != nil {
		t.Errorf("the header of a project is %+v", v.Days[0].historyHead)
	}
	costs := map[string]string{}
	for _, r := range k.history("").Days[0].Rows {
		if r.Type != rowWork {
			if r.Cost != nil || r.Rounds != 0 || r.Worked != 0 {
				t.Errorf("a row of no task has rounds, time or cost: %+v", r)
			}
			continue
		}
		costs[r.Title] = "none"
		if r.Cost != nil {
			costs[r.Title] = fmt.Sprint(*r.Cost)
		}
		if r.Title == "Costs 1.5" && (!r.Alone || r.Rounds != 2 || r.Additions != 31 || r.Deletions != 4 || r.Worked != 120 || r.Machine != "desk" || r.Pull != "acme/api#1" || r.Project != "api" || r.Repo != "acme/api") {
			t.Errorf("the row of a task says %+v", r)
		}
	}
	if want := map[string]string{"Costs 1.5": "1.5", "Costs 0.25": "0.25", "Costs 0": "none", "Do number 4": "none"}; fmt.Sprint(costs) != fmt.Sprint(want) {
		t.Errorf("the costs are %v, not %v", costs, want)
	}
}

func TestTheBoardAndTheHistorySayTheSameOfYesterday(t *testing.T) {
	k := setupHistory(t)
	want := k.busyDay()
	for _, project := range []string{"", "api", "web", "docs"} {
		query := ""
		if project != "" {
			query = "?project=" + project
		}
		b, h := k.board(query), k.history(query)
		if b.EndedYesterday != h.Recent[historyRecent-2].Works {
			t.Errorf("%q: the board says %d ended yesterday, and the history %d", project, b.EndedYesterday, h.Recent[historyRecent-2].Works)
		}
		if project == "" && (b.EndedYesterday != want.Works || b.YesterdayBy["api"] != 4 || b.YesterdayBy["web"] != 1) {
			t.Errorf("yesterday ended %d, by project %v", b.EndedYesterday, b.YesterdayBy)
		}
	}
}

func TestTheDaysBeforeNeitherRepeatNorSkipAnything(t *testing.T) {
	k := setupHistory(t)
	// The clocks of Madrid went back on October 25th, a day of 25 hours.
	if err := k.s.Config.Update(func(c *config.Config) error { c.Strange.Zone = "Europe/Madrid"; return nil }); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	// Every 7 hours for 100 days, but for 40 days with nothing in the middle.
	for i, at := 0, historyNow; at.After(historyNow.AddDate(0, 0, -100)); i, at = i+1, at.Add(-7*time.Hour) {
		if ago := historyNow.Sub(at); ago > 20*24*time.Hour && ago < 60*24*time.Hour {
			continue
		}
		switch id := fmt.Sprintf("%08d", i+1); i % 4 {
		case 0:
			k.ended(id, store.Done, at, nil)
			want["task:"+id] = true
		case 1:
			// Merged long after it ended.
			k.ended(id, store.Done, at.AddDate(0, 0, -30), pr("acme/web", i+1))
			k.closed("acme/web", i+1, id, "kamar", "main", at)
			want["task:"+id] = true
		case 2:
			k.closed("acme/web", i+1, "", "ann", "main", at)
			want[fmt.Sprintf("pull:acme/web#%d", i+1)] = true
		case 3:
			k.ended(id, store.Failed, at, nil)
			want["task:"+id] = true
		}
	}
	for _, days := range []int{1, 5, 31} {
		got, last := map[string]bool{}, ""
		query := fmt.Sprintf("?days=%d", days)
		for pages := 0; ; pages++ {
			v := k.history(query)
			for _, d := range v.Days {
				if last != "" && d.Day >= last {
					t.Fatalf("%s comes after %s", d.Day, last)
				}
				last = d.Day
				for _, r := range d.Rows {
					if got[r.Key] {
						t.Errorf("%s is twice", r.Key)
					}
					got[r.Key] = true
				}
			}
			if v.Next == "" {
				break
			}
			if len(v.Days) != days || pages > 100 {
				t.Fatalf("%s gave %d days", query, len(v.Days))
			}
			query = fmt.Sprintf("?days=%d&before=%s", days, v.Next)
		}
		if len(got) != len(want) {
			t.Errorf("by %d days there are %d things, not %d", days, len(got), len(want))
		}
	}
	if v := k.history("?before=2026-12-01"); v.Recent != nil || v.Counts != nil || len(v.Days) == 0 {
		t.Errorf("the days before one bring the last two weeks or no days: %+v", v)
	}
}

func TestWhatWaitsForAReleaseIsWhatItsNumberCounts(t *testing.T) {
	k := setupHistory(t)
	day := func(ago int) time.Time { return historyNow.AddDate(0, 0, -ago) }
	// Merged before the first release kamar knows, which came after it.
	k.closed("acme/api", 1, "", "ann", "main", day(90))
	k.closed("acme/api", 2, "", "ann", "main", day(80))
	k.release("acme/api", "v1", day(79), 2)
	k.closed("acme/api", 3, "", "ann", "main", day(60))
	k.ended("00000004", store.Done, day(3), pr("acme/api", 4))
	k.closed("acme/api", 4, "00000004", "kamar", "main", day(2))
	k.closed("acme/api", 5, "", "dependabot[bot]", "main", day(1))
	k.closed("acme/api", 6, "", "ann", "feature", day(1))
	k.closed("acme/shop", 7, "", "ann", "live", day(70))
	k.release("acme/shop", "#7", day(70), 7)
	k.closed("acme/shop", 8, "", "ann", "main", day(69))
	k.closed("acme/web", 9, "", "ann", "main", day(1))
	k.closed("acme/docs", 10, "", "ann", "main", day(1))
	if err := k.s.Config.Update(func(c *config.Config) error { c.Repos[0].Release.Files = []string{"*.go"}; return nil }); err != nil {
		t.Fatal(err)
	}
	say := func(v historyToReleaseView) string {
		out := fmt.Sprint(v.Count)
		for _, r := range v.Repos {
			var keys []string
			var rows []historyRow
			for _, row := range r.Rows {
				if row.Type == rowBots {
					rows = append(rows, row.Pulls...)
				} else {
					rows = append(rows, row)
				}
			}
			for _, row := range rows {
				keys = append(keys, row.Key)
				if row.Type == rowBots || row.Bot != (row.Key == "pull:acme/api#5") {
					t.Errorf("%s is a row of type %s, of a robot %v", row.Key, row.Type, row.Bot)
				}
				if row.Kind != historyToRelease {
					t.Errorf("%s waits for a release and is %s", row.Key, row.Kind)
				}
			}
			out += fmt.Sprintf(" | %s %s since %s todo %d: %s", r.Repo, r.After, r.Since.Format(time.DateOnly), len(r.Todo), strings.Join(keys, " "))
		}
		return out
	}
	if got, want := say(k.toRelease("")), "4 | acme/shop #7 since 2026-10-14 todo 0: pull:acme/shop#8 | "+
		"acme/api v1 since 2026-10-23 todo 3: task:00000004 pull:acme/api#3 pull:acme/api#5"; got != want {
		t.Errorf("what waits is\n%s\nnot\n%s", got, want)
	}
	for _, query := range []string{"", "?project=api", "?project=shop", "?project=web"} {
		if n, list := k.history(query).Counts.ToRelease, k.toRelease(query); n != list.Count {
			t.Errorf("%s: %d wait by the number, and %d by the list", query, n, list.Count)
		}
	}
	digests, err := k.s.Tools.ReleaseDigests(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	sum := 0
	for _, d := range digests {
		sum += d.Pulls
	}
	if sum != 4 {
		t.Errorf("the digests of the next releases have %d, not 4", sum)
	}
	k.release("acme/api", "v2", historyNow, 3, 4, 5)
	if got, want := say(k.toRelease("")), "1 | acme/shop #7 since 2026-10-14 todo 0: pull:acme/shop#8"; got != want {
		t.Errorf("once released, what waits is %s, not %s", got, want)
	}
	if got, want := keysOf(k.history("?filter=production&day=2026-12-20").Days), "task:00000004=production"; got != want {
		t.Errorf("once released, its day has %s, not %s", got, want)
	}
}

// kamar has no clone of a repository until its first task there.
func TestAMergeIntoAnotherBranchIsNotInProductionBeforeTheFirstTask(t *testing.T) {
	k := setupHistory(t)
	k.s.Tools.Data = t.TempDir()
	dir := t.TempDir()
	git := gitIn(t, dir)
	git("init", "--quiet", "--initial-branch=trunk")
	git("commit", "--quiet", "--allow-empty", "-m", "init")
	git("remote", "add", "origin", "https://github.com/acme/local.git")
	if err := k.s.Config.Update(func(c *config.Config) error { c.Repos = append(c.Repos, config.Repo{Source: dir}); return nil }); err != nil {
		t.Fatal(err)
	}
	k.closed("acme/local", 1, "", "ann", "trunk", historyNow.Add(-5*time.Hour))
	k.closed("acme/local", 2, "", "ann", "feature", historyNow.Add(-6*time.Hour))
	k.release("acme/local", "v1", historyNow.Add(-4*time.Hour), 1)
	k.closed("acme/local", 3, "", "ann", "feature", historyNow.Add(-3*time.Hour))
	k.closed("acme/local", 4, "", "ann", "trunk", historyNow.Add(-2*time.Hour))
	want := "pull:acme/local#4=to_release pull:acme/local#3=merged release:acme/local@v1= pull:acme/local#1=production pull:acme/local#2=merged"
	if got := keysOf(k.history("?day=2026-12-22").Days); got != want {
		t.Errorf("the day has\n%s\nnot\n%s", got, want)
	}
	if v := k.toRelease(""); v.Count != 1 {
		t.Errorf("%d wait for a release, not 1", v.Count)
	}
}

func TestThePullRequestsOfRobotsOfADayGoTogetherByProject(t *testing.T) {
	k := setupHistory(t)
	k.closed("acme/web", 1, "", "dependabot[bot]", "main", historyNow.Add(-3*time.Hour))
	k.closed("acme/docs", 2, "", "renovate[bot]", "main", historyNow.Add(-2*time.Hour))
	k.closed("acme/web", 3, "", "dependabot[bot]", "", historyNow.Add(-time.Hour))
	k.closed("acme/web", 4, "", "dependabot[bot]", "main", historyNow.AddDate(0, 0, -1))
	say := func(query string) string {
		var out []string
		for _, d := range k.history(query).Days {
			for _, r := range d.Rows {
				one := r.Key + "=" + r.Kind + ":" + r.Repo
				if r.Type != rowBots || r.Bot {
					t.Errorf("%s is a row of type %s", r.Key, r.Type)
				}
				for _, p := range r.Pulls {
					if p.Type != rowPull || !p.Bot {
						t.Errorf("%s is a row of type %s", p.Key, p.Type)
					}
					one += " " + p.Pull + "=" + p.Kind
				}
				out = append(out, one)
			}
		}
		return strings.Join(out, ", ")
	}
	for query, want := range map[string]string{
		"":                   "bots:2026-12-22:docs=merged:acme/docs acme/docs#2=merged, bots:2026-12-22:web=production:acme/web acme/web#1=production, bots:2026-12-21:web=production:acme/web acme/web#4=production",
		"?filter=production": "bots:2026-12-22:web=production:acme/web acme/web#1=production, bots:2026-12-21:web=production:acme/web acme/web#4=production",
		"?filter=cancelled":  "bots-closed:2026-12-22:web=cancelled:acme/web acme/web#3=cancelled",
		"?repo=acme/docs":    "bots:2026-12-22:docs=merged:acme/docs acme/docs#2=merged",
		"?project=docs":      "bots:2026-12-22:docs=merged:acme/docs acme/docs#2=merged",
	} {
		if got := say(query); got != want {
			t.Errorf("%q gives\n%s\nnot\n%s", query, got, want)
		}
	}
	v := k.history("")
	if v.Recent[13].Works != 0 || v.Counts.Production != 2 || v.Counts.Cancelled != 1 {
		t.Errorf("robots count as %d works, and as %+v", v.Recent[13].Works, *v.Counts)
	}
}

func TestWhatWaitsForAReleaseComesWithTheLastTwoWeeksAndIsCheckedByItsItem(t *testing.T) {
	k := setupHistory(t)
	k.release("acme/api", "v1", historyNow.AddDate(0, 0, -9))
	k.closed("acme/api", 3, "", "ann", "main", historyNow.AddDate(0, 0, -2))
	if err := k.s.Config.Update(func(c *config.Config) error { c.Repos[0].Release.Files = []string{"*.go"}; return nil }); err != nil {
		t.Fatal(err)
	}
	v := k.history("?filter=to_release&by=repo")
	if len(v.Recent) != historyRecent || v.Counts == nil || v.Counts.ToRelease != 1 || len(v.Days) != 0 || len(v.Releases) != 1 {
		t.Fatalf("the page of what waits is %+v", v)
	}
	r := v.Releases[0]
	if r.Repo != "acme/api" || r.After != "v1" || len(r.Rows) != 1 || len(r.Todo) == 0 {
		t.Fatalf("what waits is %+v", r)
	}
	for _, d := range r.Todo {
		if d.Item == "" || d.What == "" {
			t.Errorf("%+v cannot be checked or read", d)
		}
	}
	body, _ := json.Marshal(map[string]any{"item": r.Todo[0].Item, "done": true})
	if code, _ := k.do("POST", "/api/next/acme/api/check", string(body)); code != http.StatusOK {
		t.Fatalf("checking it answered %d", code)
	}
	if left := k.history("?filter=to_release&by=repo").Releases[0].Todo; len(left) != len(r.Todo)-1 {
		t.Errorf("once one is done, %d are left of %d", len(left), len(r.Todo))
	}
	if code, _ := k.do("GET", "/api/history?by=repo", ""); code != http.StatusBadRequest {
		t.Errorf("all the history by repository answered %d", code)
	}
}

func TestWhatWaitsForAReleaseSaysItsDayWhereTheUserIs(t *testing.T) {
	k := setupHistory(t)
	if err := k.s.Config.Update(func(c *config.Config) error { c.Strange.Zone = "Asia/Tokyo"; return nil }); err != nil {
		t.Fatal(err)
	}
	// Midnight in Tokyo is 15:00 in UTC.
	midnight := time.Date(2026, 12, 22, 15, 0, 0, 0, time.UTC)
	k.at(midnight.Add(time.Hour))
	k.release("acme/api", "v1", midnight.AddDate(0, 0, -9))
	k.closed("acme/api", 3, "", "ann", "main", midnight.Add(-time.Second))
	k.closed("acme/api", 4, "", "ann", "main", midnight)
	days := map[string]string{}
	for _, r := range k.history("?filter=to_release&by=repo").Releases[0].Rows {
		days[r.Pull] = r.Day
	}
	if want := map[string]string{"acme/api#3": "2026-12-22", "acme/api#4": "2026-12-23"}; !maps.Equal(days, want) {
		t.Errorf("their days are %v, not %v", days, want)
	}
}

func TestNothingThatWaitsForAReleaseIsAnEmptyList(t *testing.T) {
	k := setupHistory(t)
	k.release("acme/api", "v1", historyNow)
	if _, body := k.do("GET", "/api/history?filter=to_release&by=repo", ""); !strings.Contains(body, `"releases":[]`) {
		t.Errorf("with nothing that waits, it answers %s", body)
	}
	if _, body := k.do("GET", "/api/history", ""); strings.Contains(body, `"releases"`) {
		t.Errorf("the history by days answers %s", body)
	}
}

func TestTheHistoryTellsWhatHappenedThatIsNoWork(t *testing.T) {
	k := setupHistory(t)
	at := historyNow.Add(-time.Hour)
	k.release("acme/api", "v2", at, 1, 2, 3)
	k.release("acme/shop", "#9", at, 9)
	g, err := k.s.Store.AddGuard(func() store.Guard {
		g := store.NewGuard(store.GuardCI)
		g.Name = "The CI"
		return g
	}())
	if err != nil {
		t.Fatal(err)
	}
	for i, outcome := range []string{store.GuardFlaky, store.GuardTold, store.GuardAdded, store.GuardWaiting} {
		k.exec(`INSERT INTO guard_runs (guard, at, repo, key, outcome, subject, detail, url) VALUES (?, ?, 'acme/api', ?, ?, 'CI', 'TestPager', 'u')`,
			g.ID, at.Add(-time.Minute-time.Duration(i)*time.Second).Format(time.RFC3339), fmt.Sprint(i), outcome)
	}
	runs, _ := json.Marshal(map[string]any{"runs": []strange.LibrarianRun{
		{At: at.Add(-2 * time.Minute), Shelves: []strange.ShelfKept{{Shelf: "projects/api", Keys: []string{"a.md", "b.md"}, Described: []string{"a.md"}}, {Shelf: "me", Topics: 3}}},
		{At: at.Add(-3 * time.Minute), Shelves: []strange.ShelfKept{{Shelf: "me", Dropped: []string{"a.md"}, Merges: 1}}},
	}})
	if err := k.s.Store.SetFlag("librarian", string(runs)); err != nil {
		t.Fatal(err)
	}
	k.exec(`INSERT INTO chats (id, title, repo, permission, state, created_at, updated_at) VALUES ('c1', 'a chat', ?, 'auto', 'idle', '', '')`, listSource)
	k.page("page0001", "", "c1", 4, at.Add(-4*time.Minute))
	k.page("page0002", "", "gone", 1, at.Add(-5*time.Minute))
	v := k.history("")
	var got []string
	for _, r := range v.Days[0].Rows {
		got = append(got, fmt.Sprintf("%s %q %s %d v%d %s", r.Type, r.Title, r.Project, r.Changes, r.Version, r.Guard+r.Detail))
	}
	// What joined another, or waits for its turn, is told by that one.
	want := []string{`release "v2" api 3 v0 `, `flaky "CI" api 0 v0 The CITestPager`, `guard "CI" api 0 v0 The CITestPager`, `brain ""  2 v0 `, `page "The page" api 0 v4 `, `page "The page"  0 v1 `}
	if !slices.Equal(got, want) {
		t.Errorf("what happened is\n%s\nnot\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if v.Days[0].Works != 0 || v.Counts.Report != 2 {
		t.Errorf("it counts as %d works, and %d reports", v.Days[0].Works, v.Counts.Report)
	}
	if b := v.Days[0].Rows[3]; len(b.Shelves) != 2 || b.Shelves[0].Shelf != "projects/api" {
		t.Errorf("going through the brain says it did %+v", b.Shelves)
	}
	// With a project, neither the brain nor what has none.
	if got, want := keysOf(k.history("?project=api").Days), "release:acme/api@v2= guard:1= guard:2= page:page0001=report"; got != want {
		t.Errorf("a project has %s, not %s", got, want)
	}
}

func TestTheHistoryFindsByWordsRepositoryAndProject(t *testing.T) {
	k := setupHistory(t)
	k.ended("00000001", store.Done, historyNow, map[string]any{"issue": "ABC-7"})
	k.closed("acme/web", 2, "", "Ann", "main", historyNow.Add(-time.Hour))
	k.closed("acme/web", 3, "", "bob", "main", historyNow.AddDate(0, 0, -40))
	for query, want := range map[string]string{
		"?q=" + url.QueryEscape("NUMBER 1"): "task:00000001=done", "?q=abc-7": "task:00000001=done", "?q=ann+pull": "pull:acme/web#2=production", "?q=ann+bob": "",
		"?q=bob": "pull:acme/web#3=production", "?repo=ACME/web": "pull:acme/web#2=production pull:acme/web#3=production", "?project=api": "task:00000001=done",
		"?filter=failed": "", "?project=web&q=pull&before=2026-12-22": "pull:acme/web#3=production",
	} {
		if got := keysOf(k.history(query).Days); got != want {
			t.Errorf("%s gives %s, not %s", query, got, want)
		}
	}
	for _, query := range []string{"?project=nope", "?filter=nope", "?day=yesterday", "?before=2026-13-01", "?days=0", "?days=99"} {
		if code, body := k.do("GET", "/api/history"+query, ""); code != http.StatusBadRequest {
			t.Errorf("%s = %d %s", query, code, body)
		}
	}
}

func TestATaskGoesByThePullRequestOfItsThatWentIn(t *testing.T) {
	k := setupHistory(t)
	// Its own closed, and another of its branch went in later; both are of the same task.
	k.ended("00000001", store.Done, historyNow.AddDate(0, 0, -3), pr("acme/web", 1))
	k.closed("acme/web", 1, "00000001", "kamar", "", historyNow.AddDate(0, 0, -2))
	k.closed("acme/web", 2, "00000001", "kamar", "main", historyNow.AddDate(0, 0, -1))
	// Its pull request is known only by its address.
	k.ended("00000003", store.Done, historyNow.AddDate(0, 0, -5), pr("acme/web", 3))
	k.closed("acme/web", 3, "", "kamar", "main", historyNow)
	// The task was removed.
	k.closed("acme/web", 4, "00000009", "kamar", "main", historyNow.Add(-time.Hour))
	// It went on after its pull request went in.
	k.addRaw("00000005", store.Running, "", historyNow.Add(-time.Hour), pr("acme/web", 5))
	k.closed("acme/web", 5, "00000005", "kamar", "main", historyNow.Add(-2*time.Hour))
	if got, want := keysOf(k.history("").Days), "task:00000003=production pull:acme/web#4=production task:00000001=production"; got != want {
		t.Errorf("the history has\n%s\nnot\n%s", got, want)
	}
	// The one that closed is of a task that went in: nothing was cancelled.
	if got := keysOf(k.history("?filter=cancelled").Days); got != "" {
		t.Errorf("cancelled has %s", got)
	}
}

func TestATaskWithSeveralPullRequestsIsOneWork(t *testing.T) {
	k := setupHistory(t)
	yesterday := historyNow.AddDate(0, 0, -1)
	k.closed("acme/api", 1, "", "ann", "main", yesterday.AddDate(0, 0, -5))
	k.release("acme/api", "v1", yesterday.AddDate(0, 0, -4), 1)
	k.ended("00000003", store.Done, yesterday, pr("acme/api", 3))
	k.closed("acme/api", 2, "00000003", "kamar", "main", yesterday.Add(-time.Hour))
	k.closed("acme/api", 3, "00000003", "kamar", "main", yesterday)
	// What the user asked after its pull request merged failed, and that waits for the release all the same.
	k.ended("00000004", store.Failed, historyNow, pr("acme/api", 4))
	k.replied("00000004", store.Failed, store.ByUser, 2, historyNow.Add(-time.Hour).Format(time.RFC3339))
	k.closed("acme/api", 4, "", "kamar", "main", yesterday.Add(-2*time.Hour))
	v := k.history("?day=2026-12-21")
	if got, want := keysOf(v.Days), "task:00000003=to_release"; got != want || v.Days[0].Works != 1 {
		t.Errorf("yesterday has %s and %d works, not %s", got, v.Days[0].Works, want)
	}
	if b := k.board(""); b.EndedYesterday != 1 {
		t.Errorf("the board says %d ended yesterday", b.EndedYesterday)
	}
	// Each of them waits for the release, with its task.
	list := k.toRelease("")
	var got []string
	for _, r := range list.Repos[0].Rows {
		got = append(got, r.Key+" of "+r.Task)
	}
	if got, want := strings.Join(got, ", "), "task:00000003 of 00000003, pull:acme/api#2 of 00000003, pull:acme/api#4 of 00000004"; got != want || list.Count != 3 {
		t.Errorf("what waits is %d: %s, not %s", list.Count, got, want)
	}
}

func TestTheHistoryReadsNoWholeReport(t *testing.T) {
	k := setupHistory(t)
	k.busyDay()
	_, want := k.do("GET", "/api/history", "")
	k.exec(`ALTER TABLE tasks RENAME COLUMN report TO gone`)
	if code, got := k.do("GET", "/api/history", ""); code != http.StatusOK || got != want {
		t.Errorf("without the whole reports the history is %d\n%s\nand with them\n%s", code, got, want)
	}
}

// measured is the median of the times 30 calls take.
func (k *kit) measured(call string) time.Duration {
	k.t.Helper()
	var took []time.Duration
	for range 30 {
		at := time.Now()
		k.list(call)
		took = append(took, time.Since(at))
	}
	slices.Sort(took)
	k.t.Logf("GET %s, 30 times: median %.1f ms, slowest %.1f ms", call, took[15].Seconds()*1000, took[29].Seconds()*1000)
	return took[15]
}

// TestMeasureHistory says how long the history takes over 500 tasks with reports of 200 KB that ended and 600 pull
// requests in the last two weeks, and that it is under 100 ms; and what waits for a release with 5,000 pull requests kept,
// under 300 ms. It runs only when asked with KAMAR_MEASURE_LISTS=1.
func TestMeasureHistory(t *testing.T) {
	if os.Getenv("KAMAR_MEASURE_LISTS") == "" {
		t.Skip("KAMAR_MEASURE_LISTS=1 measures the history")
	}
	k := setupHistory(t)
	report := reportJSON(t, longReport(3, 10_500))
	brief, _ := json.Marshal(factory.Brief{SHA: "def456", Summary: strings.Repeat("It does. ", 1000), Risks: []factory.BriefRisk{{Level: "low", What: "x"}}})
	body := strings.Repeat("At length. ", 300)
	save := func(number int, task string, at time.Time) {
		if err := k.s.Store.SavePull(store.Pull{Repo: "acme/api", TaskID: task, Files: []github.File{{Path: "a.go", Additions: 3}}, Pull: github.Pull{Number: number, Title: "Pull", Body: body,
			Author: "ann", State: "closed", Base: "main", Created: at, Updated: at, Merged: &at, Closed: &at, HeadSHA: "def456", URL: fmt.Sprintf("https://github.com/acme/api/pull/%d", number)}}); err != nil {
			t.Fatal(err)
		}
		if err := k.s.Store.SetBrief("acme/api", number, "def456", brief); err != nil {
			t.Fatal(err)
		}
	}
	states := []store.State{store.Done, store.Done, store.Done, store.Failed, store.Cancelled}
	for i := range 600 {
		at, id := historyNow.Add(-time.Duration(i)*33*time.Minute), ""
		if i < 500 {
			id = fmt.Sprintf("%08d", i+1)
			state, more := states[i%len(states)], map[string]any{}
			if state == store.Done {
				more = pr("acme/api", 10_000-i)
			}
			k.addRaw(id, state, report, at.Add(-time.Hour), more)
		}
		if id == "" || i%len(states) < 3 {
			save(10_000-i, id, at)
		} else {
			save(10_000-i, "", at)
		}
	}
	for i := range 20 {
		at := historyNow.AddDate(0, 0, -20-7*i)
		k.release("acme/api", fmt.Sprintf("v%d", 20-i), at)
	}
	v := k.history("")
	t.Logf("500 tasks with reports of %d KB and 600 pull requests: %d days, %d to release, the 21st with %+v", len(report)>>10, len(v.Days), v.Counts.ToRelease, v.Recent[12])
	if took := k.measured("/api/history"); took > 100*time.Millisecond {
		t.Errorf("the history takes %s, over 100 ms", took)
	}
	for i := range 4400 {
		save(i+1, "", historyNow.AddDate(0, 0, -21).Add(-time.Duration(i)*time.Hour))
	}
	w := k.toRelease("")
	t.Logf("5,000 pull requests: %d wait, of %d repositories", w.Count, len(w.Repos))
	if took := k.measured("/api/history/to-release"); took > 300*time.Millisecond {
		t.Errorf("what waits for a release takes %s, over 300 ms", took)
	}
	k.measured("/api/history")
	k.measured("/api/board")
}

func TestADaySaysOfHowManyTasksTheCostIsNotKnown(t *testing.T) {
	k := setupHistory(t)
	k.busyDay()
	// Two of the tasks say none, and the pull request of a person never costs kamar anything.
	if v := k.history(""); v.Days[0].Unpriced != 2 || v.Recent[12].Unpriced != 2 {
		t.Errorf("the day says %+v", v.Days[0].historyHead)
	}
}

// texts gives a pull request kamar follows a description and, unless it is empty, the summary of a brief.
func (k *kit) texts(name string, number int, body, summary string) {
	k.t.Helper()
	brief := ""
	if summary != "" {
		b, _ := json.Marshal(factory.Brief{Summary: summary, Changes: []factory.BriefChange{{Area: "The cart", What: "Another thing."}}})
		brief = string(b)
	}
	k.exec(`UPDATE pulls SET pull = json_set(pull, '$.body', ?), brief = ? WHERE repo = ? AND number = ?`, body, brief, name, number)
}

func TestEachRowOfTheHistorySaysWhatItDid(t *testing.T) {
	k := setupHistory(t)
	at := historyNow.Add(-time.Hour)
	k.ended("00000001", store.Done, at, pr("acme/web", 1))
	k.closed("acme/web", 1, "00000001", "kamar", "main", at)
	k.texts("acme/web", 1, "The description.", "The cart stays after a reload.")
	k.ended("00000002", store.Done, at.Add(-time.Minute), map[string]any{"text": "Tidy the cart\n\nIt has two of each button."})
	k.closed("acme/web", 3, "", "ann", "main", at.Add(-2*time.Minute))
	k.texts("acme/web", 3, "The prices go with their currency.", "")
	k.ended("00000004", store.Failed, at.Add(-3*time.Minute), map[string]any{"text": "Sort the cart\n\nBy price.", "error": "no room on the disk"})
	want := map[string]string{"task:00000001": "The cart stays after a reload.", "task:00000002": "It has two of each button.", "pull:acme/web#3": "The prices go with their currency.",
		"task:00000004": ""}
	for _, query := range []string{"", "?day=2026-12-22", "?before=2026-12-23"} {
		got := map[string]string{}
		for _, r := range k.history(query).Days[0].Rows {
			got[r.Key] = r.Gist
		}
		if !maps.Equal(got, want) {
			t.Errorf("%s: the rows say %q, not %q", query, got, want)
		}
	}
	// What waits for a release says it too.
	k.release("acme/api", "v1", historyNow.AddDate(0, 0, -9))
	k.closed("acme/api", 5, "", "ann", "main", at)
	k.texts("acme/api", 5, "", "The list has pages.")
	if r := k.history("?filter=to_release&by=repo").Releases[0].Rows[0]; r.Gist != "The list has pages." {
		t.Errorf("what waits says %q", r.Gist)
	}
}

func TestTheHistorySaysWhichPullRequestsAreOfSomebodyElse(t *testing.T) {
	k := setupHistory(t)
	at := historyNow.Add(-time.Hour)
	// kamar opens those of its tasks in the name of the user.
	k.ended("00000001", store.Done, at, pr("acme/web", 1))
	k.closed("acme/web", 1, "00000001", "me", "main", at)
	k.closed("acme/web", 2, "", "me", "main", at.Add(-time.Minute))
	k.closed("acme/web", 3, "", "ann", "main", at.Add(-2*time.Minute))
	got := map[string]bool{}
	for _, r := range k.history("").Days[0].Rows {
		got[r.Key] = r.Mine
	}
	if want := map[string]bool{"task:00000001": false, "pull:acme/web#2": true, "pull:acme/web#3": false}; !maps.Equal(got, want) {
		t.Errorf("the pull requests of the user are %v, not %v", got, want)
	}
}

func TestWhatDidNotWorkOutSaysWhenItWasDoneAgain(t *testing.T) {
	k := setupHistory(t)
	day := func(n int) time.Time { return historyNow.AddDate(0, 0, -n) }
	// It was done again and went in days after it was done.
	k.ended("00000001", store.Failed, day(6), map[string]any{"text": "The cart"})
	more := pr("acme/web", 2)
	more["text"] = "The cart"
	k.ended("00000002", store.Done, day(5), more)
	k.closed("acme/web", 2, "00000002", "kamar", "main", day(1))
	// The one of its issue has other words, and its pull request is still open.
	k.ended("00000003", store.Failed, day(4), map[string]any{"text": "The list", "issue": "ENG-1"})
	open := pr("acme/api", 4)
	open["text"], open["issue"] = "Pages for the list", "ENG-1"
	k.ended("00000004", store.Done, day(3), open)
	if err := k.s.Store.SavePull(store.Pull{Repo: "acme/api", TaskID: "00000004", Pull: github.Pull{Number: 4, State: "open", Created: day(3), Updated: day(3)}}); err != nil {
		t.Fatal(err)
	}
	// One before it is another work.
	k.ended("00000005", store.Done, day(9), map[string]any{"text": "The menu"})
	k.ended("00000006", store.Failed, day(8), map[string]any{"text": "The menu"})
	again := func() map[string]string {
		v, out := k.history(""), map[string]string{}
		for _, r := range v.NotOut {
			out[r.Task] = ""
			if r.Again != nil {
				out[r.Task] = r.Again.Format(time.DateOnly)
			}
		}
		for _, d := range v.Days {
			for _, r := range d.Rows {
				if (r.Again != nil) != (out[r.Task] != "") {
					t.Errorf("the row of %s says %v, and apart %q", r.Task, r.Again, out[r.Task])
				}
			}
		}
		return out
	}
	if got, want := again(), map[string]string{"00000001": "2026-12-21", "00000003": "", "00000006": ""}; !maps.Equal(got, want) {
		t.Errorf("done again: %v, not %v", got, want)
	}
	k.closed("acme/api", 4, "00000004", "kamar", "main", day(0))
	if got := again()["00000003"]; got != "2026-12-22" {
		t.Errorf("once that of its issue went in, it was done again on %q", got)
	}
}

func TestOnlyTheSameWorkThatWentInLaterIsDoneAgain(t *testing.T) {
	k := setupHistory(t)
	day := func(n int) time.Time { return historyNow.AddDate(0, 0, -n) }
	with := func(of map[string]any, more ...string) map[string]any {
		for i := 0; i < len(more); i += 2 {
			of[more[i]] = more[i+1]
		}
		return of
	}
	in := func(id string, number int, at time.Time, more ...string) {
		k.ended(id, store.Done, at, with(pr("acme/web", number), more...))
		k.closed("acme/web", number, id, "kamar", "main", at)
	}
	// The next time of a scheduled task, or of a guard, does the same another time.
	k.ended("00000001", store.Failed, day(8), map[string]any{"text": "Look at the errors", "schedule": "s1"})
	in("00000002", 2, day(7), "text", "Look at the errors", "schedule", "s1")
	k.ended("00000003", store.Failed, day(8), map[string]any{"text": "Mend the main branch", "guard": "g1"})
	in("00000004", 4, day(7), "text", "Mend the main branch", "guard", "g1")
	// One that ended with no pull request went nowhere.
	k.ended("00000005", store.Failed, day(8), map[string]any{"text": "Compare the shops"})
	k.ended("00000006", store.Done, day(7), map[string]any{"text": "Compare the shops", "report_only": true})
	k.ended("00000007", store.Failed, day(8), map[string]any{"text": "Tidy up"})
	k.ended("00000008", store.Done, day(7), map[string]any{"text": "Tidy up"})
	// The user asked for that of a scheduled task again, and a guard for that of an issue.
	k.ended("00000009", store.Failed, day(8), map[string]any{"text": "Bump the tools", "schedule": "s2"})
	in("00000010", 10, day(6), "text", "Bump the tools")
	k.ended("00000011", store.Failed, day(8), map[string]any{"text": "The list", "issue": "ENG-1"})
	in("00000012", 12, day(5), "text", "Take ENG-1", "issue", "ENG-1", "guard", "g2")
	got := map[string]string{}
	for _, d := range k.history("?days=14").Days {
		for _, r := range d.Rows {
			if r.Again != nil {
				got[r.Task] = r.Again.Format(time.DateOnly)
			}
		}
	}
	if want := map[string]string{"00000009": "2026-12-16", "00000011": "2026-12-17"}; !maps.Equal(got, want) {
		t.Errorf("done again: %v, not %v", got, want)
	}
}

func TestTheHistorySaysApartTheLatestThatDidNotWorkOut(t *testing.T) {
	k := setupHistory(t)
	for i := range historyNotOut + 1 {
		k.ended(fmt.Sprintf("0000000%d", i+1), store.Failed, historyNow.AddDate(0, 0, -i), nil)
	}
	k.ended("00000009", store.Failed, historyNow.AddDate(0, 0, -historyRecent), nil)
	v := k.history("?filter=production")
	var got []string
	for _, r := range v.NotOut {
		got = append(got, r.Task)
	}
	if want := []string{"00000001", "00000002", "00000003", "00000004", "00000005"}; !slices.Equal(got, want) || v.Counts.Failed != historyNotOut+1 {
		t.Errorf("of %d, %v go apart, not %v", v.Counts.Failed, got, want)
	}
	if v := k.history("?project=web"); len(v.NotOut) > 0 {
		t.Errorf("another project has %+v", v.NotOut)
	}
}

func TestTheHistorySaysHowMuchWaitsForAReleaseInEachRepository(t *testing.T) {
	k := setupHistory(t)
	k.release("acme/api", "v1", historyNow.AddDate(0, 0, -20))
	k.release("acme/api", "v2", historyNow.AddDate(0, 0, -9))
	k.closed("acme/api", 3, "", "ann", "main", historyNow.AddDate(0, 0, -2))
	k.closed("acme/api", 4, "", "ann", "main", historyNow.AddDate(0, 0, -1))
	k.closed("acme/web", 5, "", "ann", "main", historyNow)
	v := k.history("")
	if len(v.Waits) != 1 {
		t.Fatalf("what waits is %+v", v.Waits)
	}
	if w := v.Waits[0]; w.Repo != "acme/api" || w.Project != "api" || w.After != "v2" || w.N != 2 || !w.Since.Equal(historyNow.AddDate(0, 0, -2)) {
		t.Errorf("what waits is %+v", w)
	}
	if v := k.history("?project=web"); len(v.Waits) > 0 {
		t.Errorf("another project has %+v waiting", v.Waits)
	}
}

func TestTheCalendarOfTheHistoryHasTheDaysWithSomething(t *testing.T) {
	k := setupHistory(t)
	k.ended("00000001", store.Done, historyNow, nil)
	k.ended("00000002", store.Failed, historyNow.AddDate(0, 0, -30), nil)
	k.ended("00000003", store.Done, historyNow.AddDate(0, 0, -30), nil)
	k.ended("00000004", store.Cancelled, historyNow.AddDate(0, 0, -31), nil)
	calendar := func(query string) (v historyCalendar) {
		t.Helper()
		code, body := k.do("GET", "/api/history/calendar?"+query, "")
		if err := json.Unmarshal([]byte(body), &v); code != http.StatusOK || err != nil {
			t.Fatalf("the calendar %s = %d %s", query, code, body)
		}
		return v
	}
	// It goes past today, and both its ends are in it.
	v := calendar("from=2026-11-22&to=2027-01-02")
	if len(v.Days) != 2 || v.Days[0].Day != "2026-11-22" || v.Days[0].Works != 2 || v.Days[0].Failed != 1 || v.Days[1].Day != "2026-12-22" || v.First != "2026-11-21" {
		t.Errorf("the calendar is %+v", v)
	}
	if v := calendar("from=2026-11-01&to=2026-11-22"); len(v.Days) != 1 {
		t.Errorf("up to its last day it is %+v", v)
	}
	if v := calendar("from=2026-11-22&to=2026-12-22&project=web"); len(v.Days) != 0 {
		t.Errorf("that of another project is %+v", v)
	}
	for _, query := range []string{"", "from=2026-11-22", "from=2026-11-22&to=2026-11-21", "from=2026-11-22&to=2027-01-03", "from=2026-11-22&to=2026-11-23&project=none"} {
		if code, body := k.do("GET", "/api/history/calendar?"+query, ""); code != http.StatusBadRequest {
			t.Errorf("the calendar %q answers %d %s", query, code, body)
		}
	}
}
