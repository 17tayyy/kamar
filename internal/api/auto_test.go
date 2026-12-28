package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	guards "github.com/17tayyy/kamar/internal/guard"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/store"
)

func (k *kit) auto() autoView {
	k.t.Helper()
	code, body := k.do("GET", "/api/auto", "")
	var v autoView
	if err := json.Unmarshal([]byte(body), &v); code != http.StatusOK || err != nil {
		k.t.Fatalf("what is automatic = %d %s", code, body)
	}
	return v
}

func (k *kit) zone(name string) {
	k.t.Helper()
	if err := k.s.Config.Update(func(c *config.Config) error { c.Strange.Zone = name; return nil }); err != nil {
		k.t.Fatal(err)
	}
}

// scheduled keeps a scheduled task that is on, with its next time from now.
func (k *kit) scheduled(name string, w config.When, now time.Time) store.Schedule {
	k.t.Helper()
	next, err := w.Next(time.Time{}, now, k.s.Config.Get().Location())
	if err != nil {
		k.t.Fatal(err)
	}
	sc, err := k.s.Store.AddSchedule(store.Schedule{Name: name, Source: listSource, Text: "Look at it", When: w, Start: store.Auto, On: true, Next: next})
	if err != nil {
		k.t.Fatal(err)
	}
	return sc
}

func (k *kit) ran(sc store.Schedule, at time.Time, by, task, skipped string) {
	k.t.Helper()
	k.exec(`INSERT INTO schedule_runs (schedule, at, by, task, skipped) VALUES (?, ?, ?, ?, ?)`, sc.ID, at.UTC().Format(time.RFC3339), by, task, skipped)
}

func (k *kit) guarding(g store.Guard) store.Guard {
	k.t.Helper()
	g, err := k.s.Store.AddGuard(g)
	if err != nil {
		k.t.Fatal(err)
	}
	return g
}

func (k *kit) wentOff(g store.Guard, r store.GuardRun) {
	k.t.Helper()
	k.exec(`INSERT INTO guard_runs (guard, at, repo, key, outcome, subject, detail, who, url, task, incident) VALUES (?, ?, ?, ?, ?, ?, ?, '', ?, ?, ?)`,
		g.ID, r.At.UTC().Format(time.RFC3339), r.Repo, r.Key, r.Outcome, r.Subject, r.Detail, r.URL, r.Task, r.Incident)
}

// weekOf is the week as text: each day with something, with the name, the hour and how each went.
func weekOf(v autoView) string {
	names := map[string]string{}
	for _, sc := range v.Schedules {
		names[sc.ID] = sc.Name
	}
	var out []string
	for _, d := range v.Week {
		for _, e := range d.Due {
			said := fmt.Sprintf("%s %s %s", d.Day[5:], names[e.Schedule], e.Hour)
			if e.Every != "" {
				said += " every " + e.Every
			}
			if e.Run != nil {
				said += "=" + e.Run.How
			}
			out = append(out, said)
		}
	}
	return strings.Join(out, "; ")
}

func TestTheWeekSaysWhatComesDueOfEachSortOfWhen(t *testing.T) {
	k := setupHistory(t)
	week := k.scheduled("week", config.When{Kind: "week", Days: []string{"tue", "fri"}, At: "09:00"}, historyNow)
	k.scheduled("month", config.When{Kind: "month", Day: 24, At: "18:30"}, historyNow)
	k.scheduled("hours", config.When{Kind: "every", Every: "6h"}, historyNow)
	k.scheduled("days", config.When{Kind: "every", Every: "3d"}, historyNow)
	off := k.scheduled("off", config.When{Kind: "week", Days: []string{"wed"}, At: "10:00"}, historyNow)
	if _, err := k.s.Store.ChangeSchedule(off.ID, func(sc *store.Schedule) error { sc.On = false; return nil }); err != nil {
		t.Fatal(err)
	}
	k.ended("a1", store.Done, historyNow.Add(-2*time.Hour), map[string]any{"report_only": 1})
	k.ran(week, historyNow.Add(-3*time.Hour), store.ByTime, "a1", "")
	k.ran(week, historyNow.Add(-time.Hour), store.ByHand, "a1", "")
	v := k.auto()
	want := "12-22 week 09:00=report; 12-22 hours 18:00 every 6h; 12-23 hours 00:00 every 6h; 12-24 hours 00:00 every 6h; 12-24 month 18:30; " +
		"12-25 hours 00:00 every 6h; 12-25 week 09:00; 12-25 days 12:00; 12-26 hours 00:00 every 6h; 12-27 hours 00:00 every 6h; " +
		"12-28 hours 00:00 every 6h; 12-28 days 12:00"
	if got := weekOf(v); got != want {
		t.Errorf("the week is\n%s\nnot\n%s", got, want)
	}
	if v.Today != "2026-12-22" || !v.Turns.Equal(time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)) || len(v.Week) != 7 {
		t.Errorf("today is %s until %s, of %d days", v.Today, v.Turns, len(v.Week))
	}
	if runs := v.Schedules[0].Runs; len(runs) != 2 || !runs[0].Hand || runs[1].Hand {
		t.Errorf("its last times: %+v", runs)
	}
	if v.Schedules[4].Next != nil || v.Schedules[0].Next.Day != "2026-12-25" {
		t.Errorf("next: %+v, %+v", v.Schedules[4].Next, v.Schedules[0].Next)
	}
}

