package intake

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/linear"
	"github.com/17tayyy/kamar/internal/store"
)

type call struct {
	Query     string
	Variables map[string]any
}

type fakeLinear struct {
	mu     sync.Mutex
	calls  []call
	issues string
	// comments are the comment nodes of each issue, as JSON, by its identifier.
	comments map[string]string
	// down has every read of an issue fail, as when Linear cannot be reached.
	down bool
}

func (f *fakeLinear) client(t *testing.T) linear.Client {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var c call
		json.NewDecoder(r.Body).Decode(&c)
		f.mu.Lock()
		f.calls = append(f.calls, c)
		down := f.down
		f.mu.Unlock()
		switch {
		case down && strings.Contains(c.Query, "issue("):
			w.WriteHeader(http.StatusBadGateway)
			w.Write([]byte(`{"errors":[{"message":"Linear is down"}]}`))
		case strings.Contains(c.Query, "comments("):
			w.Write([]byte(`{"data":{"issue":{"comments":{"nodes":[` + f.comments[c.Variables["id"].(string)] + `]}}}}`))
		case strings.Contains(c.Query, "issues("):
			w.Write([]byte(`{"data":{"issues":{"nodes":[` + f.issues + `]}}}`))
		case strings.Contains(c.Query, "issue("):
			var all []map[string]any
			json.Unmarshal([]byte("["+f.issues+"]"), &all)
			for _, i := range all {
				if i["identifier"] == c.Variables["id"] {
					one, _ := json.Marshal(map[string]any{"data": map[string]any{"issue": i}})
					w.Write(one)
					return
				}
			}
			w.Write([]byte(`{"errors":[{"message":"Entity not found"}]}`))
		case strings.Contains(c.Query, "commentCreate"):
			w.Write([]byte(`{"data":{"commentCreate":{"success":true}}}`))
		case strings.Contains(c.Query, "workflowStates"):
			w.Write([]byte(`{"data":{"workflowStates":{"nodes":[{"id":"state-Done","name":"Done","type":"completed","position":5},
				{"id":"state-Backlog","name":"Backlog","type":"backlog","position":0},{"id":"state-Todo","name":"Todo","type":"unstarted","position":1},
				{"id":"state-In Progress","name":"In Progress","type":"started","position":2},{"id":"state-In Review","name":"In Review","type":"started","position":3}]}}}`))
		case strings.Contains(c.Query, "issueUpdate"):
			w.Write([]byte(`{"data":{"issueUpdate":{"success":true}}}`))
		}
	}))
	t.Cleanup(srv.Close)
	return linear.Client{Key: "k", URL: srv.URL}
}

// of returns the calls whose query has key, in order.
func (f *fakeLinear) of(key string) []call {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []call
	for _, c := range f.calls {
		if strings.Contains(c.Query, key) {
			out = append(out, c)
		}
	}
	return out
}

func issue(id, team, project, title string, labels ...string) string {
	if labels == nil {
		labels = []string{"Agent"}
	}
	nodes, _ := json.Marshal(func() []map[string]string {
		out := []map[string]string{}
		for _, l := range labels {
			out = append(out, map[string]string{"name": l})
		}
		return out
	}())
	return `{"id":"u-` + id + `","identifier":"` + id + `","title":"` + title + `","description":"It is broken.","url":"https://linear.app/x/` + id +
		`","team":{"key":"` + team + `"},"project":{"name":"` + project + `"},"state":{"name":"Todo","type":"unstarted"},"labels":{"nodes":` + string(nodes) + `}}`
}

func setup(t *testing.T, issues ...string) (*Linear, *fakeLinear) {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f := &fakeLinear{issues: strings.Join(issues, ",")}
	l := &Linear{Client: f.client(t), Store: s, Config: config.Fixed(config.Config{
		Linear: config.Linear{Label: "Agent"},
		Repos: []config.Repo{
			{Source: "/code/api", Gates: []string{"test=go test ./..."}, Linear: config.LinearRepo{Team: "ENG", Project: "API", Started: "In Progress", Review: "In Review"}},
			{Source: "/code/web", Linear: config.LinearRepo{Team: "WEB"}},
		}})}
	return l, f
}

