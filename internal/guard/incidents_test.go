package guard

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
)

// timedTracker is a tracker that answers in snake_case inside {"data": [...]}, as trackers that are not Sentry do: it
// lists each issue once its clock reaches when the issue was first seen, reads it whole, and gives its history.
type timedTracker struct {
	mu      sync.Mutex
	now     *time.Time
	issues  []map[string]any
	history map[string][]map[string]any
	// read are the paths of what kamar read besides the lists.
	read []string
}

func (f *timedTracker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer sekret" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.URL.Path == "/api/0/issues/" {
		list := []map[string]any{}
		for _, is := range f.issues {
			if first, _ := time.Parse(time.RFC3339, is["first_seen"].(string)); !first.After(*f.now) {
				list = append(list, is)
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"data": list})
		return
	}
	f.read = append(f.read, r.URL.Path)
	for _, is := range f.issues {
		base := fmt.Sprintf("/api/0/issues/%v/", is["id"])
		switch r.URL.Path {
		case base:
			json.NewEncoder(w).Encode(is)
			return
		case base + "history/":
			if h, ok := f.history[fmt.Sprint(is["id"])]; ok {
				json.NewEncoder(w).Encode(map[string]any{"data": h})
				return
			}
		}
	}
	http.NotFound(w, r)
}

// add lists an issue first seen at first, with count events.
func (f *timedTracker) add(id int, title string, first time.Time, count int) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	is := map[string]any{"id": id, "title": title, "culprit": "worker in " + title, "level": "error", "status": "open", "count": count,
		"project": "api", "first_seen": first.UTC().Format(time.RFC3339), "last_seen": first.UTC().Format(time.RFC3339)}
	f.issues = append(f.issues, is)
	return is
}

// set changes what the tracker says of an issue.
func (f *timedTracker) set(is map[string]any, key string, v any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	is[key] = v
}

// incidentWorld is a world with an errors guard on a timedTracker, of kind other, made at made.
func incidentWorld(t *testing.T, made time.Time, start store.Start, cap int) (*world, *timedTracker, store.Guard) {
	t.Helper()
	w := newWorld(t)
	w.now = made
	tr := &timedTracker{now: &w.now, history: map[string][]map[string]any{}}
	srv := httptest.NewServer(tr)
	t.Cleanup(srv.Close)
	w.cfg.Errors = []config.ErrorTracker{{Name: "prod", URL: srv.URL, Token: "ERRORS_TOKEN", Kind: config.TrackerOther}}
	w.runner.Secrets = func(string) map[string]string { return map[string]string{"ERRORS_TOKEN": "sekret"} }
	g := store.NewGuard(store.GuardErrors)
	g.Name, g.Source, g.Repos, g.Start, g.Cap = "New error", "prod", []string{"/src/r"}, start, cap
	g = w.guard(g)
	// The guard was made at the fake clock's time, so that what the tracker saw before it is not new.
	if _, err := w.store.DB().Exec(`UPDATE guards SET created_at = ? WHERE id = ?`, made.UTC().Format(time.RFC3339), g.ID); err != nil {
		t.Fatal(err)
	}
	g.Created = made
	return w, tr, g
}

// passUntil runs the guards every step, as the tracker's interval allows, until the clock reaches end.
func (w *world) passUntil(end time.Time, step time.Duration) {
	w.t.Helper()
	for !w.now.After(end) {
		w.pass(step)
	}
}

// taskOf is the task a run made or joined.
func (w *world) taskOf(r store.GuardRun) store.Task {
	w.t.Helper()
	task, err := w.store.Get(r.Task)
	if err != nil {
		w.t.Fatalf("run %s: %v", r.Key, err)
	}
	return task
}

func outcomes(runs []store.GuardRun) map[string]string {
	out := map[string]string{}
	for _, r := range runs {
		out[r.Key] = r.Outcome
	}
	return out
}