func TestTheWeekKeepsTheHourAsTheClocksChangeAndIsOfTheZoneOfKamar(t *testing.T) {
	k := setupHistory(t)
	k.zone("Europe/Madrid")
	// The clocks go forward on Sunday the 29th of March, at 02:00.
	now := time.Date(2026, 3, 27, 22, 30, 0, 0, time.UTC)
	k.at(now)
	k.scheduled("daily", config.When{Kind: "week", Days: config.Weekdays, At: "09:00"}, now)
	k.scheduled("days", config.When{Kind: "every", Every: "1d"}, now)
	k.scheduled("half", config.When{Kind: "every", Every: "48h"}, now)
	v := k.auto()
	want := "03-28 daily 09:00; 03-28 days 23:30; 03-29 daily 09:00; 03-29 days 23:30; 03-30 half 00:30; 03-30 daily 09:00; 03-30 days 23:30; " +
		"03-31 daily 09:00; 03-31 days 23:30; 04-01 half 00:30; 04-01 daily 09:00; 04-01 days 23:30; 04-02 daily 09:00; 04-02 days 23:30"
	if got := weekOf(v); got != want {
		t.Errorf("the week is\n%s\nnot\n%s", got, want)
	}
	// Across the world it is another day, and so is what comes due in it.
	k.zone("Pacific/Auckland")
	if v = k.auto(); v.Today != "2026-03-28" || v.Week[0].Due[0].Hour != "21:00" {
		t.Errorf("in Auckland today is %s and the first is %+v", v.Today, v.Week[0].Due)
	}
}

