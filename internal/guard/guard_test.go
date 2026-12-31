package guard

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

// fakeGitHub is GitHub's Actions for one repository, o/r: its runs on main, the jobs of each, their logs and the
// annotations of their check runs. Each rerun of a run's failed jobs counts, and then runs as after says.
type fakeGitHub struct {
	mu     sync.Mutex
	runs   []map[string]any
	jobs   map[int64][]map[string]any
	logs   map[int64]string
	notes  map[int64]string
	reruns map[int64]int
	after  map[int64]string
	// forbid has GitHub refuse to run anything again, as with a token that may not write to Actions; asked counts the
	// lists of runs read.
	forbid bool
	asked  int
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var id int64
	switch p := r.URL.Path; {
	case p == "/user":
		json.NewEncoder(w).Encode(map[string]string{"login": "me"})
	case p == "/repos/o/r/actions/runs":
		f.asked++
		json.NewEncoder(w).Encode(map[string]any{"workflow_runs": f.runs})
	case scan(p, "/repos/o/r/actions/runs/%d/rerun-failed-jobs", &id):
		if f.forbid {
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`{"message":"Resource not accessible by personal access token"}`))
			return
		}
		f.reruns[id]++
		for _, run := range f.runs {
			if run["id"] == id {
				run["status"], run["conclusion"], run["run_attempt"] = "in_progress", "", 2
			}
		}
		w.WriteHeader(http.StatusCreated)
	case scan(p, "/repos/o/r/actions/runs/%d/jobs", &id):
		json.NewEncoder(w).Encode(map[string]any{"jobs": f.jobs[id]})
	case scan(p, "/repos/o/r/actions/runs/%d", &id):
		for _, run := range f.runs {
			if run["id"] == id {
				json.NewEncoder(w).Encode(run)
				return
			}
		}
		http.NotFound(w, r)
	case scan(p, "/repos/o/r/actions/jobs/%d/logs", &id):
		w.Write([]byte(f.logs[id]))
	case scan(p, "/repos/o/r/check-runs/%d/annotations", &id):
		if f.notes[id] == "" {
			w.Write([]byte(`[]`))
			return
		}
		json.NewEncoder(w).Encode([]map[string]any{{"path": ".github", "start_line": 1, "annotation_level": "failure", "message": f.notes[id]}})
	default:
		http.NotFound(w, r)
	}
}

func scan(path, format string, id *int64) bool {
	var rest string
	n, _ := fmt.Sscanf(path, format+"%s", id, &rest)
	return n == 1 && fmt.Sprintf(format, *id) == path
}

// finish ends what was run again of run id, as after says it ends.
func (f *fakeGitHub) finish(id int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, run := range f.runs {
		if run["id"] == id {
			run["status"], run["conclusion"] = "completed", f.after[id]
		}
	}
}

func pushRun(id int64, sha, conclusion string, created time.Time) map[string]any {
	return map[string]any{"id": id, "name": "test", "head_sha": sha, "head_branch": "main", "event": "push", "status": "completed",
		"conclusion": conclusion, "created_at": created, "updated_at": created, "html_url": fmt.Sprintf("https://github.com/o/r/actions/runs/%d", id),
		"run_attempt": 1, "head_commit": map[string]string{"message": "commit " + sha + "\n\nits body"}}
}

type world struct {
	t      *testing.T
	store  *store.Store
	gh     *fakeGitHub
	runner *Runner
	cfg    config.Config
	now    time.Time
}

var start = time.Date(2030, 5, 6, 9, 0, 0, 0, time.UTC)

func newWorld(t *testing.T) *world {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	gh := &fakeGitHub{jobs: map[int64][]map[string]any{}, logs: map[int64]string{}, notes: map[int64]string{}, reruns: map[int64]int{}, after: map[int64]string{}}
	srv := httptest.NewServer(gh)
	t.Cleanup(srv.Close)
	w := &world{t: t, store: s, gh: gh, now: start,
		cfg: config.Config{Repos: []config.Repo{{Source: "/src/r", Base: "main", Gates: []string{"test=go test ./..."}}}}}
	w.runner = &Runner{Store: s, Config: func() config.Config { return w.cfg }, Pause: plan.Limits{FiveHour: 0.9, SevenDay: 0.9},
		GitHub: func(ctx context.Context, source string) (github.Repo, github.Client, error) {
			return github.Repo{Owner: "o", Name: "r"}, github.Client{Token: "t", API: srv.URL}, nil
		}}
	return w
}

func (w *world) guard(g store.Guard) store.Guard {
	w.t.Helper()
	g, err := w.store.AddGuard(g)
	if err != nil {
		w.t.Fatal(err)
	}
	return g
}

