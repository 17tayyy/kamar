package queue

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/network"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/repo/repotest"
	"github.com/17tayyy/kamar/internal/store"
)

func init() { network.Waits = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond} }

// fakeGitHub is GitHub for kamar's own publisher: git over HTTP, at https://github.com/ as git sees it, and the API,
// for acme/api. cutPushes and badCalls are how many pushes it cuts and how many calls it answers with a 502 before it
// works again.
type fakeGitHub struct {
	mu                  sync.Mutex
	cutPushes, badCalls int
	// pushes and opens count the times a push was begun and a pull request asked for.
	pushes, opens int
	pr            github.PR
	bare          string
}

func newFakeGitHub(t *testing.T) (*fakeGitHub, github.Publisher) {
	t.Helper()
	bin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	root := t.TempDir()
	g := &fakeGitHub{bare: filepath.Join(root, "acme", "api.git")}
	git(t, root, "init", "--quiet", "--bare", g.bare)
	git(t, g.bare, "config", "http.receivepack", "true")
	backend := &cgi.Handler{Path: bin, Args: []string{"http-backend"}, Env: []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1"}}
	answer := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		switch {
		case strings.HasPrefix(r.URL.Path, "/acme/"):
			if r.URL.Query().Get("service") == "git-receive-pack" {
				g.pushes++
				if g.pushes <= g.cutPushes {
					if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
						conn.Close()
					}
					return
				}
			}
			backend.ServeHTTP(w, r)
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/api/pulls":
			g.opens++
			if g.opens <= g.badCalls {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			json.NewDecoder(r.Body).Decode(&g.pr)
			w.WriteHeader(http.StatusCreated)
			io.WriteString(w, `{"number":9,"html_url":"https://github.com/acme/api/pull/9"}`)
		case r.URL.Path == "/repos/acme/api":
			io.WriteString(w, `{"private":true}`)
		default:
			http.NotFound(w, r)
		}
	})
	srv := httptest.NewServer(answer)
	t.Cleanup(srv.Close)
	repotest.GitHub(t, answer)
	return g, github.Publisher{Repo: github.Repo{Owner: "acme", Name: "api"}, Client: github.Client{Token: "tok", API: srv.URL}}
}

// publishing runs a task that adds a file and publishes with p, and returns it once it ended.
func publishing(t *testing.T, p factory.Publisher) (store.Task, factory.Report, error) {
	t.Helper()
	s, f := setup(t, "echo hi > done.txt")
	e := Exec{Store: s, Factory: f, Publisher: func(context.Context, string) (factory.Publisher, error) { return p, nil }}
	task, err := s.Add(store.Task{Source: source(t), Text: "Add done.txt", WantsPR: true})
	if err != nil {
		t.Fatal(err)
	}
	s.Start(task.ID)
	_, rerr := e.Run(context.Background(), task, nil)
	got, err := s.Get(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	return got, report(t, got), rerr
}

func TestATaskIsPublishedOnceTheNetworkIsBack(t *testing.T) {
	g, p := newFakeGitHub(t)
	g.cutPushes, g.badCalls = 2, 1
	got, r, err := publishing(t, p)
	if err != nil || got.State != store.Done || got.Error != "" || got.PRNumber != 9 || r.NeedsHuman || r.Unpushed != nil {
		t.Fatalf("Run = %v; the task = %s, PR %d, %q; report needs a person %v, %q", err, got.State, got.PRNumber, got.Error, r.NeedsHuman, r.Why)
	}
	if g.pushes != 3 || g.opens != 2 {
		t.Errorf("it pushed %d times and asked for the pull request %d times", g.pushes, g.opens)
	}
	if pushed, head := git(t, g.bare, "rev-parse", g.pr.Head), git(t, r.Worktree.Dir, "rev-parse", "HEAD"); pushed != head {
		t.Errorf("the pull request's branch is at %s, not at the task's %s", pushed, head)
	}
}

func TestATaskTheNetworkKeepsFromPublishingSaysHowManyTimesItTried(t *testing.T) {
	g, p := newFakeGitHub(t)
	g.cutPushes = 1000
	got, r, err := publishing(t, p)
	if err == nil || got.State != store.NeedsHuman || g.pushes != 4 || g.opens != 0 || r.Why != got.Error ||
		!strings.HasPrefix(got.Error, "publishing: pushing kamar/"+got.ID+": git push to https://github.com/acme/api.git: exit status 128 (tried 4 times): fatal: ") {
		t.Errorf("Run = %v; the task = %s, %q, after %d pushes", err, got.State, got.Error, g.pushes)
	}
}

func TestATaskWhosePushIsRejectedIsNotPushedAgain(t *testing.T) {
	g, p := newFakeGitHub(t)
	if err := os.WriteFile(filepath.Join(g.bare, "hooks", "pre-receive"), []byte("#!/bin/sh\necho 'the branch is protected' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, r, err := publishing(t, p)
	if err == nil || got.State != store.NeedsHuman || got.PRURL != "" || g.pushes != 1 || g.opens != 0 || !r.NeedsHuman || r.Why != got.Error ||
		!strings.HasPrefix(got.Error, "publishing: pushing kamar/"+got.ID+": git push to https://github.com/acme/api.git: exit status 1: ") ||
		!strings.Contains(got.Error, "[remote rejected]") || strings.Contains(got.Error, "tried") {
		t.Errorf("Run = %v; the task = %s, %q, after %d pushes", err, got.State, got.Error, g.pushes)
	}
}

// trapPublisher is GitHub's publisher, with every trap an agent can leave for the push laid in the worktree before it.
type trapPublisher struct {
	github.Publisher
	t    *testing.T
	trap *repotest.Trap
}

func (p *trapPublisher) Push(ctx context.Context, w repo.Worktree) error {
	p.trap = repotest.Set(p.t, w.Dir, p.Repo.CloneURL())
	return p.Publisher.Push(ctx, w)
}

func TestATaskIsPublishedOutOfReachOfItsWorktreesHooksAndConfiguration(t *testing.T) {
	g, p := newFakeGitHub(t)
	// Git gets in with the token alone.
	p.Client.Token = "s3cret-of-the-push"
	repotest.GitHub(t, repotest.Repos(t, filepath.Dir(filepath.Dir(g.bare)), p.Client.Token))
	tp := &trapPublisher{Publisher: p, t: t}
	got, r, err := publishing(t, tp)
	if err != nil || got.State != store.Done || got.PRNumber != 9 {
		t.Errorf("Run = %v; the task = %s, PR %d, %q", err, got.State, got.PRNumber, got.Error)
	}
	head := git(t, r.Worktree.Dir, "rev-parse", "HEAD")
	if refs := git(t, g.bare, "for-each-ref", "--format=%(objectname) %(refname)"); refs != head+" refs/heads/"+r.Worktree.Branch {
		t.Errorf("GitHub has %q, not the task's branch alone, at %s", refs, head)
	}
	clone := git(t, r.Worktree.Dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	tp.trap.Check(t, p.Client.Token, got.Error+string(got.Report), r.Worktree.Dir, clone)
}