// New errors the tracker first saw within minutes of each other are one incident: one task investigates them all, about
// the first, and lists the rest.
func TestNewErrorsCloseTogetherAreOneInvestigation(t *testing.T) {
	made := time.Date(2030, 5, 6, 9, 0, 0, 0, time.UTC)
	w, tr, g := incidentWorld(t, made, store.Ask, 3)
	tr.add(1, "ConnectionError: db", made.Add(2*time.Minute), 30)
	tr.add(2, "TimeoutError: cache", made.Add(5*time.Minute), 12)
	tr.add(3, "OperationalError: pool", made.Add(16*time.Minute), 4)
	// Far from the rest: an incident of its own.
	tr.add(4, "KeyError: plan", made.Add(time.Hour), 1)
	w.now = made.Add(2 * time.Hour)
	w.pass(time.Minute)
	runs := w.runs(g.ID)
	if len(runs) != 4 || len(w.tasks()) != 2 {
		t.Fatalf("runs = %v, %d tasks; want two incidents", outcomes(runs), len(w.tasks()))
	}
	got := outcomes(runs)
	want := map[string]string{"error:prod:1": store.GuardTask, "error:prod:2": store.GuardAdded, "error:prod:3": store.GuardAdded, "error:prod:4": store.GuardTask}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("outcomes = %v, want %v", got, want)
	}
	var head store.GuardRun
	for _, r := range runs {
		if r.Key == "error:prod:1" {
			head = r
		}
	}
	for _, r := range runs {
		if r.Key != "error:prod:4" && (r.Incident != "error:prod:1" || r.Task != head.Task || r.Cause != store.CauseNew) {
			t.Errorf("run %s: incident %q, task %q, cause %q", r.Key, r.Incident, r.Task, r.Cause)
		}
	}
	task := w.taskOf(head)
	for _, s := range []string{"Investigate the errors «ConnectionError: db» and 2 more from prod, which came together", "one incident",
		"- «TimeoutError: cache» (worker in TimeoutError: cache), 12 events", "- «OperationalError: pool»", "/issues/3", "QUESTION FOR THE USER"} {
		if !strings.Contains(task.Text, s) {
			t.Errorf("the incident's task does not say %q:\n%s", s, task.Text)
		}
	}
	if strings.Contains(task.Text, "KeyError: plan") || task.Investigates == nil || task.Investigates.ID != "1" {
		t.Errorf("the task is about the first error of its incident alone: %+v", task.Investigates)
	}
}

// A new error of an incident whose task waits to run joins it, and the task lists it; while the task runs, it joins
// the incident in the guard's history; once the task ended, a new error opens another.
func TestANewErrorJoinsTheInvestigationOfItsIncidentWhileItWaitsOrRuns(t *testing.T) {
	made := time.Date(2030, 5, 6, 9, 0, 0, 0, time.UTC)
	w, tr, g := incidentWorld(t, made, store.Auto, 3)
	tr.add(1, "ConnectionError: db", made.Add(time.Minute), 3)
	w.now = made.Add(2 * time.Minute)
	w.pass(10 * time.Minute)
	runs := w.runs(g.ID)
	if len(runs) != 1 || runs[0].Outcome != store.GuardTask {
		t.Fatalf("runs = %v", outcomes(runs))
	}
	head := runs[0]
	// In the backlog, and then queued, it lists each new error.
	for i, is := range []struct {
		id    int
		title string
	}{{2, "TimeoutError: cache"}, {3, "OperationalError: pool"}} {
		if i == 1 {
			if err := w.store.Begin(head.Task, ""); err != nil {
				t.Fatal(err)
			}
		}
		tr.add(is.id, is.title, made.Add(time.Duration(i+1)*10*time.Minute), 5)
		w.pass(10 * time.Minute)
		task := w.taskOf(head)
		if runs := w.runs(g.ID); len(runs) != i+2 || runs[0].Outcome != store.GuardAdded || runs[0].Task != head.Task || len(w.tasks()) != 1 {
			t.Fatalf("runs = %v, %d tasks; want the new error added to the %s task", outcomes(runs), len(w.tasks()), task.State)
		}
		if !strings.Contains(task.Text, fmt.Sprintf("and %d more from prod", i+1)) || !strings.Contains(task.Text, "- «"+is.title+"»") {
			t.Fatalf("the %s task does not list the error that joined it:\n%s", task.State, task.Text)
		}
	}
	task := w.taskOf(head)
	if task.State != store.Queued {
		t.Fatalf("the task is %s", task.State)
	}
	// Running: it joins the incident, and its agent is told of it as it works, as kamar and not as the user.
	if err := w.store.Start(head.Task); err != nil {
		t.Fatal(err)
	}
	tr.add(4, "BrokenPipeError: socket", made.Add(30*time.Minute), 2)
	w.pass(10 * time.Minute)
	if runs := w.runs(g.ID); len(runs) != 4 || runs[0].Outcome != store.GuardAdded || runs[0].Incident != head.Key || runs[0].Task != head.Task || len(w.tasks()) != 1 {
		t.Fatalf("runs = %v, %d tasks; want the new error added to the running task", outcomes(runs), len(w.tasks()))
	}
	if now := w.taskOf(head); now.Text != task.Text {
		t.Errorf("the running task's text changed:\n%s", now.Text)
	}
	told, err := w.store.TakeMessages(head.Task)
	if err != nil || len(told) != 1 || !strings.Contains(told[0], "another error of the same incident") || !strings.Contains(told[0], "«BrokenPipeError: socket»") ||
		!strings.Contains(told[0], "/issues/4") {
		t.Fatalf("the running task's agent was told %q, %v", told, err)
	}
	if said, _ := w.store.MessageCounts(); said[head.Task] != 0 {
		t.Errorf("what kamar told the agent counts as the user's: %v", said)
	}
	// Ended: the next error, close as it is, opens another investigation.
	if err := w.store.Finish(head.Task, store.Done, nil, ""); err != nil {
		t.Fatal(err)
	}
	tr.add(5, "EOFError: stream", made.Add(40*time.Minute), 2)
	w.pass(10 * time.Minute)
	runs = w.runs(g.ID)
	if len(runs) != 5 || runs[0].Outcome != store.GuardTask || runs[0].Incident != "error:prod:5" || len(w.tasks()) != 2 {
		t.Fatalf("runs = %v, %d tasks; want a task of its own once the incident's ended", outcomes(runs), len(w.tasks()))
	}
}