func TestEachWayATimeEndsIsTold(t *testing.T) {
	k := setupHistory(t)
	sc := k.scheduled("each", config.When{Kind: "week", Days: []string{"mon"}, At: "09:00"}, historyNow)
	at := historyNow.Add(-24 * time.Hour)
	report := func(r factory.Report) string { return reportJSON(t, r) }
	task := func(id string, state store.State, body string, more map[string]any) string {
		k.addRaw(id, state, body, at, more)
		return id
	}
	pull := func(n int, base string) map[string]any {
		k.closed("acme/api", n, "", "ana", base, at)
		return pr("acme/api", n)
	}
	open := pr("acme/api", 3)
	k.closed("acme/api", 3, "", "ana", "", at)
	k.exec(`UPDATE pulls SET pull = json_remove(json_set(pull, '$.state', 'open'), '$.closed') WHERE number = 3`)
	stopped := func(by, why string) map[string]any {
		return map[string]any{"stopped": fmt.Sprintf(`{"by":%q,"reason":%q,"at":"2026-12-21T12:00:00Z"}`, by, why)}
	}
	for _, c := range []struct{ task, skipped, bar, how, says, why string }{
		{task: task("a01", store.Done, report(factory.Report{ReportOnly: true, Written: "# The week\n\n**Two new errors**, none [grave](https://x.y). More.\n"}), map[string]any{"report_only": 1}),
			bar: "good", how: "report", says: "Two new errors, none grave."},
		{task: task("a02", store.Done, "", pull(2, "main")), bar: "good", how: "pull merged", says: "Pull 2"},
		{task: task("a03", store.Done, "", open), bar: "good", how: "pull", says: "Pull 3"},
		{task: task("a04", store.Done, "", nil), bar: "good", how: "done", says: "Do number a04"},
		{task: task("a05", store.Done, "", pull(5, "")), bar: "nothing", how: "closed", says: "Pull 5"},
		{task: task("a06", store.NotDone, report(factory.Report{Why: reason.NoChanges.Text()}), nil), bar: "nothing", how: "unchanged"},
		{task: task("a07", store.Cancelled, "", stopped(store.StopByUser, "no longer")), bar: "nothing", how: "cancelled"},
		{task: "gone", bar: "nothing", how: "removed"},
		{skipped: "its task before, a08, is running still", bar: "nothing", how: "overlap"},
		{skipped: "it is no longer one of kamar's repositories", bar: "bad", how: "unmade", why: "it is no longer one of kamar's repositories"},
		{task: task("a08", store.Running, "", nil), bar: "going", how: "running"},
		{task: task("a09", store.Queued, "", nil), bar: "going", how: "queued"},
		{task: task("a10", store.Backlog, "", nil), bar: "going", how: "queued"},
		{task: task("a11", store.Backlog, "", nil), bar: "going", how: "asks"},
		{task: task("a12", store.Waiting, "", nil), bar: "going", how: "question"},
		{task: task("a13", store.NeedsHuman, report(factory.Report{Decision: &factory.Decision{Question: "Which?"}}), nil), bar: "going", how: "question"},
		{task: task("a14", store.Failed, "", map[string]any{"error": "it broke"}), bar: "bad", how: "failed", why: "it broke"},
		{task: task("a15", store.NeedsHuman, report(factory.Report{Why: "not good"}), nil), bar: "bad", how: "failed", why: "not good"},
		{task: task("a16", store.Cancelled, "", stopped(store.StopByKamar, "it took too long")), bar: "bad", how: "failed", why: "it took too long"},
	} {
		k.exec(`UPDATE tasks SET start_mode = 'ask' WHERE id = 'a11'`)
		k.exec(`DELETE FROM schedule_runs`)
		k.ran(sc, at, store.ByTime, c.task, c.skipped)
		got := k.auto().Schedules[0].Runs[0]
		how := got.How
		if got.Merged {
			how += " merged"
		}
		if got.Bar != c.bar || how != c.how || got.Says != c.says || got.Why != c.why {
			t.Errorf("%s%s: %s %s, %q for %q", c.task, c.skipped, got.Bar, how, got.Says, got.Why)
		}
		if opens := c.task != "" && c.task != "gone"; (got.Task != "") != opens {
			t.Errorf("%s%s opens %q", c.task, c.skipped, got.Task)
		}
	}
}

func TestATaskThatHasNotEndedKeepsAScheduledTaskBusy(t *testing.T) {
	k := setupHistory(t)
	sc := k.scheduled("busy", config.When{Kind: "every", Every: "1h"}, historyNow)
	at := historyNow.Add(-24 * time.Hour)
	for state, how := range map[store.State]string{store.Running: "running", store.Queued: "queued", store.Backlog: "queued", store.Waiting: "asks", store.NeedsHuman: "asks",
		store.Done: "", store.Failed: ""} {
		id := "b" + string(state)
		k.addRaw(id, state, "", at, nil)
		k.exec(`DELETE FROM schedule_runs`)
		k.ran(sc, at, store.ByTime, id, "")
		for range 40 {
			k.ran(sc, at, store.ByTime, "", "its task before, x, is running still")
		}
		v := k.auto().Schedules[0]
		if got := v.Busy; how == "" && got != nil || how != "" && (got == nil || got.How != how || got.Task != id) {
			t.Errorf("with its task %s it is busy with %+v", state, got)
		}
		if len(v.Runs) != autoRuns {
			t.Errorf("it has %d last times", len(v.Runs))
		}
	}
}

