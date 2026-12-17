package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/guard"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// errorTracker is an error tracker that keeps what kamar asks it, and answers issue 17 whole in the form of a tracker
// that is not Sentry.
type errorTracker struct {
	mu    sync.Mutex
	asked []string
}

func (e *errorTracker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	e.mu.Lock()
	e.asked = append(e.asked, r.Method+" "+r.URL.Path+" "+strings.TrimSpace(string(body)))
	e.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer sekret" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/api/0/issues/17/" {
		w.Write([]byte(`{"id": 17, "title": "integrations.upstream_error", "culprit": "POST /api/messaging/profile", "level": "error",
			"status": "open", "count": 9, "user_count": 2, "project": "api", "first_seen": "2026-12-10T09:00:00Z",
			"last_seen": "2026-12-11T08:00:00Z", "first_release": "1.4.0", "last_release": "1.4.1",
			"top_values": {"environment": [{"value": "production", "count": 9}]},
			"links": [{"provider": "linear", "kind": "issue", "identifier": "ENG-12", "url": "https://linear.app/acme/issue/ENG-12"}]}`))
		return
	}
	w.WriteHeader(http.StatusCreated)
	w.Write([]byte(`{}`))
}

func (e *errorTracker) requests() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.asked...)
}

// investigating is a kamar whose repository has an error tracker, prod, with its token in the repository's secrets,
// and a Linear that keeps the comments kamar leaves.
func investigating(t *testing.T, kind string) (*Server, *errorTracker, *[]string) {
	t.Helper()
	s, _ := world(t)
	tr := &errorTracker{}
	srv := httptest.NewServer(tr)
	t.Cleanup(srv.Close)
	cfg := s.Config.Get()
	cfg.Errors = []config.ErrorTracker{{Name: "prod", Kind: kind, URL: srv.URL, Token: "ERRORS_TOKEN"}}
	s.Config = config.Fixed(cfg)
	var linear []string
	s.Errors = &guard.Runner{Store: s.Store, Config: config.Fixed(cfg).Get,
		Secrets: func(source string) map[string]string {
			if source != src {
				return nil
			}
			return map[string]string{"ERRORS_TOKEN": "sekret"}
		},
		Linear: func(_ context.Context, issue, body string) error {
			linear = append(linear, issue+": "+body)
			return nil
		}}
	return s, tr, &linear
}

const investigated = "Verdict: mishandled-external, high confidence, still happening\n\nThe service outside refused the profile edit."

// closing is the decision the report of an error's investigation ends with, as the factory gives it.
var closing = factory.Decision{Question: "What does kamar do with this error?", Recommended: 2,
	Options: []factory.Option{
		{Label: "Make the task that fixes the message", Do: factory.DoFix},
		{Label: "Comment the report", Do: factory.DoComment},
		{Label: "Silence it", Do: factory.DoSilence},
		{Label: "Nothing more", Do: factory.DoNothing},
	}}

// investigated adds a task that investigated issue 17 of prod and waits on d, its report approved.
func investigation(t *testing.T, s *Server, d factory.Decision, kind string) string {
	t.Helper()
	task, err := s.Store.Add(store.Task{Source: src, Text: "Investigate the error", ReportOnly: true, Machine: "laptop",
		Investigates: &store.TrackedError{Tracker: "prod", Kind: kind, ID: "17", URL: "https://errors.example/issues/17",
			Title: "integrations.upstream_error", Linear: "ENG-12"}})
	if err != nil {
		t.Fatal(err)
	}
	s.Store.Start(task.ID)
	r := factory.Report{ReportOnly: true, Written: investigated, Decision: &d, Question: d.Text(),
		Worktree: repo.Worktree{Dir: "/w/" + task.ID, Branch: "kamar/" + task.ID},
		Rounds:   []factory.Round{{Number: 1, Agent: agent.Result{Text: investigated, SessionID: "s-" + task.ID}}}}
	data, _ := json.Marshal(r)
	if err := s.Store.Finish(task.ID, store.Waiting, data, ""); err != nil {
		t.Fatal(err)
	}
	return task.ID
}