// pass runs the guards at the fake clock's time, which then moves on by d.
func (w *world) pass(d time.Duration) {
	w.t.Helper()
	if err := w.runner.Pass(context.Background(), w.now); err != nil {
		w.t.Fatal(err)
	}
	w.now = w.now.Add(d)
}

func (w *world) runs(id string) []store.GuardRun {
	w.t.Helper()
	runs, err := w.store.GuardRuns(id, 100)
	if err != nil {
		w.t.Fatal(err)
	}
	return runs
}

func (w *world) tasks() []store.Task {
	w.t.Helper()
	ts, err := w.store.List(1000)
	if err != nil {
		w.t.Fatal(err)
	}
	return ts
}

// redMain has o/r's main fail on c3 and c2 after c1 passed, as the watcher keeps it.
func (w *world) redMain() {
	w.t.Helper()
	w.gh.runs = []map[string]any{pushRun(3, "c3c3c3c3c3", "failure", start.Add(-time.Hour)), pushRun(2, "c2c2c2c2c2", "failure", start.Add(-2*time.Hour)),
		pushRun(1, "c1c1c1c1c1", "success", start.Add(-3*time.Hour))}
	w.gh.jobs[3] = []map[string]any{{"id": 31, "name": "go test", "status": "completed", "conclusion": "failure", "html_url": "https://github.com/o/r/jobs/31"},
		{"id": 32, "name": "lint", "status": "completed", "conclusion": "success"}}
	w.gh.logs[31] = "2030-05-06T08:00:00.0000000Z === RUN   TestPlanStillAtItsLimit\n2030-05-06T08:00:01.0000000Z --- FAIL: TestPlanStillAtItsLimit (0.01s)\n" +
		"2030-05-06T08:00:01.0000000Z     plan_test.go:42: want 90%, got 91%\nFAIL\tgithub.com/o/r/plan\t0.2s\n"
	ci := store.BranchCI{Branch: "main", State: "failing", Workflow: "test", URL: "https://github.com/o/r/actions/runs/2", Since: start.Add(-2 * time.Hour),
		Read: start, Green: "c1c1c1c1c1", GreenAt: start.Add(-3 * time.Hour)}
	if err := w.store.SetBranchCI("o/r", &ci); err != nil {
		w.t.Fatal(err)
	}
}

// watched has the watcher read main, whose runs are these, the newest first.
func (w *world) watched(runs ...map[string]any) {
	w.t.Helper()
	w.gh.mu.Lock()
	w.gh.runs = runs
	w.gh.mu.Unlock()
	w.look()
}

// look has the watcher read main as it is now.
func (w *world) look() {
	w.t.Helper()
	gr, client, _ := w.runner.GitHub(context.Background(), "/src/r")
	runs, err := client.Runs(context.Background(), gr, "main")
	if err != nil {
		w.t.Fatal(err)
	}
	ci, _ := watch.CIOf(runs, "main")
	ci.Green, ci.GreenAt = watch.LastGreen(runs, "main")
	if err := w.store.SetBranchCI("o/r", &ci); err != nil {
		w.t.Fatal(err)
	}
}

// going is a run of a push to main that has not ended.
func going(id int64, sha string, created time.Time) map[string]any {
	run := pushRun(id, sha, "", created)
	run["status"] = "in_progress"
	return run
}

func ciGuard() store.Guard {
	g := store.NewGuard(store.GuardCI)
	g.Name = "Red main"
	return g
}

func TestRedMainRunsAgainOnceAndGreenAgainMakesNoTask(t *testing.T) {
	w := newWorld(t)
	g := w.guard(ciGuard())
	w.redMain()
	w.pass(time.Minute)
	if w.gh.reruns[3] != 1 {
		t.Fatalf("reruns of the latest failed run = %v, want one", w.gh.reruns)
	}
	w.pass(time.Minute)
	if w.gh.reruns[3] != 1 || len(w.runs(g.ID)) != 0 {
		t.Fatalf("while the jobs run again it ran them again or decided: %v, %+v", w.gh.reruns, w.runs(g.ID))
	}
	w.gh.after[3] = "success"
	w.gh.finish(3)
	w.pass(time.Minute)
	runs := w.runs(g.ID)
	if len(runs) != 1 || runs[0].Outcome != store.GuardFlaky || runs[0].Detail != "TestPlanStillAtItsLimit" || runs[0].Repo != "o/r" || runs[0].Task != "" {
		t.Fatalf("runs = %+v, want one flaky naming the test", runs)
	}
	if ts := w.tasks(); len(ts) != 0 {
		t.Fatalf("a flaky failure made tasks: %+v", ts)
	}
	w.pass(time.Minute)
	w.pass(time.Minute)
	if w.gh.reruns[3] != 1 || len(w.runs(g.ID)) != 1 {
		t.Fatalf("the same red main went off again: %v, %+v", w.gh.reruns, w.runs(g.ID))
	}
}