func TestPollTakesEachIssueOnce(t *testing.T) {
	l, f := setup(t, issue("ENG-1", "ENG", "API", "Fix the pager"), issue("ENG-2", "ENG", "Billing", "Not for kamar's repos"),
		issue("WEB-3", "WEB", "", "Fix the header"))
	n, err := l.Poll(context.Background())
	if err != nil || n != 2 {
		t.Fatalf("Poll = %d, %v", n, err)
	}
	q := f.of("issues(")[0]
	if q.Variables["label"] != "Agent" || len(q.Variables["teams"].([]any)) != 2 {
		t.Errorf("the issues were asked as %+v", q.Variables)
	}
	task, ok, _ := l.Store.ForIssue("ENG-1")
	if !ok || task.Source != "/code/api" || !task.WantsPR || task.State != store.Backlog || len(task.Gates) != 1 || task.Gates[0].Name != "test" {
		t.Fatalf("the task of ENG-1: %+v", task)
	}
	if task.Text != "Fix the pager\n\nIt is broken." {
		t.Errorf("the task says %q", task.Text)
	}
	if _, ok, _ := l.Store.ForIssue("ENG-2"); ok {
		t.Error("an issue of a project no repository has was taken")
	}
	comments := f.of("commentCreate")
	if len(comments) != 2 || comments[0].Variables["issue"] != "ENG-1" || !strings.Contains(comments[0].Variables["body"].(string), "in its backlog as task `"+task.ID+"`") {
		t.Errorf("comments = %+v", comments)
	}
	if moves := f.of("issueUpdate"); len(moves) != 0 {
		t.Errorf("an issue in kamar's backlog was moved to started: %+v", moves)
	}
	if n, err := l.Poll(context.Background()); err != nil || n != 0 {
		t.Errorf("a second poll took %d, %v", n, err)
	}
}

func TestFinishedTellsTheIssue(t *testing.T) {
	l, f := setup(t, issue("ENG-1", "ENG", "API", "Fix the pager"))
	l.Poll(context.Background())
	task, _, _ := l.Store.ForIssue("ENG-1")
	l.Store.Start(task.ID)
	report, _ := json.Marshal(factory.Report{Rounds: []factory.Round{{Number: 1, Agent: agent.Result{Text: "Fixed the off-by-one."}}}})
	l.Store.Finish(task.ID, store.Done, report, "")
	l.Store.SetPR(task.ID, 4, "https://github.com/acme/api/pull/4")
	l.Finished(context.Background(), task.ID)
	comments := f.of("commentCreate")
	last := comments[len(comments)-1].Variables["body"].(string)
	for _, want := range []string{"Done. Draft pull request: https://github.com/acme/api/pull/4", "Fixed the off-by-one.", "`kamar task " + task.ID + "`"} {
		if !strings.Contains(last, want) {
			t.Errorf("the comment lacks %q:\n%s", want, last)
		}
	}
	moves := f.of("issueUpdate")
	if len(moves) != 1 || moves[0].Variables["state"] != "state-In Review" {
		t.Errorf("moves = %+v", moves)
	}
}

func TestOutcome(t *testing.T) {
	needs := Outcome(store.Task{ID: "t1", State: store.NeedsHuman, PRURL: "https://x/pull/1"},
		factory.Report{Why: "the reviewer still finds problems after 2 rounds"})
	if !strings.Contains(needs, "This needs a human: the reviewer still finds problems after 2 rounds.") || !strings.Contains(needs, "https://x/pull/1") {
		t.Errorf("needs a human:\n%s", needs)
	}
	failed := Outcome(store.Task{ID: "t2", State: store.Failed, Error: "the agent did not finish: context canceled"}, factory.Report{})
	if !strings.Contains(failed, "kamar could not finish this: the agent did not finish: context canceled.") {
		t.Errorf("failed:\n%s", failed)
	}
	unpublished := Outcome(store.Task{ID: "t3", State: store.Done, Error: "publishing: github is down"}, factory.Report{})
	if !strings.Contains(unpublished, "could not be opened: publishing: github is down") {
		t.Errorf("done without a pull request:\n%s", unpublished)
	}
}

