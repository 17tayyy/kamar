package intake

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

type ghIssue struct {
	title, body string
	labels      []string
	closed      bool
	pull        bool
}

// fakeGitHub is a GitHub with the issues and pull requests of its repositories. As GitHub does, merging a pull request
// closes the issues its text says it fixes.
type fakeGitHub struct {
	mu     sync.Mutex
	issues map[string]map[int]*ghIssue
	pulls  []string
	// denied are the repositories whose issues the token may not read, and wrote each request that changed something.
	denied map[string]bool
	wrote  []string
}

var (
	ghPath = regexp.MustCompile(`^/repos/([^/]+/[^/]+)(/.*)?$`)
	closes = regexp.MustCompile(`(?im)\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?) ([\w.-]+/[\w.-]+)#(\d+)`)
)

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m := ghPath.FindStringSubmatch(r.URL.Path)
	if m == nil {
		http.NotFound(w, r)
		return
	}
	name, rest := m[1], m[2]
	if r.Method != http.MethodGet {
		f.wrote = append(f.wrote, r.Method+" "+r.URL.Path)
	}
	switch {
	case rest == "":
		w.Write([]byte(`{"private":true}`))
	case rest == "/issues" && r.Method == http.MethodGet:
		if f.denied[name] {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		label := r.URL.Query().Get("labels")
		out := []map[string]any{}
		for n, i := range f.issues[name] {
			if i.closed || label != "" && !slices.Contains(i.labels, label) {
				continue
			}
			one := map[string]any{"number": n, "title": i.title, "body": i.body, "state": "open", "user": map[string]any{"login": "ada"}}
			if i.pull {
				one["pull_request"] = map[string]any{}
			}
			out = append(out, one)
		}
		json.NewEncoder(w).Encode(out)
	case rest == "/pulls" && r.Method == http.MethodPost:
		var in struct{ Body string }
		json.NewDecoder(r.Body).Decode(&in)
		f.pulls = append(f.pulls, in.Body)
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintf(w, `{"number":%d,"html_url":"https://github.com/%s/pull/%d"}`, len(f.pulls), name, len(f.pulls))
	case strings.HasSuffix(rest, "/merge") && r.Method == http.MethodPut:
		n, _ := strconv.Atoi(strings.Split(rest, "/")[2])
		for _, c := range closes.FindAllStringSubmatch(f.pulls[n-1], -1) {
			k, _ := strconv.Atoi(c[2])
			if i := f.issues[c[1]][k]; i != nil {
				i.closed = true
			}
		}
		w.Write([]byte(`{"merged":true}`))
	default:
		http.NotFound(w, r)
	}
}

// access reaches f as every repository of a source, as kamar's token reaches GitHub.
func (f *fakeGitHub) access(t *testing.T) func(context.Context, string) (github.Repo, github.Client, error) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return func(ctx context.Context, source string) (github.Repo, github.Client, error) {
		r, err := github.Upstream(ctx, source)
		return r, github.Client{Token: "t", API: srv.URL}, err
	}
}

func gitHubIntake(t *testing.T, f *fakeGitHub, cfg config.Config) *GitHub {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return &GitHub{Access: f.access(t), Store: s, Config: config.Fixed(cfg)}
}

const (
	apiSource = "https://github.com/acme/api.git"
	webSource = "https://github.com/acme/web.git"
)