func TestRedMainThatStaysRedMakesATaskWithTheLogAndTheCommitThatBrokeIt(t *testing.T) {
	w := newWorld(t)
	w.cfg.Strange.Language = "es"
	g := w.guard(ciGuard())
	w.redMain()
	w.pass(time.Minute)
	w.gh.after[3] = "failure"
	w.gh.finish(3)
	w.pass(time.Minute)
	runs := w.runs(g.ID)
	if len(runs) != 1 || runs[0].Outcome != store.GuardTask || runs[0].Task == "" {
		t.Fatalf("runs = %+v, want one that made a task", runs)
	}
	task, err := w.store.Get(runs[0].Task)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Arregla el CI de `main` en o/r", "c2c2c2c (commit c2c2c2c2c2)", "(c1c1c1c)", "--- FAIL: TestPlanStillAtItsLimit",
		"plan_test.go:42: want 90%, got 91%", "https://github.com/o/r/jobs/31", "Tests que fallan: TestPlanStillAtItsLimit"} {
		if !strings.Contains(task.Text, want) {
			t.Errorf("the task does not say %q:\n%s", want, task.Text)
		}
	}
	if task.Guard != g.ID || task.State != store.Backlog || task.Start != store.Auto || task.Source != "/src/r" || task.Base != "main" || len(task.Gates) != 1 {
		t.Errorf("task = %+v", task)
	}
	// The task of red main changes the code and opens its pull request, as ever: only errors are investigated.
	if !task.WantsPR || task.ReportOnly || task.Investigates != nil || strings.Contains(task.Text, "<method>") {
		t.Errorf("the task of red main is not one that fixes it with a pull request: %+v", task)
	}
	for range 3 {
		w.pass(time.Hour)
	}
	if w.gh.reruns[3] != 1 || len(w.tasks()) != 1 {
		t.Fatalf("main still red made more: reruns %v, %d tasks", w.gh.reruns, len(w.tasks()))
	}
	// Green again, then red on another commit: a new failure of its own.
	ci, _, _ := w.store.BranchCIOf("o/r")
	ci.State = "passing"
	w.store.SetBranchCI("o/r", &ci)
	w.pass(time.Minute)
	w.gh.runs = append([]map[string]any{pushRun(5, "c5c5c5c5c5", "failure", w.now)}, pushRun(4, "c4c4c4c4c4", "success", w.now.Add(-time.Minute)))
	w.gh.jobs[5] = w.gh.jobs[3]
	ci.State, ci.Since, ci.Green = "failing", w.now, "c4c4c4c4c4"
	w.store.SetBranchCI("o/r", &ci)
	w.pass(time.Minute)
	if w.gh.reruns[5] != 1 {
		t.Fatalf("a new red main was not run again: %v", w.gh.reruns)
	}
}

func TestRunsAnotherPushCancelledNeitherSetTheGuardOffNorBrokeMain(t *testing.T) {
	w := newWorld(t)
	g := w.guard(ciGuard())
	at := func(m int) time.Time { return start.Add(time.Duration(m) * time.Minute) }
	c1, c2 := pushRun(1, "c1c1c1c1c1", "success", at(1)), pushRun(2, "c2c2c2c2c2", "cancelled", at(2))
	quiet := func(when string) {
		t.Helper()
		w.pass(time.Minute)
		if len(w.gh.reruns) != 0 || len(w.runs(g.ID)) != 0 || len(w.tasks()) != 0 {
			t.Fatalf("%s: ran again %v, told %+v", when, w.gh.reruns, w.runs(g.ID))
		}
	}
	w.watched(going(3, "c3c3c3c3c3", at(3)), c2, c1)
	quiet("while the newer run goes")
	c3 := pushRun(3, "c3c3c3c3c3", "success", at(3))
	w.watched(c3, c2, c1)
	quiet("once it passed")

	c4, c5, c6 := pushRun(4, "c4c4c4c4c4", "cancelled", at(4)), pushRun(5, "c5c5c5c5c5", "failure", at(5)), pushRun(6, "c6c6c6c6c6", "cancelled", at(6))
	w.gh.jobs[5] = []map[string]any{{"id": 51, "name": "go test", "status": "completed", "conclusion": "failure"}}
	w.watched(going(7, "c7c7c7c7c7", at(7)), c6, c5, c4, c3, c2, c1)
	w.pass(time.Minute)
	if len(w.gh.reruns) != 1 || w.gh.reruns[5] != 1 {
		t.Fatalf("ran again %v, want the run that failed alone", w.gh.reruns)
	}
	w.gh.after[5] = "failure"
	w.gh.finish(5)
	w.look()
	w.pass(time.Minute)
	runs := w.runs(g.ID)
	if len(runs) != 1 || runs[0].Outcome != store.GuardTask {
		t.Fatalf("runs = %+v, want one that made a task", runs)
	}
	task, err := w.store.Get(runs[0].Task)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(task.Text, "since commit c5c5c5c (commit c5c5c5c5c5)") || !strings.Contains(task.Text, "(c3c3c3c)") {
		t.Errorf("the task blames another commit than the one that failed:\n%s", task.Text)
	}
}