// A task the user edited before it starts keeps what they wrote: the error that joins its incident goes at its end.
func TestAnErrorThatJoinsAnEditedTaskGoesAtItsEnd(t *testing.T) {
	made := time.Date(2030, 5, 6, 9, 0, 0, 0, time.UTC)
	w, tr, g := incidentWorld(t, made, store.Ask, 3)
	tr.add(1, "ConnectionError: db", made.Add(time.Minute), 3)
	w.now = made.Add(2 * time.Minute)
	w.pass(10 * time.Minute)
	head := w.runs(g.ID)[0]
	if err := w.store.SetText(head.Task, "Look at the database first."); err != nil {
		t.Fatal(err)
	}
	tr.add(2, "TimeoutError: cache", made.Add(5*time.Minute), 5)
	w.pass(10 * time.Minute)
	task := w.taskOf(head)
	if !strings.HasPrefix(task.Text, "Look at the database first.\n\nAnother error of the same incident") || !strings.Contains(task.Text, "«TimeoutError: cache»") {
		t.Fatalf("text = %q", task.Text)
	}
}

// An error that was resolved and came back makes a new investigation, which says it is a regression, since which
// release, and what the tracker's history says changed then; it comes back once for each time it does.
func TestAResolvedErrorThatComesBackIsInvestigatedAsARegression(t *testing.T) {
	made := time.Date(2030, 5, 6, 9, 0, 0, 0, time.UTC)
	w, tr, g := incidentWorld(t, made, store.Ask, 3)
	// First seen long before the guard: not new.
	is := tr.add(5, "ValueError: totals", made.Add(-30*24*time.Hour), 40)
	tr.set(is, "status", "resolved")
	tr.set(is, "fixed_in_release", "2.3.0")
	w.now = made.Add(time.Minute)
	w.pass(10 * time.Minute)
	if runs := w.runs(g.ID); len(runs) != 0 {
		t.Fatalf("an old resolved error went off: %v", outcomes(runs))
	}
	back := made.Add(3 * time.Hour)
	tr.set(is, "status", "open")
	tr.set(is, "last_regression", back.Format(time.RFC3339))
	tr.set(is, "last_seen", back.Format(time.RFC3339))
	tr.set(is, "last_release", "2.4.0")
	tr.history["5"] = []map[string]any{
		{"at": made.Add(-2 * 24 * time.Hour).Format(time.RFC3339), "type": "resolved", "data": map[string]any{"version": "2.3.0"}, "user": "ana"},
		{"at": back.Add(-10 * time.Minute).Format(time.RFC3339), "type": "deploy", "data": map[string]any{"version": "2.4.0"}, "message": "totals rounded by the new tax engine"},
		{"at": back.Format(time.RFC3339), "type": "regression", "data": map[string]any{"version": "2.4.0"}},
	}
	w.now = back.Add(5 * time.Minute)
	w.pass(10 * time.Minute)
	runs := w.runs(g.ID)
	if len(runs) != 1 || runs[0].Outcome != store.GuardTask || runs[0].Cause != store.CauseRegression || !strings.HasPrefix(runs[0].Key, "regression:prod:5@") {
		t.Fatalf("runs = %+v, want a regression's task", runs)
	}
	task := w.taskOf(runs[0])
	for _, s := range []string{"Investigate the error «ValueError: totals» from prod, which came back", "It is a regression: it was resolved in release 2.3.0",
		"it came back on " + back.Format(time.RFC3339) + ", in release 2.4.0", "What its history in prod says changed then:",
		"deploy: 2.4.0 · totals rounded by the new tax engine", "resolved: 2.3.0 · ana"} {
		if !strings.Contains(task.Text, s) {
			t.Errorf("the regression's task does not say %q:\n%s", s, task.Text)
		}
	}
	w.pass(10 * time.Minute)
	if len(w.runs(g.ID)) != 1 {
		t.Fatalf("the same regression went off again")
	}
	// Resolved again, it comes back again the next week: another investigation.
	again := back.Add(7 * 24 * time.Hour)
	tr.set(is, "last_regression", again.Format(time.RFC3339))
	w.now = again.Add(5 * time.Minute)
	w.pass(10 * time.Minute)
	if runs := w.runs(g.ID); len(runs) != 2 || runs[0].Cause != store.CauseRegression || runs[0].Outcome != store.GuardTask || len(w.tasks()) != 2 {
		t.Fatalf("runs = %v, want a second regression's task", outcomes(runs))
	}
}