// closed is the task once kamar did what the user picked: done, with what kamar did and no decision left.
func closed(t *testing.T, s *Server, id string) (store.Task, factory.Report) {
	t.Helper()
	got, _ := s.Store.Get(id)
	var r factory.Report
	json.Unmarshal(got.Report, &r)
	if got.State != store.Done || r.Decision != nil || r.Question != "" || r.Closed == "" || r.Written != investigated {
		t.Fatalf("the task is %s with %+v", got.State, r)
	}
	return got, r
}

func TestFixingAnInvestigatedErrorMakesItsTaskInTheBacklog(t *testing.T) {
	s, tr, linear := investigating(t, config.TrackerOther)
	id := investigation(t, s, closing, config.TrackerOther)
	var out map[string]any
	callOK(t, s, "answer_task", `{"id":"`+id+`","option":1,"note":"Keep the old message for other codes."}`, &out)
	fixID, _ := out["task"].(string)
	fix, err := s.Store.Get(fixID)
	if err != nil {
		t.Fatalf("answer_task = %+v: %v", out, err)
	}
	if fix.State != store.Backlog || fix.ReportOnly || fix.Investigates != nil || !fix.WantsPR || fix.Issue != "ENG-12" ||
		len(fix.Gates) != 1 || fix.Machine != "laptop" {
		t.Errorf("the task that fixes it = %+v", fix)
	}
	for _, want := range []string{"Fix the error «integrations.upstream_error»", "https://errors.example/issues/17", investigated,
		"The user adds: Keep the old message for other codes."} {
		if !strings.Contains(fix.Text, want) {
			t.Errorf("its text lacks %q:\n%s", want, fix.Text)
		}
	}
	if _, r := closed(t, s, id); !strings.Contains(r.Closed, fixID) {
		t.Errorf("closed = %q", r.Closed)
	}
	if len(tr.requests()) != 0 || len(*linear) != 0 {
		t.Errorf("making the task wrote to the tracker %v or Linear %v", tr.requests(), *linear)
	}
}

func TestTheTaskThatFixesAnErrorGoesWhereItsRepositoryIsTaken(t *testing.T) {
	s, _, _ := investigating(t, config.TrackerOther)
	id := investigation(t, s, closing, config.TrackerOther)
	d, _, _ := s.Store.AddDevice("laptop")
	s.Store.SetMachine(d.ID, "laptop", 1)
	if err := s.Store.SetMachineRepos("laptop", []string{"/elsewhere"}); err != nil {
		t.Fatal(err)
	}
	var out struct{ Task string }
	callOK(t, s, "answer_task", `{"id":"`+id+`","option":1}`, &out)
	if fix, err := s.Store.Get(out.Task); err != nil || fix.Machine != store.AnyMachine {
		t.Errorf("the task that fixes it is on %q, %v", fix.Machine, err)
	}
}

func TestCommentingAnInvestigatedErrorLeavesTheReportOnItAndOnItsLinearIssue(t *testing.T) {
	for _, kind := range []string{config.TrackerOther, config.TrackerSentry} {
		s, tr, linear := investigating(t, kind)
		id := investigation(t, s, closing, kind)
		var out map[string]any
		callOK(t, s, "answer_task", `{"id":"`+id+`","option":2}`, &out)
		field := map[string]string{config.TrackerOther: `"body"`, config.TrackerSentry: `"text"`}[kind]
		got := tr.requests()
		if len(got) != 1 || !strings.HasPrefix(got[0], "POST /api/0/issues/17/comments/ {"+field) || !strings.Contains(got[0], "refused the profile edit") {
			t.Errorf("%s: the tracker was asked %v", kind, got)
		}
		if len(*linear) != 1 || !strings.HasPrefix((*linear)[0], "ENG-12: Verdict: mishandled-external") {
			t.Errorf("%s: Linear got %v", kind, *linear)
		}
		if _, r := closed(t, s, id); !strings.Contains(r.Closed, "ENG-12") {
			t.Errorf("%s: closed = %q", kind, r.Closed)
		}
	}
}