func TestAFailureWhoseRunAgainAPushCancelsIsUpToTheNewerRun(t *testing.T) {
	for _, ends := range []string{"success", "failure"} {
		t.Run(ends, func(t *testing.T) {
			w := newWorld(t)
			g := w.guard(ciGuard())
			w.redMain()
			w.pass(time.Minute)
			w.gh.after[3] = "cancelled"
			w.gh.finish(3)
			c4 := going(4, "c4c4c4c4c4", w.now)
			w.gh.jobs[4] = w.gh.jobs[3]
			w.watched(append([]map[string]any{c4}, w.gh.runs...)...)
			for range 3 {
				w.pass(time.Minute)
			}
			if len(w.gh.reruns) != 1 || w.gh.reruns[3] != 1 || len(w.runs(g.ID)) != 0 || len(w.tasks()) != 0 {
				t.Fatalf("while the newer run goes: ran again %v, told %+v", w.gh.reruns, w.runs(g.ID))
			}
			w.gh.after[4] = ends
			w.gh.finish(4)
			w.look()
			w.pass(time.Minute)
			w.pass(time.Minute)
			if ends == "success" {
				if len(w.gh.reruns) != 1 || len(w.runs(g.ID)) != 0 || len(w.tasks()) != 0 {
					t.Fatalf("main green again ran again %v, told %+v", w.gh.reruns, w.runs(g.ID))
				}
				return
			}
			if len(w.gh.reruns) != 2 || w.gh.reruns[4] != 1 {
				t.Fatalf("the newer run failed and was not run again: %v", w.gh.reruns)
			}
			w.gh.finish(4)
			w.look()
			w.pass(time.Minute)
			if runs := w.runs(g.ID); len(runs) != 1 || runs[0].Outcome != store.GuardTask {
				t.Fatalf("runs = %+v, want one that made a task", runs)
			}
		})
	}
}

// Nobody tries the commits of a run cancelled with no newer one, as by hand: main is taken for red until one does.
func TestARunCancelledWithNoNewerOneIsRunAgain(t *testing.T) {
	w := newWorld(t)
	w.guard(ciGuard())
	w.watched(pushRun(2, "c2c2c2c2c2", "cancelled", start.Add(-time.Hour)), pushRun(1, "c1c1c1c1c1", "success", start.Add(-2*time.Hour)))
	w.pass(time.Minute)
	if w.gh.reruns[2] != 1 {
		t.Errorf("ran again %v, want the cancelled run", w.gh.reruns)
	}
}

func TestATaskOfRedMainKeepsToTheCapAndThePlan(t *testing.T) {
	w := newWorld(t)
	g := w.guard(ciGuard())
	w.redMain()
	w.store.SetUsageAt(agent.Usage{FiveHour: agent.Window{Utilization: 0.95, ResetsAt: start.Add(time.Hour)}}, start)
	w.pass(time.Minute)
	w.gh.after[3] = "failure"
	w.gh.finish(3)
	w.pass(time.Minute)
	if len(w.tasks()) != 0 || len(w.runs(g.ID)) != 0 {
		t.Fatalf("over the plan's threshold it made a task: %+v", w.runs(g.ID))
	}
	w.store.SetUsageAt(agent.Usage{}, w.now)
	w.pass(time.Minute)
	if runs := w.runs(g.ID); len(runs) != 1 || runs[0].Outcome != store.GuardTask {
		t.Fatalf("once the plan allows it: %+v", runs)
	}
	// A second red main the same day goes over the cap of one.
	ci, _, _ := w.store.BranchCIOf("o/r")
	ci.State = "passing"
	w.store.SetBranchCI("o/r", &ci)
	w.pass(time.Minute)
	w.gh.runs = append([]map[string]any{pushRun(5, "c5c5c5c5c5", "failure", w.now), pushRun(4, "c4c4c4c4c4", "success", w.now.Add(-time.Minute))}, w.gh.runs...)
	w.gh.jobs[5] = w.gh.jobs[3]
	ci.State, ci.Since, ci.Green = "failing", w.now, "c4c4c4c4c4"
	w.store.SetBranchCI("o/r", &ci)
	w.pass(time.Minute)
	w.gh.after[5] = "failure"
	w.gh.finish(5)
	w.pass(time.Minute)
	if runs := w.runs(g.ID); len(runs) != 2 || runs[0].Outcome != store.GuardCapped || len(w.tasks()) != 1 {
		t.Fatalf("over the cap: %+v", runs)
	}
}