// An error that came back after kamar investigated it as new is a regression too; one that had come back before it
// was new to the guard is not.
func TestARegressionIsOneAfterWhatTheGuardDid(t *testing.T) {
	made := time.Date(2030, 5, 6, 9, 0, 0, 0, time.UTC)
	w, tr, g := incidentWorld(t, made, store.Ask, 3)
	is := tr.add(6, "IndexError: rows", made.Add(time.Minute), 3)
	tr.set(is, "last_regression", made.Add(90*time.Second).Format(time.RFC3339))
	w.now = made.Add(5 * time.Minute)
	w.pass(10 * time.Minute)
	if runs := w.runs(g.ID); len(runs) != 1 || runs[0].Cause != store.CauseNew {
		t.Fatalf("runs = %v, want the new error alone", outcomes(runs))
	}
	w.pass(10 * time.Minute)
	if runs := w.runs(g.ID); len(runs) != 1 {
		t.Fatalf("a regression from before the error was new went off: %v", outcomes(runs))
	}
	tr.set(is, "last_regression", w.now.Add(time.Hour).Format(time.RFC3339))
	w.now = w.now.Add(2 * time.Hour)
	w.pass(10 * time.Minute)
	if runs := w.runs(g.ID); len(runs) != 2 || runs[0].Cause != store.CauseRegression {
		t.Fatalf("runs = %v, want the regression after its investigation", outcomes(runs))
	}
}

// An open error that has more events in an hour than in the whole day before bursts: it makes an investigation, at
// most once a day for each error.
func TestAnOpenErrorThatBurstsIsInvestigatedOnceADay(t *testing.T) {
	made := time.Date(2030, 5, 6, 9, 0, 0, 0, time.UTC)
	w, tr, g := incidentWorld(t, made, store.Ask, 3)
	steady := tr.add(8, "RateLimitError: embeddings", made.Add(-10*24*time.Hour), 100)
	calm := tr.add(9, "KeyError: locale", made.Add(-10*24*time.Hour), 100)
	// A day of few events: kamar keeps their counts as it looks.
	w.now = made.Add(time.Minute)
	for i := range 25 {
		tr.set(steady, "count", 100+i/5)
		tr.set(calm, "count", 100+i*2)
		w.pass(time.Hour)
	}
	if runs := w.runs(g.ID); len(runs) != 0 {
		t.Fatalf("a steady error went off: %v", outcomes(runs))
	}
	// In an hour, more than the whole day before; the other has as many as it had in the hours before.
	tr.set(steady, "count", 100+4+30)
	tr.set(calm, "count", 100+25*2)
	w.pass(5 * time.Minute)
	runs := w.runs(g.ID)
	if len(runs) != 1 || runs[0].Cause != store.CauseBurst || runs[0].Outcome != store.GuardTask || runs[0].Issue != "prod:8" {
		t.Fatalf("runs = %+v, want the burst's task", runs)
	}
	task := w.taskOf(runs[0])
	for _, s := range []string{"Investigate the error «RateLimitError: embeddings» from prod, which bursts", "It is open and it bursts: 30 events in the last hour, more than the 4 of the whole day before."} {
		if !strings.Contains(task.Text, s) {
			t.Errorf("the burst's task does not say %q:\n%s", s, task.Text)
		}
	}
	// Still bursting the same day: no other.
	for i := range 6 {
		tr.set(steady, "count", 134+(i+1)*200)
		w.pass(time.Hour)
	}
	if runs := w.runs(g.ID); len(runs) != 1 {
		t.Fatalf("the same error burst twice in a day: %v", outcomes(runs))
	}
	// It calms down for the rest of the day, then bursts again a day after the first: another investigation.
	n := 134 + 6*200
	for w.now.Before(runs[0].At.Add(Day)) {
		n++
		tr.set(steady, "count", n)
		w.pass(time.Hour)
	}
	tr.set(steady, "count", n+5000)
	w.pass(5 * time.Minute)
	if runs := w.runs(g.ID); len(runs) != 2 || runs[0].Cause != store.CauseBurst {
		t.Fatalf("runs = %v, want a second burst a day later", outcomes(runs))
	}
}

