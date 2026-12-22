package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/intake"
	"github.com/17tayyy/kamar/internal/linear"
	"github.com/17tayyy/kamar/internal/store"
)

// trackers answers as Linear and GitHub do with the issues it has, by reference: the type of state on Linear, open or
// closed on GitHub. It fails the test when something is asked to change.
type trackers struct {
	issues map[string]string
	down   bool
	// blind is a GitHub whose token may not read issues.
	blind bool
}

func (f *trackers) drifts(t *testing.T, s *Server) *intake.Drifts {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f.down {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if n, ok := strings.CutPrefix(r.URL.Path, "/repos/acme/api/issues/"); ok {
			if r.Method != http.MethodGet {
				t.Errorf("kamar asked GitHub to change an issue: %s %s", r.Method, r.URL)
			}
			if f.issues["acme/api#"+n] == "" || f.blind {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			fmt.Fprintf(w, `{"number":%s,"state":%q,"html_url":"https://github.com/acme/api/issues/%s"}`, n, f.issues["acme/api#"+n], n)
			return
		}
		if r.URL.Path == "/repos/acme/api/issues" {
			if f.blind {
				w.WriteHeader(http.StatusNotFound)
			}
			fmt.Fprint(w, "[]")
			return
		}
		var c struct{ Query string }
		json.NewDecoder(r.Body).Decode(&c)
		if strings.Contains(c.Query, "mutation") {
			t.Errorf("kamar asked Linear to change an issue: %s", c.Query)
		}
		var nodes []string
		for id, kind := range f.issues {
			if strings.HasPrefix(id, "ENG-") {
				nodes = append(nodes, fmt.Sprintf(`{"identifier":%q,"url":"https://linear.app/acme/issue/%s","state":{"name":%q,"type":%q}}`, id, id, "In "+kind, kind))
			}
		}
		fmt.Fprintf(w, `{"data":{"issues":{"nodes":[%s]}}}`, strings.Join(nodes, ","))
	}))
	t.Cleanup(srv.Close)
	return &intake.Drifts{Store: s.Store, Config: s.Config,
		Linear: func() (linear.Client, error) { return linear.Client{Key: "k", URL: srv.URL}, nil },
		GitHub: func(context.Context, string) (github.Repo, github.Client, error) {
			return github.Repo{Owner: "acme", Name: "api"}, github.Client{API: srv.URL, HTTP: srv.Client()}, nil
		}}
}