func TestALabeledIssueOfGitHubIsATaskOfTheBacklogOnce(t *testing.T) {
	f := &fakeGitHub{issues: map[string]map[int]*ghIssue{"acme/api": {
		7: {title: "Fix the pager", body: "Page 3 is missing.", labels: []string{"bug", "kamar"}},
		8: {title: "Not for kamar", labels: []string{"bug"}},
		9: {title: "A pull request", labels: []string{"kamar"}, pull: true},
	}}}
	g := gitHubIntake(t, f, config.Config{Repos: []config.Repo{{Source: apiSource, Base: "main", Gates: []string{"test=go test ./..."}}}})
	ctx := context.Background()
	if n, err := g.Poll(ctx); err != nil || n != 1 {
		t.Fatalf("Poll = %d, %v", n, err)
	}
	task, ok, _ := g.Store.ForIssue("acme/api#7")
	if !ok || task.State != store.Backlog || task.Start != store.Manual || !task.WantsPR || task.Source != apiSource || task.Base != "main" ||
		len(task.Gates) != 1 || !task.Plan || task.Text != "Fix the pager\n\nPage 3 is missing." {
		t.Fatalf("the task of acme/api#7: %+v", task)
	}
	if n, err := g.Poll(ctx); err != nil || n != 0 {
		t.Errorf("a second look took %d, %v", n, err)
	}
	// Neither is it taken again once its task ended, while the issue is still open.
	if _, err := g.Store.Cancel(task.ID, store.Stop{By: "user"}); err != nil {
		t.Fatal(err)
	}
	if n, err := g.Poll(ctx); err != nil || n != 0 {
		t.Errorf("an issue whose task ended was taken again: %d, %v", n, err)
	}
	if all, _ := g.Store.List(10); len(all) != 1 {
		t.Errorf("%d tasks for one issue", len(all))
	}
	if len(f.wrote) != 0 {
		t.Errorf("kamar wrote on GitHub: %v", f.wrote)
	}
}

func TestAnIssueWithATaskMadeByHandIsNotTakenByItsLabel(t *testing.T) {
	f := &fakeGitHub{issues: map[string]map[int]*ghIssue{"acme/api": {7: {title: "Fix the pager", labels: []string{"kamar"}}}}}
	g := gitHubIntake(t, f, config.Config{Repos: []config.Repo{{Source: apiSource}}})
	if _, err := g.Store.Add(store.Task{Source: apiSource, Text: "Fix it", Issue: "Acme/API#7"}); err != nil {
		t.Fatal(err)
	}
	if n, err := g.Poll(context.Background()); err != nil || n != 0 {
		t.Errorf("Poll = %d, %v", n, err)
	}
}

func TestTheLabelAndThePlannerOfGitHubIssuesAreSettings(t *testing.T) {
	f := &fakeGitHub{issues: map[string]map[int]*ghIssue{"acme/api": {
		7: {title: "Fix the pager", labels: []string{"kamar"}}, 8: {title: "Fix the header", labels: []string{"for agents"}}}}}
	off := false
	g := gitHubIntake(t, f, config.Config{GitHub: config.Linear{Label: "for agents", Plan: &off}, Repos: []config.Repo{{Source: apiSource}}})
	if n, err := g.Poll(context.Background()); err != nil || n != 1 {
		t.Fatalf("Poll = %d, %v", n, err)
	}
	if task, ok, _ := g.Store.ForIssue("acme/api#8"); !ok || task.Plan {
		t.Errorf("the task of acme/api#8: %+v", task)
	}
}

func TestOnlyTheRepositoriesWhoseIssuesComeFromGitHubAreRead(t *testing.T) {
	labeled := func() map[int]*ghIssue { return map[int]*ghIssue{1: {title: "One", labels: []string{"kamar"}}} }
	for name, c := range map[string]struct {
		repo config.Repo
		want int
	}{
		"no Linear":            {config.Repo{}, 1},
		"a team in Linear":     {config.Repo{Linear: config.LinearRepo{Team: "ENG"}}, 0},
		"a team, but GitHub":   {config.Repo{Issues: config.IssuesGitHub, Linear: config.LinearRepo{Team: "ENG"}}, 1},
		"Linear, with no team": {config.Repo{Issues: config.IssuesLinear}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			c.repo.Source = apiSource
			g := gitHubIntake(t, &fakeGitHub{issues: map[string]map[int]*ghIssue{"acme/api": labeled()}}, config.Config{Repos: []config.Repo{c.repo}})
			if n, err := g.Poll(context.Background()); err != nil || n != c.want {
				t.Errorf("Poll = %d, %v, not %d", n, err, c.want)
			}
			teams := (&Linear{Config: g.Config}).Teams()
			if fromLinear := len(teams) > 0; fromLinear && c.want > 0 {
				t.Errorf("its issues come from GitHub and from the teams %v too", teams)
			}
		})
	}
}