func TestCIGitHubDidNotStartForBillingOnlyTells(t *testing.T) {
	w := newWorld(t)
	g := w.guard(ciGuard())
	w.redMain()
	w.gh.notes[31] = "The job was not started because recent account payments have failed or your spending limit needs to be increased. Please check the 'Billing & plans' section in your settings"
	w.gh.logs[31] = ""
	w.pass(time.Minute)
	w.pass(time.Minute)
	runs := w.runs(g.ID)
	if len(runs) != 1 || runs[0].Outcome != store.GuardBilling || !strings.Contains(runs[0].Detail, "job was not started") {
		t.Fatalf("runs = %+v, want one that tells of the billing", runs)
	}
	if len(w.gh.reruns) != 0 || len(w.tasks()) != 0 {
		t.Fatalf("billing ran jobs again or made tasks: %v, %d", w.gh.reruns, len(w.tasks()))
	}
}

func TestACIGuardThatOnlyTellsRunsNothingAgain(t *testing.T) {
	w := newWorld(t)
	g := ciGuard()
	g.Start = store.Notify
	g = w.guard(g)
	w.redMain()
	w.pass(time.Minute)
	w.pass(time.Minute)
	if runs := w.runs(g.ID); len(runs) != 1 || runs[0].Outcome != store.GuardTold || len(w.gh.reruns) != 0 || len(w.tasks()) != 0 {
		t.Fatalf("runs = %+v, reruns %v", runs, w.gh.reruns)
	}
}

// fakeTracker is an error tracker compatible with Sentry, with its issues.
type fakeTracker struct {
	mu     sync.Mutex
	issues []map[string]any
	// asked are the times kamar asked for its list of new issues, recent those it asked for the issues last seen latest,
	// and whole the paths of the issues it read whole.
	asked  []*http.Request
	recent []*http.Request
	whole  []string
}

func (f *fakeTracker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path != "/api/0/issues/" {
		f.whole = append(f.whole, r.URL.Path)
		http.NotFound(w, r)
		return
	}
	if r.URL.Query().Get("sort") == byFirstSeen {
		f.asked = append(f.asked, r)
	} else {
		f.recent = append(f.recent, r)
	}
	if r.Header.Get("Authorization") != "Bearer sekret" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	json.NewEncoder(w).Encode(f.issues)
}

func (f *fakeTracker) add(id string, seen time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.issues = append([]map[string]any{{"id": id, "title": "TypeError: " + id, "culprit": "app/views.py in " + id, "level": "error",
		"count": "4", "permalink": "https://errors.example/issues/" + id, "firstSeen": seen, "lastSeen": seen}}, f.issues...)
}