func TestStatusShowsTheTasksThatNoLongerAgreeWithTheirIssue(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s := &Server{Store: st, Config: config.Fixed(config.Config{Repos: []config.Repo{{Source: src}}})}
	number := 20
	add := func(issue string, state store.State, merged bool) string {
		t.Helper()
		task, err := st.Add(store.Task{Source: src, Text: "Work on " + issue, Issue: issue, WantsPR: true, State: store.Backlog})
		if err != nil {
			t.Fatal(err)
		}
		if state == store.Backlog {
			return task.ID
		}
		st.Begin(task.ID, "")
		st.Start(task.ID)
		st.Finish(task.ID, state, nil, "")
		if merged {
			number++
			at := time.Now().Add(-time.Hour)
			url := fmt.Sprintf("https://github.com/acme/api/pull/%d", number)
			st.SetPR(task.ID, number, url)
			st.SavePull(store.Pull{Repo: "acme/api", TaskID: task.ID, Pull: github.Pull{Number: number, State: "closed", URL: url, Merged: &at}})
		}
		return task.ID
	}
	closed := add("ENG-1", store.Backlog, false)
	add("ENG-2", store.Backlog, false)
	open := add("ENG-3", store.Done, true)
	add("ENG-4", store.Done, true)
	cancelled := add("ENG-5", store.NeedsHuman, false)
	// Its issue went on with a later task, which closed it.
	add("ENG-6", store.Failed, false)
	add("ENG-6", store.Done, true)
	onGitHub := add("acme/api#1", store.Backlog, false)
	openOnGitHub := add("acme/api#2", store.Done, true)

	f := &trackers{issues: map[string]string{"ENG-1": "completed", "ENG-2": "started", "ENG-3": "started", "ENG-4": "completed", "ENG-5": "canceled",
		"ENG-6": "completed", "acme/api#1": "closed", "acme/api#2": "open"}}
	d := f.drifts(t, s)
	drifted := func() map[string]driftLine {
		t.Helper()
		var v statusView
		callOK(t, s, "status", `{}`, &v)
		out := map[string]driftLine{}
		for _, l := range v.Drifted {
			out[l.ID] = l
		}
		return out
	}
	if got := drifted(); len(got) != 0 {
		t.Errorf("before comparing them = %+v", got)
	}
	if err := d.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := drifted()
	for id, what := range map[string]string{closed: intake.IssueClosed, cancelled: intake.IssueClosed, onGitHub: intake.IssueClosed,
		open: intake.IssueOpen, openOnGitHub: intake.IssueOpen} {
		if got[id].What != what || got[id].Issue == "" || got[id].URL == "" {
			t.Errorf("task %s = %+v, want %s", id, got[id], what)
		}
	}
	if len(got) != 5 {
		t.Errorf("drifted = %+v", got)
	}
	if l := got[closed]; l.Why != "its issue ENG-1 is closed, In completed, and the task is still in the backlog" {
		t.Errorf("why = %q", l.Why)
	}
	if l := got[openOnGitHub]; l.Why != "its pull request merged and its issue acme/api#2 is still open" {
		t.Errorf("why = %q", l.Why)
	}
	text, _ := call(t, s, "status", `{}`)
	t.Logf("status: %s", text)
	if task, _ := st.Get(closed); task.State != store.Backlog {
		t.Errorf("comparing them left the task %s", task.State)
	}

	// While the trackers do not answer, what was known stays, but for what the user settled meanwhile.
	f.down = true
	if err := d.Check(context.Background()); err == nil {
		t.Error("a check that read nothing did not say so")
	}
	if _, err := st.Cancel(closed, store.Stop{}); err != nil {
		t.Fatal(err)
	}
	if got := drifted(); len(got) != 4 || got[closed].ID != "" {
		t.Errorf("after cancelling the one of the closed issue = %+v", got)
	}
	// One found stays until it is settled, however long ago it merged, but none that old is looked for.
	old := time.Now().AddDate(0, 0, -40)
	late := add("ENG-7", store.Done, true)
	for n, id := range map[int]string{21: open, number: late} {
		url := fmt.Sprintf("https://github.com/acme/api/pull/%d", n)
		if err := st.SavePull(store.Pull{Repo: "acme/api", TaskID: id, Pull: github.Pull{Number: n, State: "closed", URL: url, Merged: &old}}); err != nil {
			t.Fatal(err)
		}
	}
	f.down, f.issues["ENG-7"] = false, "started"
	for range 2 {
		if err := d.Check(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if got := drifted(); len(got) != 4 || got[open].What != intake.IssueOpen || got[late].ID != "" {
		t.Errorf("40 days after the merges = %+v", got)
	}

	f.issues["ENG-3"], f.issues["acme/api#2"] = "completed", "closed"
	if err := d.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := drifted(); len(got) != 2 {
		t.Errorf("once the issues closed = %+v", got)
	}
}

// driftWorld is a server with a store, and what adds to it a task of an issue in a state, with its pull request merged an
// hour ago when merged is its number.
func driftWorld(t *testing.T) (*Server, func(issue string, state store.State, merged int) string) {
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return &Server{Store: st, Config: config.Fixed(config.Config{Repos: []config.Repo{{Source: src}}})}, func(issue string, state store.State, merged int) string {
		t.Helper()
		task, err := st.Add(store.Task{Source: src, Text: "Work on " + issue, Issue: issue, WantsPR: true, State: store.Backlog})
		if err != nil {
			t.Fatal(err)
		}
		if state == store.Cancelled {
			if _, err := st.Cancel(task.ID, store.Stop{}); err != nil {
				t.Fatal(err)
			}
			return task.ID
		}
		st.Begin(task.ID, "")
		st.Start(task.ID)
		if err := st.Finish(task.ID, state, nil, ""); err != nil {
			t.Fatal(err)
		}
		if merged != 0 {
			at := time.Now().Add(-time.Hour)
			url := fmt.Sprintf("https://github.com/acme/api/pull/%d", merged)
			if err := st.SavePull(store.Pull{Repo: "acme/api", TaskID: task.ID, Pull: github.Pull{Number: merged, State: "closed", URL: url, Merged: &at}}); err != nil {
				t.Fatal(err)
			}
		}
		return task.ID
	}
}

// driftedNow are the tasks status lists after a check, which fails when fails says so.
func driftedNow(t *testing.T, s *Server, d *intake.Drifts, fails bool) map[string]string {
	t.Helper()
	if err := d.Check(context.Background()); (err != nil) != fails {
		t.Fatalf("the check = %v", err)
	}
	var v statusView
	callOK(t, s, "status", `{}`, &v)
	out := map[string]string{}
	for _, l := range v.Drifted {
		out[l.ID] = l.What
	}
	return out
}

func TestStatusLeavesOutTheTasksWhoseIssueIsGone(t *testing.T) {
	s, add := driftWorld(t)
	onLinear, onGitHub, elsewhere := add("ENG-1", store.Done, 21), add("acme/api#1", store.Done, 22), add("acme/old#1", store.Done, 23)
	f := &trackers{issues: map[string]string{"ENG-1": "started", "acme/api#1": "open"}}
	d := f.drifts(t, s)
	// That of a repository kamar had when it last looked.
	last, _ := json.Marshal([]intake.Drift{{Task: elsewhere, Issue: "acme/old#1", What: intake.IssueOpen, State: "open"}})
	if err := s.Store.SetFlag("issue_drift", string(last)); err != nil {
		t.Fatal(err)
	}
	if got := driftedNow(t, s, d, false); len(got) != 2 || got[onLinear] == "" || got[onGitHub] == "" {
		t.Errorf("without the repository of one = %v", got)
	}
	delete(f.issues, "acme/api#1")
	f.blind = true
	if got := driftedNow(t, s, d, true); len(got) != 2 {
		t.Errorf("when the token may not read issues = %v", got)
	}
	f.blind = false
	delete(f.issues, "ENG-1")
	if got := driftedNow(t, s, d, false); len(got) != 0 {
		t.Errorf("once their trackers have them no more = %v", got)
	}
}

func TestACancelledCopyIsNotTheLatestTaskOfItsIssue(t *testing.T) {
	s, add := driftWorld(t)
	merged, needs := add("ENG-1", store.Done, 21), add("ENG-2", store.NeedsHuman, 0)
	add("ENG-1", store.Cancelled, 0)
	add("ENG-2", store.Cancelled, 0)
	d := (&trackers{issues: map[string]string{"ENG-1": "started", "ENG-2": "completed"}}).drifts(t, s)
	if got := driftedNow(t, s, d, false); len(got) != 2 || got[merged] != intake.IssueOpen || got[needs] != intake.IssueClosed {
		t.Errorf("with a cancelled copy of each = %v", got)
	}
	// One that went on with it is.
	add("ENG-2", store.Done, 22)
	if got := driftedNow(t, s, d, false); len(got) != 1 || got[merged] == "" {
		t.Errorf("once another task followed = %v", got)
	}
}