func TestATaskWithoutAnIssueIsLeftAlone(t *testing.T) {
	l, f := setup(t)
	task, _ := l.Store.Add(store.Task{Source: "/code/api", Text: "x"})
	l.Finished(context.Background(), task.ID)
	if len(f.of("commentCreate")) != 0 {
		t.Error("a task without an issue commented on one")
	}
}

func TestKamarLeavesTheIssueToLinearUnlessTold(t *testing.T) {
	l, f := setup(t, issue("ENG-7", "ENG", "Billing", "Picked in the app", "Bug"))
	plain := config.Repo{Source: "/code/api", Linear: config.LinearRepo{Team: "ENG"}}
	l.Config = config.Fixed(config.Config{Linear: config.Linear{Label: "Agent"}, Repos: []config.Repo{plain}})
	run := func() store.Task {
		t.Helper()
		i, err := l.Client.Issue(context.Background(), "ENG-7")
		if err != nil {
			t.Fatal(err)
		}
		task, err := l.Take(context.Background(), i, l.Config.Get().Repos[0], true)
		if err != nil || task.Issue != "ENG-7" || task.State != store.Queued {
			t.Fatalf("Take = %+v, %v", task, err)
		}
		l.Store.Start(task.ID)
		l.Started(context.Background(), task.ID)
		l.Store.Finish(task.ID, store.Done, nil, "")
		l.Store.SetPR(task.ID, 5, "https://github.com/acme/api/pull/5")
		l.Finished(context.Background(), task.ID)
		return task
	}
	run()
	if m, c := f.of("issueUpdate"), f.of("commentCreate"); len(m) != 0 || len(c) != 0 {
		t.Errorf("kamar moved or wrote on an issue its pull request already names: %+v %+v", m, c)
	}
	told := plain
	told.Linear.Started, told.Linear.Review = "In Progress", "In Review"
	l.Config = config.Fixed(config.Config{Linear: config.Linear{Label: "Agent"}, Repos: []config.Repo{told}})
	run()
	moves := f.of("issueUpdate")
	if len(moves) != 2 || moves[0].Variables["state"] != "state-In Progress" || moves[1].Variables["state"] != "state-In Review" {
		t.Errorf("with the states kamar.yaml names: %+v", moves)
	}
	gh, _ := l.Store.Add(store.Task{Source: "/code/api", Text: "x", Issue: "acme/api#12"})
	before := len(f.of("issue("))
	l.Started(context.Background(), gh.ID)
	l.Finished(context.Background(), gh.ID)
	if len(f.of("issue(")) != before {
		t.Error("a GitHub issue was looked for in Linear")
	}
}

func TestIssuesComeInManualUnlessTheSettingsSayAutomatic(t *testing.T) {
	l, f := setup(t, issue("ENG-1", "ENG", "API", "Fix the pager"))
	if _, err := l.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if task, _, _ := l.Store.ForIssue("ENG-1"); task.Start != store.Manual {
		t.Fatalf("by default an issue's task is %s", task.Start)
	}
	l, f = setup(t, issue("ENG-2", "ENG", "API", "Fix the footer"))
	c := l.Config.Get()
	c.Autostart.Linear = true
	l.Config = config.Fixed(c)
	if _, err := l.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	task, _, _ := l.Store.ForIssue("ENG-2")
	if task.Start != store.Auto || task.State != store.Backlog {
		t.Fatalf("with autostart.linear the issue's task is %s, %s", task.State, task.Start)
	}
	if comments := f.of("commentCreate"); len(comments) != 1 || !strings.Contains(comments[0].Variables["body"].(string), "starts on its own") {
		t.Errorf("comments = %+v", comments)
	}
}