// Past the cap, an incident waits instead of being dropped: what joins it waits with it, and it makes its task once
// the cap allows, in the order the incidents came, ahead of new ones.
func TestWhatIsOverTheCapWaitsAndIsInvestigatedInOrder(t *testing.T) {
	made := time.Date(2030, 5, 6, 9, 0, 0, 0, time.UTC)
	w, tr, g := incidentWorld(t, made, store.Ask, 1)
	tr.add(1, "ConnectionError: db", made.Add(time.Minute), 3)
	tr.add(2, "KeyError: plan", made.Add(time.Hour), 3)
	tr.add(3, "TimeoutError: cache", made.Add(time.Hour+5*time.Minute), 3)
	tr.add(4, "ValueError: totals", made.Add(2*time.Hour), 3)
	w.now = made.Add(3 * time.Hour)
	w.pass(10 * time.Minute)
	got := outcomes(w.runs(g.ID))
	want := map[string]string{"error:prod:1": store.GuardTask, "error:prod:2": store.GuardWaiting, "error:prod:3": store.GuardWaiting, "error:prod:4": store.GuardWaiting}
	if fmt.Sprint(got) != fmt.Sprint(want) || len(w.tasks()) != 1 {
		t.Fatalf("outcomes = %v, %d tasks; want one task and the rest waiting", got, len(w.tasks()))
	}
	// A day later the cap allows one more: the oldest incident that waits, with what joined it.
	w.now = made.Add(3*time.Hour + Day + 2*time.Minute)
	tr.add(5, "OSError: disk", w.now.Add(-time.Minute), 1)
	w.pass(10 * time.Minute)
	runs := w.runs(g.ID)
	got = outcomes(runs)
	want = map[string]string{"error:prod:1": store.GuardTask, "error:prod:2": store.GuardTask, "error:prod:3": store.GuardAdded,
		"error:prod:4": store.GuardWaiting, "error:prod:5": store.GuardWaiting}
	if fmt.Sprint(got) != fmt.Sprint(want) || len(w.tasks()) != 2 {
		t.Fatalf("outcomes = %v, %d tasks; want the oldest incident's task and the rest waiting", got, len(w.tasks()))
	}
	var second store.GuardRun
	for _, r := range runs {
		if r.Key == "error:prod:2" {
			second = r
		}
	}
	if second.TaskedAt.IsZero() || !second.TaskedAt.After(second.At) {
		t.Errorf("the waited task was made at %v, the error came at %v", second.TaskedAt, second.At)
	}
	if text := w.taskOf(second).Text; !strings.Contains(text, "«KeyError: plan» and 1 more") || !strings.Contains(text, "- «TimeoutError: cache»") {
		t.Errorf("the incident that waited does not list what joined it:\n%s", text)
	}
	// And so on, a day at a time, until none waits.
	w.now = w.now.Add(Day)
	w.pass(10 * time.Minute)
	w.now = w.now.Add(Day)
	w.pass(10 * time.Minute)
	runs = w.runs(g.ID)
	for _, r := range runs {
		if r.Outcome == store.GuardWaiting || r.Task == "" {
			t.Errorf("%s still waits: %s", r.Key, r.Outcome)
		}
	}
	var four, five store.GuardRun
	for _, r := range runs {
		switch r.Key {
		case "error:prod:4":
			four = r
		case "error:prod:5":
			five = r
		}
	}
	if !four.TaskedAt.Before(five.TaskedAt) || len(w.tasks()) != 4 {
		t.Errorf("made the task of 4 at %v and of 5 at %v, %d tasks; want them in the order they came", four.TaskedAt, five.TaskedAt, len(w.tasks()))
	}
}

