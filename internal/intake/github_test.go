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
	comments    []string
}

func (i *ghIssue) json(n int) map[string]any {
	one := map[string]any{"number": n, "title": i.title, "body": i.body, "state": "open", "user": map[string]any{"login": "ada"}, "comments": len(i.comments)}
	if i.pull {
		one["pull_request"] = map[string]any{}
	}
	return one
}

// fakeGitHub is a GitHub with the issues and pull requests of its repositories. As GitHub does, merging a pull request
// closes the issues its text says it fixes.
type fakeGitHub struct {
	mu     sync.Mutex
	issues map[string]map[int]*ghIssue
	pulls  []string
	// public are the repositories anyone reads, and mute has GitHub refuse to give any comments.
	public map[string]bool
	mute   bool
	// denied are the repositories whose issues the token may not read, and wrote each request that changed something.
	denied map[string]bool
	wrote  []string
}

var (
	ghPath = regexp.MustCompile(`^/repos/([^/]+/[^/]+)(/.*)?$`)
	oneOf  = regexp.MustCompile(`^/issues/(\d+)(/comments)?$`)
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
		fmt.Fprintf(w, `{"private":%v}`, !f.public[name])
	case oneOf.MatchString(rest) && r.Method == http.MethodGet:
		m := oneOf.FindStringSubmatch(rest)
		n, _ := strconv.Atoi(m[1])
		i := f.issues[name][n]
		switch {
		case i == nil:
			http.NotFound(w, r)
		case m[2] == "":
			json.NewEncoder(w).Encode(i.json(n))
		case f.mute:
			w.WriteHeader(http.StatusForbidden)
		default:
			out := []map[string]any{}
			for _, c := range i.comments {
				out = append(out, map[string]any{"body": c, "created_at": "2026-12-01T09:00:00Z", "user": map[string]any{"login": "grace"}})
			}
			json.NewEncoder(w).Encode(out)
		}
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
			out = append(out, i.json(n))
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
	g := gitHubIntake(t, f, config.Config{GitHub: config.OnGitHub{Linear: config.Linear{Label: "for agents", Plan: &off}}, Repos: []config.Repo{{Source: apiSource}}})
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

func TestThePlannerReadsTheCommentsOfAnIssueOfGitHub(t *testing.T) {
	pager := &ghIssue{title: "Fix the pager", body: "Page 3 is missing.", labels: []string{"kamar"}, comments: []string{"Only with 21 items."}}
	f := &fakeGitHub{mute: true, issues: map[string]map[int]*ghIssue{"acme/api": {7: pager, 8: {title: "Fix the header", labels: []string{"kamar"}}}}}
	g := gitHubIntake(t, f, config.Config{Repos: []config.Repo{{Source: apiSource}}})
	var said []string
	g.Say = func(s string) { said = append(said, s) }
	ctx := context.Background()
	// While GitHub does not give its comments the issue waits, and the others do not wait for it.
	if n, err := g.Poll(ctx); err != nil || n != 1 {
		t.Fatalf("Poll = %d, %v", n, err)
	}
	if _, had, _ := g.Store.ForIssue("acme/api#7"); had || !strings.Contains(strings.Join(said, "\n"), "reading the comments of acme/api#7") {
		t.Errorf("taken without its comments: %v; kamar said %q", had, said)
	}
	f.mute = false
	if n, err := g.Poll(ctx); err != nil || n != 1 {
		t.Fatalf("Poll = %d, %v", n, err)
	}
	const read = "Fix the pager\n\nPage 3 is missing.\n\nComments:\n\ngrace, 2026-12-01:\nOnly with 21 items."
	if task, _, _ := g.Store.ForIssue("acme/api#7"); task.Text != read || task.IssueRead != read {
		t.Errorf("its task reads:\n%s", task.Text)
	}
}

func TestThePlannerRereadsAnIssueOfGitHubOnlyInAPrivateRepository(t *testing.T) {
	const then, now = "Fix the pager\n\nPage 3 is missing.", "Fix the pager\n\nPages 3 and 4 are missing.\n\nComments:\n\ngrace, 2026-12-01:\nOnly with 21 items."
	for name, c := range map[string]struct {
		public, marked bool
		want           string
	}{
		"private":       {want: now},
		"public":        {public: true, want: then},
		"marked public": {marked: true, want: then},
	} {
		t.Run(name, func(t *testing.T) {
			pager := &ghIssue{title: "Fix the pager", body: "Page 3 is missing.", labels: []string{"kamar"}}
			f := &fakeGitHub{public: map[string]bool{"acme/api": c.public}, issues: map[string]map[int]*ghIssue{"acme/api": {7: pager}}}
			g := gitHubIntake(t, f, config.Config{Repos: []config.Repo{{Source: apiSource, Public: c.marked}}})
			ctx := context.Background()
			if _, err := g.Poll(ctx); err != nil {
				t.Fatal(err)
			}
			pager.body, pager.comments = "Pages 3 and 4 are missing.", []string{"Only with 21 items."}
			task, _, _ := g.Store.ForIssue("acme/api#7")
			if got := g.IssueText(ctx, task); got != c.want {
				t.Errorf("the planner reads:\n%s", got)
			}
			// What the user wrote in the task goes first.
			task.Text = "Only page 3."
			if got := g.IssueText(ctx, task); !strings.HasPrefix(got, "Only page 3.\n") || !strings.HasSuffix(got, c.want) || !strings.Contains(got, "on GitHub") {
				t.Errorf("once edited, the planner reads:\n%s", got)
			}
			// While GitHub does not answer, it is the text kamar has.
			task.Text = task.IssueRead
			delete(f.issues["acme/api"], 7)
			if got := g.IssueText(ctx, task); got != then {
				t.Errorf("without GitHub, the planner reads:\n%s", got)
			}
			// Neither is it read again once the planner made the task.
			task.Text, task.Report = "Fix the pager of the list.", json.RawMessage(`{"Rounds":[{}]}`)
			if got := g.IssueText(ctx, task); got != task.Text {
				t.Errorf("once made, the task reads:\n%s", got)
			}
		})
	}
}

func TestIssuesOfGitHubComeInManualUnlessTheSettingsSayAutomatic(t *testing.T) {
	for auto, want := range map[bool]store.Start{false: store.Manual, true: store.Auto} {
		f := &fakeGitHub{issues: map[string]map[int]*ghIssue{"acme/api": {7: {title: "Fix the pager", labels: []string{"kamar"}}}}}
		g := gitHubIntake(t, f, config.Config{Autostart: config.Autostart{Linear: !auto, GitHub: auto}, Repos: []config.Repo{{Source: apiSource}}})
		if n, err := g.Poll(context.Background()); err != nil || n != 1 {
			t.Fatalf("Poll = %d, %v", n, err)
		}
		if task, _, _ := g.Store.ForIssue("acme/api#7"); task.Start != want || task.State != store.Backlog {
			t.Errorf("with autostart.github %v the issue's task is %s, %s", auto, task.State, task.Start)
		}
	}
}

// toFake publishes on the fake GitHub, with no branch to push there.
type toFake struct{ github.Publisher }

func (toFake) Push(context.Context, repo.Worktree) error { return nil }

func TestAnIssueOfGitHubGoesFromItsLabelToClosedByTheMerge(t *testing.T) {
	for name, public := range map[string]bool{"private": false, "public": true} {
		t.Run(name, func(t *testing.T) { fromLabelToMerge(t, public) })
	}
}

func fromLabelToMerge(t *testing.T, public bool) {
	t.Helper()
	f := &fakeGitHub{public: map[string]bool{"acme/api": public}, issues: map[string]map[int]*ghIssue{"acme/api": {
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
	e := queue.Exec{Store: g.Store, IssueFor: g.IssueText,
		Factory: factory.Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: c.bin}, Review: true, Identity: repo.Identity{Name: "Ada", Email: "ada@example.com"},
			Visibility: func(context.Context, string) (bool, error) { return public, nil }},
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