// Each new error far from the rest in time is an incident of its own, which makes its task once; past the cap, the
// rest wait, and make their tasks the next day, before a new one.
func TestANewErrorMakesItsTaskOnceAndWhatIsOverTheCapWaits(t *testing.T) {
	w := newWorld(t)
	tr := &fakeTracker{}
	srv := httptest.NewServer(tr)
	t.Cleanup(srv.Close)
	w.cfg.Errors = []config.ErrorTracker{{Name: "prod", URL: srv.URL, Token: "ERRORS_TOKEN", Project: "7", Environment: "production"}}
	w.runner.Secrets = func(source string) map[string]string {
		if source != "/src/r" {
			return nil
		}
		return map[string]string{"ERRORS_TOKEN": "sekret"}
	}
	g := store.NewGuard(store.GuardErrors)
	g.Name, g.Source, g.Repos = "New error", "prod", []string{"/src/r"}
	g = w.guard(g)
	tr.add("old", g.Created.Add(-time.Hour))
	for i := range 5 {
		tr.add(fmt.Sprintf("e%d", i), g.Created.Add(time.Duration(i+1)*(IncidentWindow+5*time.Minute)))
	}
	w.now = g.Created.Add(3 * time.Hour)
	w.pass(time.Minute)
	runs := w.runs(g.ID)
	if len(runs) != 5 {
		t.Fatalf("runs = %+v, want one for each new error", runs)
	}
	outcomes := map[string]string{}
	for _, r := range runs {
		outcomes[r.Key] = r.Outcome
		if r.Outcome == store.GuardTask {
			task, _ := w.store.Get(r.Task)
			if task.Start != store.Ask || !strings.Contains(task.Text, "TypeError: "+strings.TrimPrefix(r.Key, "error:prod:")) ||
				!strings.Contains(task.Text, "https://errors.example/issues/") {
				t.Errorf("task = %+v", task)
			}
		}
	}
	want := map[string]string{"error:prod:e0": store.GuardTask, "error:prod:e1": store.GuardTask, "error:prod:e2": store.GuardTask,
		"error:prod:e3": store.GuardWaiting, "error:prod:e4": store.GuardWaiting}
	if fmt.Sprint(outcomes) != fmt.Sprint(want) || len(w.tasks()) != store.DefaultErrorsCap {
		t.Fatalf("outcomes = %v, %d tasks; want the cap of %d and the rest waiting", outcomes, len(w.tasks()), store.DefaultErrorsCap)
	}
	q := tr.asked[0].URL.Query()
	if q.Get("sort") != "first_seen" || q.Get("query") != "is:unresolved" || q.Get("project") != "7" || q.Get("environment") != "production" {
		t.Errorf("asked %s", tr.asked[0].URL)
	}
	if q := tr.recent[0].URL.Query(); q.Get("sort") != "last_seen" || q.Get("query") != "is:unresolved" || q.Get("project") != "7" {
		t.Errorf("asked for the errors last seen latest with %s", tr.recent[0].URL)
	}
	w.pass(time.Minute)
	if len(tr.asked) != 1 {
		t.Fatalf("asked the tracker %d times before its interval", len(tr.asked))
	}
	w.now = w.now.Add(10 * time.Minute)
	w.pass(time.Minute)
	if len(tr.asked) != 2 || len(w.runs(g.ID)) != 5 || len(w.tasks()) != store.DefaultErrorsCap {
		t.Fatalf("the same errors went off again: %d runs, %d tasks", len(w.runs(g.ID)), len(w.tasks()))
	}
	// The next day, the errors that waited make their tasks, and then a new error makes its own.
	w.now = w.now.Add(Day)
	tr.add("e9", w.now.Add(-time.Minute))
	w.pass(time.Minute)
	runs = w.runs(g.ID)
	if runs[0].Outcome != store.GuardTask || runs[0].Key != "error:prod:e9" || len(w.tasks()) != store.DefaultErrorsCap+3 {
		t.Fatalf("a new error the next day: %+v, %d tasks", runs[0], len(w.tasks()))
	}
	for _, r := range runs {
		if r.Outcome != store.GuardTask || r.Task == "" {
			t.Errorf("%s: %s, want its task", r.Key, r.Outcome)
		}
	}
}

// A tracker that answers {"data": [...]} in snake_case, with numeric ids and counts, its project as text and no
// permalink, is read too: each new error makes its task, linked to issues/<id> under the tracker's URL.
func TestANewErrorFromATrackerThatAnswersWithDataMakesItsTask(t *testing.T) {
	w := newWorld(t)
	var seen, old string
	issue := func(id int, title string, first string) map[string]any {
		return map[string]any{"id": id, "count": 3, "title": title, "culprit": "app/views.py in export", "level": "error",
			"status": "open", "type": "error", "project": "api", "project_id": 1, "first_seen": first, "last_seen": first,
			"assignee": nil, "first_release": "1.4.0", "last_release": "1.4.1", "last_regression": nil, "fixed_in_release": nil,
			"resolved_in_release": nil, "user_count": 2}
	}
	var asked *http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/0/issues/" || r.Header.Get("Authorization") != "Bearer sekret" {
			http.NotFound(rw, r)
			return
		}
		asked = r
		json.NewEncoder(rw).Encode(map[string]any{"data": []map[string]any{
			issue(13, "TypeError: export", seen),
			issue(12, "KeyError: old", old),
		}})
	}))
	t.Cleanup(srv.Close)
	w.cfg.Errors = []config.ErrorTracker{{Name: "prod", URL: srv.URL + "/", Token: "ERRORS_TOKEN", Query: "is:open"}}
	w.runner.Secrets = func(string) map[string]string { return map[string]string{"ERRORS_TOKEN": "sekret"} }
	g := store.NewGuard(store.GuardErrors)
	g.Name, g.Source, g.Repos = "New error", "prod", []string{"/src/r"}
	g = w.guard(g)
	seen, old = g.Created.Add(30*time.Second).Format(time.RFC3339Nano), g.Created.Add(-time.Hour).Format(time.RFC3339Nano)
	w.now = g.Created.Add(time.Minute)
	w.pass(time.Minute)
	if p, _, _ := w.store.Flag(Problem(g.ID)); p != "" {
		t.Fatalf("problem = %q", p)
	}
	runs := w.runs(g.ID)
	if len(runs) != 1 || runs[0].Outcome != store.GuardTask || runs[0].Key != "error:prod:13" || runs[0].URL != srv.URL+"/issues/13" {
		t.Fatalf("runs = %+v, want a task for issue 13 alone, linked to its page", runs)
	}
	task, _ := w.store.Get(runs[0].Task)
	for _, want := range []string{"TypeError: export", "app/views.py in export", "3 events, 2 users", "first 1.4.0, last 1.4.1", seen[:19], srv.URL + "/issues/13"} {
		if !strings.Contains(task.Text, want) {
			t.Errorf("task text lacks %q:\n%s", want, task.Text)
		}
	}
	if q := asked.URL.Query().Get("query"); q != "is:open" {
		t.Errorf("asked with query %q", q)
	}
}