func TestResolvingOrSilencingAnInvestigatedErrorSetsItsStateInTheTracker(t *testing.T) {
	for _, c := range []struct {
		kind, do, want string
	}{
		{config.TrackerOther, factory.DoResolve, `POST /api/0/issues/17/status {"status":"resolved"}`},
		{config.TrackerOther, factory.DoResolveNext, `POST /api/0/issues/17/status {"status":"resolved_next"}`},
		{config.TrackerOther, factory.DoSilence, `POST /api/0/issues/17/status {"status":"silenced"}`},
		{config.TrackerSentry, factory.DoResolve, `PUT /api/0/issues/17/ {"status":"resolved"}`},
		{config.TrackerSentry, factory.DoResolveNext, `PUT /api/0/issues/17/ {"status":"resolved","statusDetails":{"inNextRelease":true}}`},
		{config.TrackerSentry, factory.DoSilence, `PUT /api/0/issues/17/ {"status":"ignored"}`},
	} {
		s, tr, linear := investigating(t, c.kind)
		d := closing
		d.Options = []factory.Option{{Label: "Set it", Do: c.do}, {Label: "Nothing more", Do: factory.DoNothing}}
		d.Recommended = 1
		id := investigation(t, s, d, c.kind)
		var out map[string]any
		callOK(t, s, "answer_task", `{"id":"`+id+`","option":1}`, &out)
		if got := tr.requests(); len(got) != 1 || got[0] != c.want {
			t.Errorf("%s %s: the tracker was asked %v, want %s", c.kind, c.do, got, c.want)
		}
		if len(*linear) != 0 {
			t.Errorf("%s %s: Linear got %v", c.kind, c.do, *linear)
		}
		closed(t, s, id)
	}
}

func TestDoingNothingWithAnInvestigatedErrorOnlyEndsItsTask(t *testing.T) {
	s, tr, linear := investigating(t, config.TrackerOther)
	id := investigation(t, s, closing, config.TrackerOther)
	before, _ := s.Store.List(100)
	var out map[string]any
	callOK(t, s, "answer_task", `{"id":"`+id+`","option":4}`, &out)
	after, _ := s.Store.List(100)
	if len(after) != len(before) || len(tr.requests()) != 0 || len(*linear) != 0 {
		t.Errorf("nothing did something: %d tasks, tracker %v, Linear %v", len(after)-len(before), tr.requests(), *linear)
	}
	closed(t, s, id)
	if text, failed := call(t, s, "answer_task", `{"id":"`+id+`","option":1}`); !failed || !strings.Contains(text, "waits on no decision") {
		t.Errorf("a second pick: %s", text)
	}
}

func TestAnErrorKamarCannotReachKeepsItsDecision(t *testing.T) {
	s, _, _ := investigating(t, config.TrackerOther)
	s.Errors.Secrets = func(string) map[string]string { return nil }
	id := investigation(t, s, closing, config.TrackerOther)
	if text, failed := call(t, s, "answer_task", `{"id":"`+id+`","option":3}`); !failed || !strings.Contains(text, "ERRORS_TOKEN") {
		t.Errorf("silencing without the token: %s", text)
	}
	if got, _ := s.Store.Get(id); got.State != store.Waiting {
		t.Errorf("the task is %s, not waiting on its decision still", got.State)
	}
}