func TestEachTimeOfAGuardIsTold(t *testing.T) {
	k := setupHistory(t)
	at := historyNow.Add(-24 * time.Hour)
	k.addRaw("c1", store.Running, "", at, nil)
	k.closed("acme/api", 8, "", "ana", "main", at)
	ci := k.guarding(store.Guard{Name: "main", Kind: store.GuardCI, Repos: []string{listSource, webSource}, Start: store.Auto, Cap: 1, On: true})
	for i, r := range []store.GuardRun{
		{Outcome: store.GuardFlaky, Subject: "test", Detail: "TestPager", URL: "https://github.com/acme/api/actions/runs/1"},
		{Outcome: store.GuardBilling, URL: "https://github.com/acme/api/actions/runs/2"},
		{Outcome: store.GuardCapped, Subject: "test"},
		{Outcome: store.GuardTask, Subject: "test", Task: "c1", URL: "https://github.com/acme/api/actions/runs/3"},
		{Outcome: store.GuardTask, Subject: "test", Task: "gone", URL: "https://github.com/acme/api/actions/runs/4"},
		{Outcome: store.GuardTold, Subject: "#8 Greet", URL: "https://github.com/acme/api/pull/8"},
		{Outcome: store.GuardTold, Subject: "#9 Unknown", URL: "https://github.com/acme/api/pull/9"},
	} {
		r.At, r.Key, r.Repo = at.Add(time.Duration(i)*time.Minute), fmt.Sprint("ci:", i), "acme/api"
		k.wentOff(ci, r)
	}
	v := k.auto().Guards[0]
	var got []string
	for _, r := range slices.Backward(v.Runs) {
		got = append(got, fmt.Sprintf("%s/%s/%s/%s/%s/%t", r.Bar, r.How, r.Says, r.Task, r.Pull, r.URL != ""))
	}
	want := []string{"flaky/flaky/TestPager///true", "nothing/billing////true", "nothing/capped////false", "going/running//c1//false", "nothing/removed////true",
		"good/told/#8 Greet//acme/api#8/true", "good/told/#9 Unknown///true"}
	if !slices.Equal(got, want) {
		t.Errorf("its times are\n%s\nnot\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !slices.Equal(v.Repos, []string{"acme/api", "acme/web"}) || !slices.Equal(v.Projects, []string{"api", "web"}) || v.Cap != 1 {
		t.Errorf("it looks at %v, of %v, with the cap %d", v.Repos, v.Projects, v.Cap)
	}
}

func TestErrorsLookedIntoTogetherAreOneTimeAndThoseThatWaitAreApart(t *testing.T) {
	k := setupHistory(t)
	at := historyNow.Add(-24 * time.Hour)
	g := k.guarding(store.Guard{Name: "errors", Kind: store.GuardErrors, Repos: []string{listSource}, Start: store.Ask, Cap: 3, Source: "production", On: true})
	k.addRaw("e1", store.Running, "", at, nil)
	for i := range 40 {
		k.wentOff(g, store.GuardRun{At: at, Key: fmt.Sprint("old:", i), Incident: fmt.Sprint("old:", i), Outcome: store.GuardTold, Subject: "old"})
	}
	k.wentOff(g, store.GuardRun{At: at, Key: "x1", Incident: "x1", Outcome: store.GuardTask, Subject: "TypeError", Task: "e1", URL: "https://errors.example.com/1"})
	k.wentOff(g, store.GuardRun{At: at.Add(time.Minute), Key: "x2", Incident: "x1", Outcome: store.GuardAdded, Subject: "RangeError", Task: "e1"})
	k.wentOff(g, store.GuardRun{At: at.Add(2 * time.Minute), Key: "x3", Incident: "x3", Outcome: store.GuardWaiting, Subject: "SyntaxError"})
	k.wentOff(g, store.GuardRun{At: at.Add(3 * time.Minute), Key: "x4", Incident: "x3", Outcome: store.GuardWaiting, Subject: "KeyError"})
	v := k.auto().Guards[0]
	if len(v.Runs) != autoRuns || v.Runs[0].Errors != 2 || v.Runs[0].Subject != "TypeError" || v.Runs[0].How != howRunning || v.Runs[1].Subject != "old" {
		t.Errorf("%d times, the last %+v", len(v.Runs), v.Runs[0])
	}
	if len(v.Waiting) != 1 || v.Waiting[0].Errors != 2 || v.Waiting[0].How != howWaiting || v.Waiting[0].Subject != "SyntaxError" {
		t.Errorf("those that wait: %+v", v.Waiting)
	}
}

func TestAStoppedGuardSaysWhyAndMarksTheBarAndOneThatCouldNotLookDoesNot(t *testing.T) {
	k := setupHistory(t)
	stopped := k.guarding(store.Guard{Name: "stopped", Kind: store.GuardCI, Start: store.Auto, Cap: 1, On: true})
	unable := k.guarding(store.Guard{Name: "unable", Kind: store.GuardCI, Start: store.Auto, Cap: 1, On: true})
	key := guards.AlertKey(stopped.ID)
	for _, g := range []store.Guard{stopped, unable} {
		if err := k.s.Store.SetFlag(guards.Problem(g.ID), "no answer"); err != nil {
			t.Fatal(err)
		}
	}
	if err := k.s.Store.RaiseAlert(store.Alert{Key: key, Kind: store.AlertGuard, Ref: stopped.ID, Fix: guards.FixGitHub, Why: "401", Times: 3, Since: historyNow.Add(-2 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	marked := func() int {
		code, body := k.do("GET", "/api/frame", "")
		var v frameView
		if err := json.Unmarshal([]byte(body), &v); code != 200 || err != nil {
			t.Fatal(code, body)
		}
		return v.Stopped
	}
	v := k.auto().Guards
	if s := v[0].Stopped; s == nil || s.Key != key || s.Fix != "github" || s.Why != "401" || s.Times != 3 || s.Since.Hour != "10:00" || v[0].Problem != "" {
		t.Errorf("the stopped one: %+v", v[0])
	}
	if v[1].Stopped != nil || v[1].Problem != "no answer" {
		t.Errorf("the one that could not look: %+v", v[1])
	}
	if n := marked(); n != 1 {
		t.Errorf("the bar counts %d stopped", n)
	}
	if code, body := k.do("POST", "/api/alerts/retry", `{"key":"`+key+`"}`); code != 200 {
		t.Fatal(code, body)
	}
	if v = k.auto().Guards; v[0].Stopped != nil || marked() != 0 {
		t.Errorf("tried again it is still stopped: %+v", v[0])
	}
}

func TestWithNothingAutomaticThePageIsEmptyAndNotMissing(t *testing.T) {
	k := setupHistory(t)
	_, body := k.do("GET", "/api/auto", "")
	if !strings.Contains(body, `"schedules":[]`) || !strings.Contains(body, `"guards":[]`) || strings.Contains(body, "null") {
		t.Errorf("with nothing it answers %s", body)
	}
}

func TestAReportIsReadOnceForItsFirstSentence(t *testing.T) {
	k := setupHistory(t)
	sc := k.scheduled("once", config.When{Kind: "week", Days: []string{"mon"}, At: "09:00"}, historyNow)
	k.addRaw("r1", store.Done, reportJSON(t, factory.Report{ReportOnly: true, Written: "All well."}), historyNow.Add(-time.Hour), map[string]any{"report_only": 1})
	k.ran(sc, historyNow, store.ByTime, "r1", "")
	k.auto()
	k.exec(`UPDATE tasks SET report = '{"Written":"Read again."}' WHERE id = 'r1'`)
	if got := k.auto().Schedules[0].Runs[0].Says; got != "All well." {
		t.Errorf("it was read again: %q", got)
	}
}

func TestTheFirstSentenceLeavesTitlesAndFormatOut(t *testing.T) {
	for text, want := range map[string]string{
		"":               "",
		"# Only a title": "",
		"## Resumen\n\nHay 3.5 veces más, p. ej. en `pagos`. Lo demás va bien.": "Hay 3.5 veces más, p. ej. en pagos.",
		"Informe\n=======\n\n- [x] **Todo** _va_ bien\n- Lo demás":              "Todo va bien",
		"**Todo va bien.**\n\nLo demás, igual.":                                 "Todo va bien.",
		"**Resumen:**\n__Nada roto. Nada que hacer.__\nY más.":                  "Nada roto.",
		"**Resumen**\n\nUna línea\nque sigue. Otra.":                            "Una línea que sigue.",
		"---\n\n| a | b |\n|---|---|\n\n```\ncode here\n```\n> ¿Va? Sí.":        "¿Va?",
		strings.Repeat("palabra ", 60):                                          strings.TrimSpace(strings.Repeat("palabra ", 25)) + "…",
	} {
		if got := firstSentence(text); got != want {
			t.Errorf("%q gives %q, not %q", text, got, want)
		}
	}
}

func TestThePageBringsWhatEachCanBeChangedTo(t *testing.T) {
	k := setupHistory(t)
	if err := k.s.Config.Update(func(c *config.Config) error {
		c.Errors = []config.ErrorTracker{{Name: "prod", URL: "https://errors.example", Token: "ERRORS_TOKEN"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for name, slots := range map[string]int{"desk": 2, "talks": 0} {
		d, _, err := k.s.Store.AddDevice(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := k.s.Store.SetMachine(d.ID, name, slots); err != nil {
			t.Fatal(err)
		}
	}
	o := k.auto().Options
	if len(o.Repos) == 0 || o.Repos[0].Repo == "" {
		t.Errorf("its repositories: %+v", o.Repos)
	}
	// A computer that takes no tasks is none to run one on.
	if !slices.Equal(o.Machines, []string{"desk"}) || !slices.Equal(o.Trackers, []string{"prod"}) {
		t.Errorf("its computers and trackers: %+v", o)
	}
	want := []autoKind{{Kind: "ci", Start: "auto", Cap: 1}, {Kind: "errors", Start: "ask", Cap: 3}, {Kind: "stale_pulls", Start: "notify", Days: 3}}
	if !slices.Equal(o.Kinds, want) {
		t.Errorf("what a new guard is: %+v", o.Kinds)
	}
}