// The series of a real incident on 2026-11-24, from a tracker that is not Sentry: an embeddings provider limited the
// requests after a bulk load, and the tracker first saw issues 7 to 11 between 11:54 and 12:40 UTC, each within 15
// minutes of the one before. kamar looks every five minutes, as they come: one investigation lists the five.
func TestTheIncidentOfFiveErrorsIn46MinutesIsOneInvestigation(t *testing.T) {
	made := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	w, tr, g := incidentWorld(t, made, store.Ask, store.DefaultErrorsCap)
	at := func(h, m int) time.Time { return time.Date(2026, 11, 24, h, m, 0, 0, time.UTC) }
	for _, is := range []struct {
		id    int
		title string
		first time.Time
	}{
		{7, "RateLimitError: embeddings provider answered 429", at(11, 54)},
		{8, "EmbeddingTimeout: batch of 64 chunks", at(12, 2)},
		{9, "RetryError: indexing job gave up after 5 tries", at(12, 13)},
		{10, "IntegrityError: chunk without its embedding", at(12, 26)},
		{11, "SearchError: query vector missing", at(12, 40)},
	} {
		tr.add(is.id, is.title, is.first, 3)
	}
	w.now = at(11, 50)
	w.passUntil(at(13, 30), 5*time.Minute)
	runs := w.runs(g.ID)
	if len(runs) != 5 || len(w.tasks()) != 1 {
		t.Fatalf("runs = %v, %d tasks; want one investigation of the five", outcomes(runs), len(w.tasks()))
	}
	var head store.GuardRun
	for _, r := range runs {
		if r.Incident != "error:prod:7" || r.Outcome == store.GuardWaiting || r.Outcome == store.GuardCapped {
			t.Errorf("run %s: incident %q, %s", r.Key, r.Incident, r.Outcome)
		}
		if r.Key == "error:prod:7" {
			head = r
		}
	}
	task := w.taskOf(head)
	if !strings.Contains(task.Text, "«RateLimitError: embeddings provider answered 429» and 4 more from prod") {
		t.Errorf("the task does not say it is about five errors:\n%s", task.Text)
	}
	for id := 8; id <= 11; id++ {
		if !strings.Contains(task.Text, fmt.Sprintf("/issues/%d\n", id)) {
			t.Errorf("the task does not list issue %d:\n%s", id, task.Text)
		}
	}
	t.Logf("one task, %s, investigates the incident:\n%s", task.ID, task.Text[:strings.Index(task.Text, "\nTo ask prod")])
}

// A new error of an incident whose task's agent waits for the user cannot reach it: it opens an investigation of its
// own instead of being lost.
func TestANewErrorOfAnIncidentWhoseTaskWaitsForTheUserIsInvestigatedApart(t *testing.T) {
	made := time.Date(2030, 5, 6, 9, 0, 0, 0, time.UTC)
	w, tr, g := incidentWorld(t, made, store.Auto, 3)
	tr.add(1, "ConnectionError: db", made.Add(time.Minute), 3)
	w.now = made.Add(2 * time.Minute)
	w.pass(10 * time.Minute)
	head := w.runs(g.ID)[0]
	if err := w.store.Begin(head.Task, ""); err != nil {
		t.Fatal(err)
	}
	if err := w.store.Start(head.Task); err != nil {
		t.Fatal(err)
	}
	if err := w.store.Finish(head.Task, store.Waiting, nil, ""); err != nil {
		t.Fatal(err)
	}
	tr.add(2, "TimeoutError: cache", made.Add(5*time.Minute), 5)
	w.pass(10 * time.Minute)
	runs := w.runs(g.ID)
	if len(runs) != 2 || runs[0].Outcome != store.GuardTask || runs[0].Task == head.Task || runs[0].Incident != "error:prod:2" || len(w.tasks()) != 2 {
		t.Fatalf("runs = %v, %d tasks; want an investigation of its own", outcomes(runs), len(w.tasks()))
	}
}

// An error the tracker says came back, but neither when nor in which release, goes off once while kamar sees it
// regressed with no pause, however long, and again when it comes back after it was resolved.
func TestARegressionWithNoDateNorReleaseComesBackAgain(t *testing.T) {
	made := time.Date(2030, 5, 6, 9, 0, 0, 0, time.UTC)
	w, tr, g := incidentWorld(t, made, store.Ask, 3)
	is := tr.add(5, "ValueError: totals", made.Add(-30*24*time.Hour), 40)
	tr.set(is, "substatus", "regressed")
	tr.set(is, "first_release", nil)
	tr.set(is, "last_release", nil)
	seen := func(at time.Time) { tr.set(is, "last_seen", at.Format(time.RFC3339)) }
	seen(made.Add(time.Hour))
	w.now = made.Add(2 * time.Hour)
	w.pass(10 * time.Minute)
	if runs := w.runs(g.ID); len(runs) != 1 || runs[0].Cause != store.CauseRegression {
		t.Fatalf("runs = %v, want the regression", outcomes(runs))
	}
	// It keeps happening, regressed, for three weeks: the same regression.
	for d := 1; d <= 21; d++ {
		w.now = made.Add(time.Duration(d)*Day + 2*time.Hour)
		seen(w.now.Add(-time.Hour))
		w.pass(10 * time.Minute)
	}
	if runs := w.runs(g.ID); len(runs) != 1 {
		t.Fatalf("runs = %v, want one regression while it stays regressed", outcomes(runs))
	}
	// Resolved, and back the next day: another.
	tr.set(is, "substatus", nil)
	tr.set(is, "status", "resolved")
	w.now = w.now.Add(Day)
	w.pass(10 * time.Minute)
	tr.set(is, "substatus", "regressed")
	tr.set(is, "status", "open")
	w.now = w.now.Add(Day)
	seen(w.now.Add(-time.Hour))
	w.pass(10 * time.Minute)
	if runs := w.runs(g.ID); len(runs) != 2 || runs[0].Cause != store.CauseRegression || runs[0].Key == runs[1].Key {
		t.Fatalf("runs = %+v, want a second regression", runs)
	}
	w.pass(10 * time.Minute)
	if runs := w.runs(g.ID); len(runs) != 2 {
		t.Fatalf("the second regression went off twice: %v", outcomes(runs))
	}
}