func TestInvestigatingAnIssueByHandMakesTheTaskAGuardWould(t *testing.T) {
	s, tr, _ := investigating(t, config.TrackerOther)
	var out map[string]any
	callOK(t, s, "investigate_error", `{"tracker":"prod","issue":"17","repo":"acme/api","start":false}`, &out)
	id, _ := out["id"].(string)
	task, err := s.Store.Get(id)
	if err != nil {
		t.Fatalf("investigate_error = %+v", out)
	}
	if task.State != store.Backlog || !task.ReportOnly || task.WantsPR || len(task.Gates) != 0 || task.Investigates == nil ||
		task.Investigates.ID != "17" || task.Investigates.Linear != "ENG-12" || task.Investigates.Kind != config.TrackerOther {
		t.Errorf("the task = %+v %+v", task, task.Investigates)
	}
	for _, want := range []string{"integrations.upstream_error", "9 events, 2 users", "Environment: production", "first 1.4.0, last 1.4.1",
		"Linked Linear issue: ENG-12", "ERRORS_TOKEN", "<method>", "QUESTION FOR THE USER"} {
		if !strings.Contains(task.Text, want) {
			t.Errorf("its text lacks %q", want)
		}
	}
	if strings.Contains(task.Text, "sekret") {
		t.Error("its text has the token's value")
	}
	if got := tr.requests(); len(got) != 1 || !strings.HasPrefix(got[0], "GET /api/0/issues/17/") {
		t.Errorf("the tracker was asked %v", got)
	}
	if text, failed := call(t, s, "investigate_error", `{"tracker":"nope","issue":"17"}`); !failed || !strings.Contains(text, "prod") {
		t.Errorf("an unknown tracker: %s", text)
	}
	if text, failed := call(t, s, "investigate_error", `{"tracker":"prod","issue":"17"}`); !failed || !strings.Contains(text, "say in which repository") {
		t.Errorf("no repository and no guard to say it: %s", text)
	}
	s.Errors = nil
	if text, failed := call(t, s, "investigate_error", `{"tracker":"prod","issue":"17","repo":"acme/api"}`); !failed || !strings.Contains(text, "kamar's server") {
		t.Errorf("without the trackers: %s", text)
	}
}

// A comment that reaches the tracker but not Linear leaves the task done, with what went and, apart, what failed, both
// on the task as its page reads it.
func TestACommentThatFailsOnLinearSaysWhatWentAndWhatFailed(t *testing.T) {
	s, tr, _ := investigating(t, config.TrackerOther)
	s.Errors.Linear = func(context.Context, string, string) error { return errors.New("linear: 500") }
	id := investigation(t, s, closing, config.TrackerOther)
	var out map[string]any
	callOK(t, s, "answer_task", `{"id":"`+id+`","option":2}`, &out)
	if len(tr.requests()) != 1 || out["problem"] == nil {
		t.Fatalf("answer_task = %+v, tracker %v", out, tr.requests())
	}
	_, r := closed(t, s, id)
	if r.Closed != "commented the report on issue 17 of prod" || !strings.Contains(r.ClosedFailed, "not on ENG-12") || !strings.Contains(r.ClosedFailed, "linear: 500") {
		t.Errorf("closed %q, failed %q", r.Closed, r.ClosedFailed)
	}
	var v taskView
	callOK(t, s, "get_task", `{"id":"`+id+`"}`, &v)
	if v.Closed != r.Closed || v.ClosedFailed != r.ClosedFailed {
		t.Errorf("get_task says closed %q, failed %q", v.Closed, v.ClosedFailed)
	}
}

// investigate_error hands a task over to the session, as add_task does: without kamar watch, it reminds to start it.
func TestInvestigatingAnIssueRemindsToStartAWatch(t *testing.T) {
	for _, running := range []bool{false, true} {
		s, _, _ := investigating(t, config.TrackerOther)
		s.Session = "session-a"
		s.Watching = func(string) bool { return running }
		got := texts(t, s, "investigate_error", `{"tracker":"prod","issue":"17","repo":"acme/api"}`)
		if reminded := len(got) == 2 && got[1] == WatchReminder; reminded == running || (running && len(got) != 1) {
			t.Errorf("investigate_error with a watch running %v: %q", running, got)
		}
	}
}