func TestARepositoryKamarCannotReadIsSaidOnceAndKeepsNoOther(t *testing.T) {
	f := &fakeGitHub{denied: map[string]bool{"acme/api": true},
		issues: map[string]map[int]*ghIssue{"acme/web": {1: {title: "One", labels: []string{"kamar"}}}}}
	g := gitHubIntake(t, f, config.Config{Repos: []config.Repo{{Source: apiSource}, {Source: webSource}, {Source: t.TempDir()}}})
	var said []string
	g.Say = func(s string) { said = append(said, s) }
	for range 2 {
		if _, err := g.Poll(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok, _ := g.Store.ForIssue("acme/web#1"); !ok {
		t.Error("the issue of the other repository was not taken")
	}
	if n := strings.Count(strings.Join(said, "\n"), "may not read the issues of acme/api"); n != 1 || len(said) != 2 {
		t.Errorf("kamar said %q", said)
	}
}

// toFake publishes on the fake GitHub, with no branch to push there.
type toFake struct{ github.Publisher }

func (toFake) Push(context.Context, repo.Worktree) error { return nil }

func TestAnIssueOfGitHubGoesFromItsLabelToClosedByTheMerge(t *testing.T) {
	f := &fakeGitHub{issues: map[string]map[int]*ghIssue{"acme/api": {
		7: {title: "The pager skips the last page", body: "With 21 items and 10 a page, page 3 is missing.", labels: []string{"kamar"}},
		8: {title: "Another one"}}}}
	src := pagerRepo(t)
	if out, err := exec.Command("git", "-C", src, "remote", "add", "origin", "https://github.com/acme/api.git").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	g := gitHubIntake(t, f, config.Config{Repos: []config.Repo{{Source: src}}})
	ctx := context.Background()
	if n, err := g.Poll(ctx); err != nil || n != 1 {
		t.Fatalf("Poll = %d, %v", n, err)
	}
	task, _, _ := g.Store.ForIssue("acme/api#7")
	c := newPlanClaude(t)
	c.set(t, "plan-1", readyPlan)
	c.set(t, "points", "2")
	e := queue.Exec{Store: g.Store, IssueFor: (&Linear{Store: g.Store, Config: g.Config}).IssueText,
		Factory: factory.Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: c.bin}, Review: true, Identity: repo.Identity{Name: "Ada", Email: "ada@example.com"}},
		Publisher: func(ctx context.Context, source string) (factory.Publisher, error) {
			r, gc, err := g.Access(ctx, source)
			return toFake{github.Publisher{Repo: r, Client: gc}}, err
		}}
	if err := g.Store.Begin(task.ID, ""); err != nil {
		t.Fatal(err)
	}
	claimed, ok, err := g.Store.Claim()
	if err != nil || !ok {
		t.Fatalf("Claim = %v, %v", ok, err)
	}
	if _, err := e.Run(ctx, claimed, nil); err != nil {
		t.Fatal(err)
	}
	if read := c.get("plan-prompt-1"); !strings.Contains(read, "page 3 is missing") {
		t.Errorf("the planner read:\n%s", read)
	}
	task, _ = g.Store.Get(task.ID)
	if task.State != store.Done || task.PRNumber != 1 || len(f.pulls) != 1 || !strings.Contains(f.pulls[0], "\nFixes acme/api#7\n") {
		t.Fatalf("the task ended %s (%s) with the pull requests %q", task.State, task.Error, f.pulls)
	}
	if f.issues["acme/api"][7].closed {
		t.Fatal("the issue was closed before the merge")
	}
	r, gc, _ := g.Access(ctx, src)
	if err := gc.Merge(ctx, r, task.PRNumber, "squash", ""); err != nil {
		t.Fatal(err)
	}
	if !f.issues["acme/api"][7].closed || f.issues["acme/api"][8].closed {
		t.Errorf("after the merge: #7 closed %v, #8 closed %v", f.issues["acme/api"][7].closed, f.issues["acme/api"][8].closed)
	}
}