// A new error that had already come back when kamar first saw it makes its investigation as new, and no regression
// after it while it stays regressed.
func TestANewErrorThatCameBackIsNoRegressionAfter(t *testing.T) {
	made := time.Date(2030, 5, 6, 9, 0, 0, 0, time.UTC)
	w, tr, g := incidentWorld(t, made, store.Ask, 3)
	is := tr.add(6, "IndexError: rows", made.Add(time.Minute), 3)
	tr.set(is, "substatus", "regressed")
	tr.set(is, "last_release", nil)
	w.now = made.Add(5 * time.Minute)
	for range 3 {
		w.pass(time.Hour)
	}
	if runs := w.runs(g.ID); len(runs) != 1 || runs[0].Cause != store.CauseNew {
		t.Fatalf("runs = %v, want the new error alone", outcomes(runs))
	}
}

// An error told to the agent of a running task that never reads it, as when its last turn already ended, is not lost:
// while the task runs it stays added, and once the task ends it is taken back from the agent and investigated apart.
func TestAnErrorTheRunningAgentNeverReadIsInvestigatedApart(t *testing.T) {
	made := time.Date(2030, 5, 6, 9, 0, 0, 0, time.UTC)
	w, tr, g := incidentWorld(t, made, store.Auto, 3)
	tr.add(1, "ConnectionError: db", made.Add(time.Minute), 3)
	w.now = made.Add(2 * time.Minute)
	w.pass(10 * time.Minute)
	head := w.runs(g.ID)[0]
	if err := w.store.Begin(head.Task, ""); err != nil {
		t.Fatal(err)
	}
	if err := w.store.Start(head.Task); err != nil {
		t.Fatal(err)
	}
	tr.add(2, "TimeoutError: cache", made.Add(5*time.Minute), 5)
	w.pass(10 * time.Minute)
	if runs := w.runs(g.ID); len(runs) != 2 || runs[0].Outcome != store.GuardAdded || runs[0].Task != head.Task {
		t.Fatalf("runs = %v, want the error told to the running task", outcomes(runs))
	}
	// Its reviewer and gates still run: the agent may read it yet.
	w.pass(10 * time.Minute)
	if runs := w.runs(g.ID); runs[0].Outcome != store.GuardAdded || len(w.tasks()) != 1 {
		t.Fatalf("runs = %v, %d tasks, while the task runs", outcomes(runs), len(w.tasks()))
	}
	// It ends without its agent ever reading it.
	if err := w.store.Finish(head.Task, store.Done, nil, ""); err != nil {
		t.Fatal(err)
	}
	w.pass(10 * time.Minute)
	runs := w.runs(g.ID)
	if len(runs) != 2 || runs[0].Key != "error:prod:2" || runs[0].Outcome != store.GuardTask || runs[0].Task == head.Task ||
		runs[0].Incident != "error:prod:2" || len(w.tasks()) != 2 {
		t.Fatalf("runs = %+v, %d tasks; want the error investigated apart", runs[0], len(w.tasks()))
	}
	if task := w.taskOf(runs[0]); !strings.Contains(task.Text, "«TimeoutError: cache» from prod") {
		t.Errorf("its task:\n%s", task.Text)
	}
	if left, _ := w.store.TaskMessages(head.Task); len(left) != 0 {
		t.Errorf("the message the agent never read is still there: %+v", left)
	}
	w.pass(10 * time.Minute)
	if len(w.tasks()) != 2 {
		t.Fatalf("it went off again: %d tasks", len(w.tasks()))
	}
}