// For a user who reads Spanish, the task that fixes an error and what kamar says it did with it are in Spanish.
func TestWhatKamarDoesWithAnErrorIsInTheUsersLanguage(t *testing.T) {
	s, _, _ := investigating(t, config.TrackerOther)
	cfg := s.Config.Get()
	cfg.Strange.Language = "es"
	s.Config = config.Fixed(cfg)
	s.Errors.Config = config.Fixed(cfg).Get
	id := investigation(t, s, closing, config.TrackerOther)
	var out map[string]any
	callOK(t, s, "answer_task", `{"id":"`+id+`","option":1,"note":"Deja el mensaje antiguo."}`, &out)
	fix, _ := s.Store.Get(out["task"].(string))
	for _, want := range []string{"Arregla el error «integrations.upstream_error»", "Si la causa quedó desconocida", "El usuario añade: Deja el mensaje antiguo."} {
		if !strings.Contains(fix.Text, want) {
			t.Errorf("its text lacks %q:\n%s", want, fix.Text)
		}
	}
	if _, r := closed(t, s, id); !strings.HasPrefix(r.Closed, "creó la tarea ") || !strings.HasSuffix(r.Closed, ", ligada a ENG-12") {
		t.Errorf("closed = %q", r.Closed)
	}
	id = investigation(t, s, closing, config.TrackerOther)
	callOK(t, s, "answer_task", `{"id":"`+id+`","option":2}`, &out)
	if _, r := closed(t, s, id); r.Closed != "comentó el informe en el issue 17 de prod y en ENG-12" {
		t.Errorf("closed = %q", r.Closed)
	}
}

// What the user picks of the report of an incident of several errors, kamar does on each: it resolves them all, or
// comments the report on each and once on each issue of Linear linked to them.
func TestClosingAnIncidentOfSeveralErrorsDoesItOnEach(t *testing.T) {
	for _, c := range []struct {
		option string
		want   []string
		linear []string
	}{
		{"1", []string{`POST /api/0/issues/17/status {"status":"resolved"}`, `POST /api/0/issues/18/status {"status":"resolved"}`,
			`POST /api/0/issues/19/status {"status":"resolved"}`}, nil},
		{"2", []string{"POST /api/0/issues/17/comments/", "POST /api/0/issues/18/comments/", "POST /api/0/issues/19/comments/"},
			[]string{"ENG-12", "ENG-13"}},
	} {
		s, tr, linear := investigating(t, config.TrackerOther)
		d := closing
		d.Options = []factory.Option{{Label: "Resolve them", Do: factory.DoResolve}, {Label: "Comment the report", Do: factory.DoComment},
			{Label: "Nothing more", Do: factory.DoNothing}}
		id := investigation(t, s, d, config.TrackerOther)
		for _, e := range []store.TrackedError{{Tracker: "prod", Kind: config.TrackerOther, ID: "18", Linear: "ENG-12"},
			{Tracker: "prod", Kind: config.TrackerOther, ID: "19", Linear: "ENG-13"}} {
			if err := s.Store.AlsoInvestigates(id, e, true); err != nil {
				t.Fatal(err)
			}
		}
		var out map[string]any
		callOK(t, s, "answer_task", `{"id":"`+id+`","option":`+c.option+`}`, &out)
		got := tr.requests()
		if len(got) != len(c.want) {
			t.Fatalf("option %s: the tracker was asked %v", c.option, got)
		}
		for i, want := range c.want {
			if !strings.HasPrefix(got[i], want) {
				t.Errorf("option %s: request %d is %q, want %q", c.option, i, got[i], want)
			}
		}
		var issues []string
		for _, l := range *linear {
			issues = append(issues, strings.SplitN(l, ":", 2)[0])
		}
		if strings.Join(issues, " ") != strings.Join(c.linear, " ") {
			t.Errorf("option %s: Linear got %v", c.option, issues)
		}
		if _, r := closed(t, s, id); !strings.Contains(r.Closed, "issue 19") {
			t.Errorf("option %s: closed = %q", c.option, r.Closed)
		}
	}
}