func TestReadIssuesInBothForms(t *testing.T) {
	sentry := `[{"id": "42", "shortId": "API-1", "title": "T", "count": "7", "permalink": "https://s.example/i/42",
		"firstSeen": "2030-05-06T08:00:00Z", "lastSeen": "2030-05-06T09:00:00Z", "project": {"slug": "api"}}]`
	data := `{"data": [{"id": 13, "title": "T", "count": 1, "project": "backend", "project_id": 1,
		"first_seen": "2026-11-30T12:56:23.448917Z", "last_seen": "2026-11-30T13:00:00Z", "level": "error", "status": "open"}]}`
	got, err := readIssues([]byte(sentry), "https://s.example")
	if err != nil || len(got) != 1 || got[0].ID != "42" || got[0].Count != 7 || got[0].Project != "api" ||
		got[0].URL != "https://s.example/i/42" || got[0].FirstSeen.Hour() != 8 || got[0].LastSeen.Hour() != 9 {
		t.Fatalf("Sentry's list = %+v, %v", got, err)
	}
	got, err = readIssues([]byte(data), "https://errors.example")
	if err != nil || len(got) != 1 || got[0].ID != "13" || got[0].Count != 1 || got[0].Project != "backend" ||
		got[0].URL != "https://errors.example/issues/13" || got[0].Level != "error" ||
		!got[0].FirstSeen.Equal(time.Date(2026, 11, 30, 12, 56, 23, 448917000, time.UTC)) || got[0].LastSeen.Minute() != 0 {
		t.Fatalf("the list inside data = %+v, %v", got, err)
	}
	if _, err := readIssues([]byte(`{"detail": "no"}`), ""); err == nil {
		t.Error("an object without data was read as no issues")
	}
}

func TestAnErrorTrackerWithoutItsTokenSaysSo(t *testing.T) {
	w := newWorld(t)
	w.cfg.Errors = []config.ErrorTracker{{Name: "prod", URL: "https://errors.example", Token: "ERRORS_TOKEN"}}
	g := store.NewGuard(store.GuardErrors)
	g.Name, g.Source, g.Repos = "New error", "prod", []string{"/src/r"}
	g = w.guard(g)
	if err := w.runner.Pass(context.Background(), w.now); err == nil || !strings.Contains(err.Error(), "ERRORS_TOKEN") {
		t.Fatalf("Pass = %v", err)
	}
	if why, _, _ := w.store.Flag(Problem(g.ID)); !strings.Contains(why, "no secret ERRORS_TOKEN") {
		t.Fatalf("problem = %q", why)
	}
}

func TestAStalePullOfSomeoneElseGoesToTheInboxOnce(t *testing.T) {
	w := newWorld(t)
	g := store.NewGuard(store.GuardStale)
	g.Name = "Stale pull"
	g = w.guard(g)
	save := func(n int, author string, updated time.Time, task string, draft bool) {
		p := github.Pull{Number: n, Title: fmt.Sprintf("Change %d", n), Author: author, State: "open", Draft: draft, Head: "feature", HeadSHA: "h",
			Base: "main", URL: fmt.Sprintf("https://github.com/o/r/pull/%d", n), Created: updated, Updated: updated}
		if err := w.store.SavePull(store.Pull{Repo: "o/r", Pull: p, TaskID: task}); err != nil {
			t.Fatal(err)
		}
	}
	save(1, "someone", start.Add(-5*Day), "", false)
	save(2, "someone", start.Add(-Day), "", false)
	save(3, "kamar-bot", start.Add(-5*Day), "t1", false)
	save(4, "me", start.Add(-5*Day), "", false)
	save(5, "someone", start.Add(-5*Day), "", true)
	brief, _ := json.Marshal(map[string]any{"summary": "Moves the exports to a queue"})
	if err := w.store.SetBrief("o/r", 1, "h", brief); err != nil {
		t.Fatal(err)
	}
	w.pass(time.Hour)
	w.pass(time.Hour)
	runs := w.runs(g.ID)
	if len(runs) != 1 || runs[0].Outcome != store.GuardTold || runs[0].Subject != "#1 Change 1" || runs[0].Who != "someone" ||
		runs[0].Detail != "Moves the exports to a queue" || runs[0].URL != "https://github.com/o/r/pull/1" {
		t.Fatalf("runs = %+v, want #1 once with its brief", runs)
	}
	if len(w.tasks()) != 0 {
		t.Fatal("a stale pull request made a task")
	}
	// Two more days and #2 sits too; #1, still idle, is not told again.
	w.now = w.now.Add(2 * Day)
	w.pass(time.Hour)
	if runs := w.runs(g.ID); len(runs) != 2 || runs[0].Subject != "#2 Change 2" {
		t.Fatalf("runs = %+v", runs)
	}
}