// An error regressed with no date nor release that falls out of a full list, past the issues kamar reads, may be
// regressed still: when it shows again, it is the same regression. Left out of a list that is not full, it was
// resolved, and coming back is another.
func TestARegressionOutOfAFullListIsTheSameWhenItShowsAgain(t *testing.T) {
	made := time.Date(2030, 5, 6, 9, 0, 0, 0, time.UTC)
	w, tr, g := incidentWorld(t, made, store.Ask, 3)
	regressed := func() map[string]any {
		is := tr.add(5, "ValueError: totals", made.Add(-30*24*time.Hour), 40)
		tr.set(is, "substatus", "regressed")
		tr.set(is, "last_release", nil)
		return is
	}
	regressed()
	w.now = made.Add(time.Hour)
	w.pass(10 * time.Minute)
	if runs := w.runs(g.ID); len(runs) != 1 || runs[0].Cause != store.CauseRegression {
		t.Fatalf("runs = %v, want the regression", outcomes(runs))
	}
	// A full list of other, older errors leaves it out, and then it shows again.
	tr.issues = nil
	for i := range pageSize {
		tr.add(100+i, fmt.Sprintf("KeyError: k%d", i), made.Add(-40*24*time.Hour), 1)
	}
	w.now = w.now.Add(time.Hour)
	w.pass(10 * time.Minute)
	regressed()
	w.now = w.now.Add(time.Hour)
	w.pass(10 * time.Minute)
	if runs := w.runs(g.ID); len(runs) != 1 {
		t.Fatalf("runs = %v, want the same regression after it fell out of a full list", outcomes(runs))
	}
	// Left out of a list that is not full, it was resolved: back again, it is another.
	tr.issues = nil
	w.now = w.now.Add(time.Hour)
	w.pass(10 * time.Minute)
	regressed()
	w.now = w.now.Add(time.Hour)
	w.pass(10 * time.Minute)
	if runs := w.runs(g.ID); len(runs) != 2 || runs[0].Cause != store.CauseRegression {
		t.Fatalf("runs = %v, want a second regression after it was resolved", outcomes(runs))
	}
}

// An error regressed with no date nor release that falls out of a full list may have been resolved meanwhile, as a
// tracker that lists only the errors nobody resolved does once there are as many as kamar reads: when it shows
// regressed again and its history says it was resolved after kamar first saw it so, it is another regression. Its
// history comes apart, or with the issue, as Sentry's activity does.
func TestARegressionResolvedOutOfAFullListIsAnotherWhenItComesBack(t *testing.T) {
	for _, apart := range []bool{true, false} {
		t.Run(fmt.Sprint("history apart ", apart), func(t *testing.T) {
			made := time.Date(2030, 5, 6, 9, 0, 0, 0, time.UTC)
			w, tr, g := incidentWorld(t, made, store.Ask, 3)
			for i := range pageSize {
				tr.add(100+i, fmt.Sprintf("KeyError: k%d", i), made.Add(-40*24*time.Hour), 1)
			}
			others := tr.issues
			is := tr.add(5, "ValueError: totals", made.Add(-30*24*time.Hour), 40)
			tr.set(is, "substatus", "regressed")
			tr.set(is, "last_release", nil)
			w.now = made.Add(time.Hour)
			w.pass(10 * time.Minute)
			if runs := w.runs(g.ID); len(runs) != 1 || runs[0].Cause != store.CauseRegression {
				t.Fatalf("runs = %v, want the regression", outcomes(runs))
			}
			// Resolved, it leaves the full list; then it comes back.
			tr.mu.Lock()
			tr.issues = others
			tr.mu.Unlock()
			resolved := w.now.Add(30 * time.Minute)
			w.now = w.now.Add(time.Hour)
			w.pass(10 * time.Minute)
			entries := []map[string]any{
				{"type": "set_resolved", "dateCreated": resolved.Format(time.RFC3339)},
				{"type": "set_regression", "dateCreated": w.now.Add(30 * time.Minute).Format(time.RFC3339)},
			}
			tr.mu.Lock()
			if apart {
				tr.history = map[string][]map[string]any{"5": entries}
			} else {
				is["activity"] = entries
			}
			tr.issues = append(tr.issues, is)
			tr.mu.Unlock()
			w.now = w.now.Add(time.Hour)
			w.pass(10 * time.Minute)
			runs := w.runs(g.ID)
			if len(runs) != 2 || runs[0].Cause != store.CauseRegression || runs[0].Task == runs[1].Task {
				t.Fatalf("runs = %v, want a second regression, with its own task, after it was resolved out of sight", outcomes(runs))
			}
			// Seen regressed with no pause since, it stays that one.
			w.now = w.now.Add(time.Hour)
			w.pass(10 * time.Minute)
			if runs := w.runs(g.ID); len(runs) != 2 {
				t.Fatalf("runs = %v, want still two regressions", outcomes(runs))
			}
		})
	}
}
