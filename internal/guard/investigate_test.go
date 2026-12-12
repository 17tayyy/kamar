package guard

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/store"
)

// wholeTracker is a tracker that answers in snake_case inside {"data": [...]}, with issue 17 in its list and, whole, with
// its environments and its link to Linear; extra changes what it says of the issue.
func wholeTracker(t *testing.T, seen *string, extra map[string]any) *httptest.Server {
	t.Helper()
	issue := func() map[string]any {
		is := map[string]any{"id": 17, "title": "integrations.upstream_error", "culprit": "POST /api/messaging/profile", "level": "error",
			"status": "open", "count": 9, "user_count": 2, "project": "api", "first_seen": *seen, "last_seen": *seen,
			"first_release": "1.4.0", "last_release": "1.4.1", "last_regression": nil, "fixed_in_release": nil, "resolved_in_release": nil}
		for k, v := range extra {
			is[k] = v
		}
		return is
	}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sekret" {
			rw.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/0/issues/":
			json.NewEncoder(rw).Encode(map[string]any{"data": []map[string]any{issue()}})
		case "/api/0/issues/17/":
			whole := issue()
			whole["top_values"] = map[string]any{"environment": []map[string]any{{"value": "production", "count": 9}}}
			whole["links"] = []map[string]any{{"provider": "linear", "kind": "issue", "identifier": "ENG-12", "url": "https://linear.app/acme/issue/ENG-12"}}
			if env, ok := extra["environment"]; ok {
				whole["top_values"] = map[string]any{"environment": []map[string]any{{"value": env, "count": 9}}}
			}
			json.NewEncoder(rw).Encode(whole)
		default:
			http.NotFound(rw, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// newError is the task an errors guard makes for issue 17 of a tracker as wholeTracker answers it, in language.
func newError(t *testing.T, language string, extra map[string]any) (store.Task, string) {
	t.Helper()
	w := newWorld(t)
	w.cfg.Strange.Language = language
	var seen string
	srv := wholeTracker(t, &seen, extra)
	w.cfg.Errors = []config.ErrorTracker{{Name: "prod", URL: srv.URL, Token: "ERRORS_TOKEN", Kind: config.TrackerOther}}
	w.runner.Secrets = func(string) map[string]string { return map[string]string{"ERRORS_TOKEN": "sekret"} }
	g := store.NewGuard(store.GuardErrors)
	g.Name, g.Source, g.Repos = "New error", "prod", []string{"/src/r"}
	g = w.guard(g)
	seen = g.Created.Add(30 * time.Second).Format(time.RFC3339Nano)
	w.now = g.Created.Add(time.Minute)
	w.pass(time.Minute)
	runs := w.runs(g.ID)
	if len(runs) != 1 || runs[0].Outcome != store.GuardTask {
		t.Fatalf("runs = %+v, want a task for issue 17", runs)
	}
	task, err := w.store.Get(runs[0].Task)
	if err != nil {
		t.Fatal(err)
	}
	return task, srv.URL
}

func TestANewErrorMakesATaskThatInvestigatesItWithTheTrackersDataAndTheMethod(t *testing.T) {
	for _, c := range []struct {
		language string
		want     []string
	}{
		{"", []string{"Investigate the error «integrations.upstream_error» from prod, without fixing it", "- Where: POST /api/messaging/profile",
			"- Level error; 9 events, 2 users", "- First seen: ", "; last seen: ", "- Environment: production",
			"- Releases: first 1.4.0, last 1.4.1", "- In the tracker: open", "- Linked Linear issue: ENG-12 (https://linear.app/acme/issue/ENG-12)",
			"its Linear issue, ENG-12: propose no new issue", "the environment variable ERRORS_TOKEN"}},
		{"es", []string{"Investiga el error «integrations.upstream_error» de prod, sin arreglarlo", "- Dónde: POST /api/messaging/profile",
			"- Nivel error; 9 eventos, 2 usuarios", "- Primera vez: ", "; última vez: ", "- Entorno: production",
			"- Releases: primera 1.4.0, última 1.4.1", "- En el tracker: open", "- Issue de Linear enlazada: ENG-12 (https://linear.app/acme/issue/ENG-12)",
			"ya tiene su issue de Linear, ENG-12: no propongas otra", "la variable de entorno ERRORS_TOKEN"}},
	} {
		task, url := newError(t, c.language, nil)
		if !task.ReportOnly || task.WantsPR || len(task.Gates) != 0 || task.Guard == "" || task.Start != store.Ask {
			t.Errorf("%q: the task is not one that ends with its report and waits for the OK: %+v", c.language, task)
		}
		want := store.TrackedError{Tracker: "prod", Kind: config.TrackerOther, ID: "17", URL: url + "/issues/17", Title: "integrations.upstream_error",
			Linear: "ENG-12", LinearURL: "https://linear.app/acme/issue/ENG-12"}
		if task.Investigates == nil || !reflect.DeepEqual(*task.Investigates, want) {
			t.Errorf("%q: it investigates %+v, want %+v", c.language, task.Investigates, want)
		}
		want2 := append(c.want, url+"/issues/17", url+"/api/0/issues/17/", "<method>\n"+Method()+"\n</method>", "QUESTION FOR THE USER",
			`"do": "fix"`, factory.DoResolveNext, factory.DoSilence)
		for _, w := range want2 {
			if !strings.Contains(task.Text, w) {
				t.Errorf("%q: the task does not say %q:\n%s", c.language, w, task.Text)
			}
		}
		if strings.Contains(task.Text, "sekret") || strings.Contains(task.Text, "write a test that reproduces it") {
			t.Errorf("%q: the task has the token's value or asks for a fix:\n%s", c.language, task.Text)
		}
	}
}

func TestTheMethodIsTheSkillsAndOnlyThere(t *testing.T) {
	m := Method()
	for _, want := range []string{"# Investigate an error", "kamar note search", "## 1. Sift before digging", "## 2. Evidence, never assumptions",
		"git show <release>:<path>", "## 3. Class it", "`mishandled-external`", "`already-fixed`", "`unknown`", "## 4. Impact and urgency",
		"## 5. Proven and not proven", "## Never", "## The report", "The first line is the verdict"} {
		if !strings.Contains(m, want) {
			t.Errorf("the method lacks %q", want)
		}
	}
	if strings.HasPrefix(m, "---") || strings.Contains(m, "name: investigate-error") {
		t.Errorf("the method keeps the skill's frontmatter:\n%s", m[:200])
	}
}

// An error from a test, and one the tracker says is fixed, reach their task classed as such from the data alone.
func TestATestErrorAndAFixedOneComeClassedFromTheirData(t *testing.T) {
	test, _ := newError(t, "", map[string]any{"title": "RuntimeError: test error from the smoke test", "environment": "staging-e2e",
		"first_release": "test-build-1"})
	for _, want := range []string{"What its data already point to", "- `test`: its title, \"RuntimeError: test error from the smoke test\", reads as a test",
		"- `test`: its first release, \"test-build-1\", reads as a test"} {
		if !strings.Contains(test.Text, want) {
			t.Errorf("the test error's task does not say %q:\n%s", want, test.Text)
		}
	}
	if strings.Contains(test.Text, "- `already-fixed`:") {
		t.Errorf("the test error reads as fixed:\n%s", test.Text)
	}
	staging, _ := newError(t, "", map[string]any{"environment": "staging"})
	if !strings.Contains(staging.Text, "- `test`: it happened in the environment \"staging\", which is not production") {
		t.Errorf("the error from staging:\n%s", staging.Text)
	}
	envTest, _ := newError(t, "es", map[string]any{"environment": "test"})
	if !strings.Contains(envTest.Text, "- `test`: pasó en el entorno \"test\", que no es producción") {
		t.Errorf("the error from the environment test:\n%s", envTest.Text)
	}

	fixed, _ := newError(t, "", map[string]any{"status": "resolved_next", "fixed_in_release": "1.4.2",
		"last_regression": time.Date(2030, 5, 6, 8, 0, 0, 0, time.UTC)})
	for _, want := range []string{"- In the tracker: resolved_next; a regression, last on 2030-05-06T08:00:00Z; fixed in release 1.4.2",
		"- `already-fixed`: the tracker says release 1.4.2 fixes it", "- `regression`: it came back after it was resolved 2030-05-06T08:00:00Z"} {
		if !strings.Contains(fixed.Text, want) {
			t.Errorf("the fixed error's task does not say %q:\n%s", want, fixed.Text)
		}
	}
	if strings.Contains(fixed.Text, "- `test`") {
		t.Errorf("the fixed error reads as a test:\n%s", fixed.Text)
	}
	// A state of resolved alone, as most past issues have, is no class: it only says to check it.
	resolved, _ := newError(t, "", map[string]any{"status": "resolved"})
	if strings.Contains(resolved.Text, "- `already-fixed`") || !strings.Contains(resolved.Text, "- `resolved`: the tracker has it as resolved, which does not make it already fixed") {
		t.Errorf("the resolved error's task:\n%s", resolved.Text)
	}
	plain, _ := newError(t, "", nil)
	if strings.Contains(plain.Text, "- `test`") || strings.Contains(plain.Text, "- `already-fixed`") {
		t.Errorf("an error with nothing particular reads as a test or fixed:\n%s", plain.Text)
	}
}

// Only a title with clear marks of a test reads as one: a word test inside a name or a path of a real error does not.
func TestOnlyATitleThatClearlySaysTestReadsAsOne(t *testing.T) {
	for _, title := range []string{"AssertionError in test_renew_plan", "HTTP 500 on POST /v1/ab-tests/42", "TestCase timed out",
		"ValueError: tests_dir is not a folder", "Contest closed before its deadline"} {
		if hints := hintsOf(Issue{Title: title}, false); len(hints) > 0 {
			t.Errorf("%q reads as %+v", title, hints)
		}
	}
	for _, title := range []string{"RuntimeError: test error from the smoke test", "[test] the tracker works", "This is a test",
		"Sentry: testing the tracker", "Smoke test failed", "Exception: dummy error"} {
		if hints := hintsOf(Issue{Title: title}, false); len(hints) != 1 || hints[0].Class != "test" {
			t.Errorf("%q reads as %+v", title, hints)
		}
	}
	// The release and the environment keep reading as they did.
	if hints := hintsOf(Issue{Title: "KeyError", FirstRelease: "test-build-7", Environments: []string{"ci"}}, false); len(hints) != 2 {
		t.Errorf("a test release in ci reads as %+v", hints)
	}
}

// A new error kamar cannot read whole still makes its task, with what the list says.
func TestANewErrorTheTrackerDoesNotGiveWholeStillMakesItsTask(t *testing.T) {
	w := newWorld(t)
	tr := &fakeTracker{}
	srv := httptest.NewServer(tr)
	t.Cleanup(srv.Close)
	w.cfg.Errors = []config.ErrorTracker{{Name: "prod", URL: srv.URL, Token: "ERRORS_TOKEN", Environment: "production"}}
	w.runner.Secrets = func(string) map[string]string { return map[string]string{"ERRORS_TOKEN": "sekret"} }
	g := store.NewGuard(store.GuardErrors)
	g.Name, g.Source, g.Repos = "New error", "prod", []string{"/src/r"}
	g = w.guard(g)
	tr.add("e1", g.Created.Add(time.Second))
	w.now = g.Created.Add(time.Minute)
	w.pass(time.Minute)
	tasks := w.tasks()
	if len(tasks) != 1 || !tasks[0].ReportOnly || tasks[0].Investigates == nil || tasks[0].Investigates.Kind != config.TrackerSentry ||
		!strings.Contains(tasks[0].Text, "TypeError: e1") {
		t.Fatalf("tasks = %+v", tasks)
	}
	if len(tr.whole) != 1 || tr.whole[0] != "/api/0/issues/e1/" {
		t.Errorf("read whole %v", tr.whole)
	}
}

func TestReadAnIssueWholeInBothForms(t *testing.T) {
	sentry := `{"id": "42", "title": "T", "count": "7", "userCount": 3, "permalink": "https://s.example/i/42", "status": "unresolved",
		"substatus": "regressed", "firstSeen": "2030-05-06T08:00:00Z", "lastSeen": "2030-05-06T09:00:00Z", "project": {"slug": "api"},
		"firstRelease": {"version": "api@1.0.0"}, "lastRelease": {"version": "api@1.0.3"}, "statusDetails": {"inRelease": "api@1.0.4"},
		"tags": [{"key": "environment", "topValues": [{"value": "production"}, {"value": "staging"}]}],
		"annotations": [{"displayName": "GH-1", "url": "https://github.com/o/r/issues/1"}, {"displayName": "ENG-9", "url": "https://linear.app/o/issue/ENG-9/x"}]}`
	got, err := readIssue([]byte(sentry), "https://s.example")
	if err != nil || got.Kind != config.TrackerSentry || got.Users != 3 || got.Status != "unresolved" || !got.Regressed ||
		got.FirstRelease != "api@1.0.0" || got.LastRelease != "api@1.0.3" || got.FixedIn != "api@1.0.4" ||
		strings.Join(got.Environments, ",") != "production,staging" || got.Linear != "ENG-9" || got.LinearURL != "https://linear.app/o/issue/ENG-9/x" {
		t.Fatalf("Sentry's issue = %+v, %v", got, err)
	}
	other := `{"id": 13, "title": "T", "count": 1, "user_count": 4, "project": "backend", "status": "resolved", "first_seen": "2026-11-30T12:56:23Z",
		"last_seen": "2026-11-30T13:00:00Z", "first_release": "1.4.0", "last_release": null, "resolved_in_release": "1.4.1",
		"last_regression": "2026-11-30T12:59:00Z", "top_values": {"environment": [{"value": "production", "count": 1}]},
		"links": [{"provider": "github", "identifier": "o/r#3", "url": "https://github.com/o/r/issues/3"}, {"provider": "linear", "identifier": "ENG-5", "url": "https://linear.app/x/issue/ENG-5"}]}`
	got, err = readIssue([]byte(other), "https://errors.example")
	if err != nil || got.Kind != config.TrackerOther || got.Users != 4 || got.Status != "resolved" || !got.Regressed || got.RegressedAt.Minute() != 59 ||
		got.FirstRelease != "1.4.0" || got.LastRelease != "" || got.FixedIn != "1.4.1" || got.URL != "https://errors.example/issues/13" ||
		strings.Join(got.Environments, ",") != "production" || got.Linear != "ENG-5" {
		t.Fatalf("the other tracker's issue = %+v, %v", got, err)
	}
	list := `{"data": [{"id": 13, "title": "T", "count": 1, "user_count": 2, "status": "open", "first_seen": "2026-11-30T12:56:23Z",
		"first_release": "1.4.0", "last_release": "1.4.1", "fixed_in_release": "1.4.2", "last_regression": null}]}`
	issues, err := readIssues([]byte(list), "https://errors.example")
	if err != nil || len(issues) != 1 || issues[0].Users != 2 || issues[0].FirstRelease != "1.4.0" || issues[0].LastRelease != "1.4.1" ||
		issues[0].FixedIn != "1.4.2" || issues[0].Regressed || issues[0].Kind != config.TrackerOther {
		t.Fatalf("the list = %+v, %v", issues, err)
	}
}