func TestFailedTestsFromTheLogsOfSeveralRunners(t *testing.T) {
	log := strings.Join([]string{
		"2030-05-06T08:00:01Z --- FAIL: TestPlanStillAtItsLimit (0.01s)",
		"2030-05-06T08:00:01Z     --- FAIL: TestPlanStillAtItsLimit/at_90 (0.00s)",
		"FAILED tests/test_exports.py::test_export_queue - AssertionError",
		"test store::tests::keeps_order ... FAILED",
		"   × renders the inbox (12 ms)",
		"--- FAIL: TestPlanStillAtItsLimit (0.01s)",
	}, "\n")
	got := failedTests(log)
	want := []string{"TestPlanStillAtItsLimit", "TestPlanStillAtItsLimit/at_90", "tests/test_exports.py::test_export_queue", "store::tests::keeps_order", "renders the inbox"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("failedTests = %q, want %q", got, want)
	}
}

func TestTheCommitThatBrokeMainIsTheFirstRedAfterTheLastGreen(t *testing.T) {
	run := func(id int64, sha, flow, conclusion string) github.Run {
		return github.Run{ID: id, SHA: sha, Workflow: flow, Branch: "main", Event: "push", Status: "completed", Conclusion: conclusion}
	}
	runs := []github.Run{run(5, "c5", "test", "failure"), run(4, "c4", "lint", "success"), run(3, "c3", "test", "failure"), run(2, "c2", "test", "success"),
		run(1, "c1", "test", "failure")}
	if got := firstRed(runs, "main", "c2"); got.SHA != "c3" {
		t.Errorf("after green c2: %s, want c3", got.SHA)
	}
	if got := firstRed(runs, "main", ""); got.SHA != "c3" {
		t.Errorf("without a green commit: %s, want c3, where test failed after it last passed", got.SHA)
	}
	if got := latestFailed(runs, "main"); len(got) != 1 || got[0].ID != 5 {
		t.Errorf("latest failed = %+v, want run 5 alone", got)
	}
}

func TestRedMainKamarCannotRunAgainTellsOnceAndDoesNotAskAgain(t *testing.T) {
	w := newWorld(t)
	g := w.guard(ciGuard())
	w.redMain()
	w.gh.forbid = true
	if err := w.runner.Pass(context.Background(), w.now); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("Pass = %v, want GitHub's refusal", err)
	}
	for range 3 {
		w.now = w.now.Add(time.Minute)
		w.pass(0)
	}
	runs := w.runs(g.ID)
	if len(runs) != 1 || runs[0].Outcome != store.GuardTold || runs[0].Detail != "TestPlanStillAtItsLimit" || len(w.tasks()) != 0 {
		t.Fatalf("runs = %+v, want one that tells", runs)
	}
	if w.gh.asked != 1 {
		t.Fatalf("read the runs %d times, want once", w.gh.asked)
	}
}

func TestRedMainFixedBeforeItsJobsRanAgainMakesNoTask(t *testing.T) {
	w := newWorld(t)
	g := w.guard(ciGuard())
	w.redMain()
	w.pass(time.Minute)
	// Someone pushes a fix, c4, which passes, while the old run runs again and fails again.
	ci, _, _ := w.store.BranchCIOf("o/r")
	ci.State, ci.Green = "passing", "c4c4c4c4c4"
	w.store.SetBranchCI("o/r", &ci)
	w.gh.after[3] = "failure"
	w.gh.finish(3)
	w.pass(time.Minute)
	w.pass(time.Minute)
	if runs := w.runs(g.ID); len(runs) != 0 || len(w.tasks()) != 0 {
		t.Fatalf("main green again made %+v, %d tasks", runs, len(w.tasks()))
	}
	if inc, _, _ := w.store.Flag(incidentFlag(g.ID, "o/r")); inc != "" {
		t.Fatalf("the incident stayed: %s", inc)
	}
}
