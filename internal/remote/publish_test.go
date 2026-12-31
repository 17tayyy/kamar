package remote

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/api"
	"github.com/17tayyy/kamar/internal/exetest"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/repo/repotest"
	"github.com/17tayyy/kamar/internal/store"
)

// deskPublisher is GitHub as the desk reaches it: it records the worktrees it pushes from and the pull requests it opens.
type deskPublisher struct {
	mu     sync.Mutex
	pushed []string
	opened []github.PR
	// pushing, when set, hears each push as it starts, which then waits for release.
	pushing chan struct{}
	release chan struct{}
	// notPushed and notOpened, when set, are how GitHub refuses a push and a pull request.
	notPushed, notOpened error
}

func (p *deskPublisher) Push(_ context.Context, w repo.Worktree) error {
	if p.pushing != nil {
		p.pushing <- struct{}{}
		<-p.release
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.notPushed != nil {
		return p.notPushed
	}
	if _, err := os.Stat(w.Dir); err != nil {
		return err
	}
	p.pushed = append(p.pushed, w.Dir)
	return nil
}

// Public says the repository is private.
func (p *deskPublisher) Public(context.Context) (bool, error) { return false, nil }

func (p *deskPublisher) OpenPR(_ context.Context, pr github.PR) (github.Opened, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.notOpened != nil {
		return github.Opened{}, p.notOpened
	}
	p.opened = append(p.opened, pr)
	return github.Opened{Number: 12, URL: "https://github.com/acme/api/pull/12"}, nil
}

// remoteDone is a task the desk ran and finished without a pull request, the server set to publish it through
// publish_task, and a worker for the desk whose GitHub is pub. The server publishes nothing itself: it fails the test.
func remoteDone(t *testing.T) (*api.Server, *store.Store, Client, store.Task, func() *Worker, *deskPublisher) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	s, st, url, token := server(t)
	server := queue.Exec{Store: st, Publisher: func(context.Context, string) (factory.Publisher, error) {
		t.Error("kamar's server reached for GitHub itself, with a worktree it does not have")
		return nil, errors.New("not here")
	}}
	s.Tools = &mcp.Server{Store: st, Publish: server.Publish, PublishWait: 15 * time.Second}

	src := t.TempDir()
	git(t, src, "init", "--quiet", "--initial-branch=main")
	git(t, src, "commit", "--quiet", "--allow-empty", "-m", "init")
	bin := filepath.Join(t.TempDir(), "claude")
	exetest.Write(t, bin, `#!/bin/sh
case " $* " in *" --input-format stream-json "*) IFS= read -r line; printf '%s\n' "$line" > /dev/null ;; *) cat > /dev/null ;; esac
echo made here > made.txt
echo '{"type":"system","subtype":"init","session_id":"s1"}'
echo '{"type":"result","subtype":"success","is_error":false,"result":"Done.","session_id":"s1","num_turns":1}'
`)
	task, _ := st.Add(store.Task{Source: src, Text: "Make a file", Machine: "desk"})

	pub := &deskPublisher{}
	data := t.TempDir()
	worker := func() *Worker {
		return &Worker{Client: Client{Server: url, Token: token}, Machine: "desk", Slots: 1,
			Exec: queue.Exec{Factory: factory.Factory{Data: data, Runner: agent.Runner{Binary: bin},
				Identity: repo.Identity{Name: "Kamar", Email: "kamar@example.com"}},
				Publisher: func(context.Context, string) (factory.Publisher, error) { return pub, nil }},
			LogEvery: 50 * time.Millisecond, Wait: time.Second}
	}
	// The server may not have noticed yet that the last claim of a stopped worker is gone, and hand it the publishing:
	// this worker asks a server of its own, whose Close waits for its claims to end.
	first := httptest.NewServer(s.Handler())
	w := worker()
	w.Client.Server = first.URL
	stop := run(t, w)
	got := waitState(t, st, task.ID, func(t store.Task) bool { return t.State != store.Queued && t.State != store.Running })
	stop()
	first.Close()
	if got.State != store.Done || got.PRURL != "" {
		t.Fatalf("the desk's task = %s, %q, %s", got.State, got.PRURL, got.Error)
	}
	return s, st, Client{Server: url, Token: token}, got, worker, pub
}

// run runs a worker until the function it returns stops it.
func run(t *testing.T, w *Worker) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	stopped := false
	stop := func() {
		if !stopped {
			stopped = true
			cancel()
			<-done
		}
	}
	t.Cleanup(stop)
	return stop
}

func worktreeOf(t *testing.T, task store.Task) string {
	t.Helper()
	var r factory.Report
	if err := json.Unmarshal(task.Report, &r); err != nil || r.Worktree.Dir == "" {
		t.Fatalf("the task's report: %v %s", err, task.Report)
	}
	return r.Worktree.Dir
}

func TestPublishingATaskOfAComputerHasThatComputerPushIt(t *testing.T) {
	_, st, c, task, worker, pub := remoteDone(t)
	run(t, worker())

	p, err := c.Publish(context.Background(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if p.PR != 12 || p.URL != "https://github.com/acme/api/pull/12" {
		t.Fatalf("publish_task = %+v", p)
	}
	got, _ := st.Get(task.ID)
	if got.PRNumber != 12 || got.PRURL != p.URL || got.Publishing || got.Error != "" {
		t.Errorf("the server's task = #%d %q, publishing %v, error %q", got.PRNumber, got.PRURL, got.Publishing, got.Error)
	}
	pub.mu.Lock()
	defer pub.mu.Unlock()
	if len(pub.pushed) != 1 || pub.pushed[0] != worktreeOf(t, task) {
		t.Errorf("the desk pushed from %v, not the task's worktree %s", pub.pushed, worktreeOf(t, task))
	}
	if len(pub.opened) != 1 || pub.opened[0].Title != "Make a file" || !pub.opened[0].Draft || !strings.Contains(pub.opened[0].Body, "Make a file") {
		t.Errorf("the desk opened %+v", pub.opened)
	}
}

// The computer finds out how publishing what a run did goes once kamar's server has the run as over.
func TestTheServerKeepsHowPublishingOnAComputerWent(t *testing.T) {
	s, st, _, done, worker, pub := remoteDone(t)
	run(t, worker())
	for _, tc := range []struct {
		name, lacks          string
		notPushed, notOpened error
		state                store.State
	}{
		{name: "its pull request", lacks: mcp.LacksPull, notOpened: errors.New("github: 403"), state: store.Done},
		{name: "its branch", lacks: mcp.LacksBranch, notPushed: errors.New("permission to push denied"), state: store.NeedsHuman},
	} {
		pub.mu.Lock()
		pub.notPushed, pub.notOpened = tc.notPushed, tc.notOpened
		pub.mu.Unlock()
		task, err := st.Add(store.Task{Source: done.Source, Text: "Make a file", Machine: "desk", WantsPR: true})
		if err != nil {
			t.Fatal(err)
		}
		got := waitState(t, st, task.ID, func(t store.Task) bool { return t.Error != "" })
		if got.State != tc.state || got.Publishing || !reason.Is(got.Error, reason.Publishing) {
			t.Errorf("%s: the server has the task %s, publishing %v, error %q", tc.name, got.State, got.Publishing, got.Error)
		}
		if lacks := s.Tools.Lacks(got); lacks != tc.lacks {
			t.Errorf("%s: the task lacks %q, want %q", tc.name, lacks, tc.lacks)
		}

		pub.mu.Lock()
		pub.notPushed, pub.notOpened = nil, nil
		pub.mu.Unlock()
		if err := st.AskPublish(task.ID); err != nil {
			t.Fatal(err)
		}
		got = waitState(t, st, task.ID, func(t store.Task) bool { return t.PRURL != "" && t.Error == "" })
		if got.State != store.Done || got.Publishing {
			t.Errorf("%s, once GitHub takes it: the task is %s, publishing %v", tc.name, got.State, got.Publishing)
		}
	}
}

// A pull request that is there already does not say that the branch went up: how the push went does.
func TestPublishingABranchThatDidNotGoUpWaitsForItsPush(t *testing.T) {
	s, st, c, task, worker, pub := remoteDone(t)
	if err := st.SetPR(task.ID, 12, "https://github.com/acme/api/pull/12"); err != nil {
		t.Fatal(err)
	}
	var r factory.Report
	if err := json.Unmarshal(task.Report, &r); err != nil {
		t.Fatal(err)
	}
	r.MarkUnpushed("publishing: pushing kamar/x: refused")
	data, _ := json.Marshal(r)
	if _, err := st.DB().Exec(`UPDATE tasks SET state = ?, report = ?, error = ? WHERE id = ?`, store.NeedsHuman, string(data), r.Why, task.ID); err != nil {
		t.Fatal(err)
	}
	pub.pushing, pub.release = make(chan struct{}), make(chan struct{})
	run(t, worker())
	type answer struct {
		Published
		fail error
	}
	publish := func(refused error) answer {
		t.Helper()
		pub.mu.Lock()
		pub.notPushed = refused
		pub.mu.Unlock()
		said := make(chan answer, 1)
		go func() {
			p, err := c.Publish(context.Background(), task.ID)
			said <- answer{p, err}
		}()
		select {
		case <-pub.pushing:
		case <-time.After(10 * time.Second):
			t.Fatal("the desk was not handed the push")
		}
		select {
		case early := <-said:
			t.Errorf("publish_task answered with the push under way: %+v", early)
		case <-time.After(2500 * time.Millisecond):
		}
		pub.release <- struct{}{}
		select {
		case a := <-said:
			return a
		case <-time.After(10 * time.Second):
			t.Fatal("publish_task never answered")
			return answer{}
		}
	}

	if got := publish(errors.New("permission to push denied")); got.fail == nil || !strings.Contains(got.fail.Error(), "permission to push denied") {
		t.Errorf("publish_task of a branch refused again = %+v", got)
	}
	if got, _ := st.Get(task.ID); s.Tools.Lacks(got) != mcp.LacksBranch || got.Publishing {
		t.Errorf("the task whose branch was refused again lacks %q, publishing %v", s.Tools.Lacks(got), got.Publishing)
	}
	if got := publish(nil); got.fail != nil || got.PR != 12 || got.Publishing {
		t.Errorf("publish_task of a branch that went up = %+v", got)
	}
	if got, _ := st.Get(task.ID); s.Tools.Lacks(got) != "" || got.State != store.Done {
		t.Errorf("the task whose branch went up lacks %q and is %s", s.Tools.Lacks(got), got.State)
	}
}

func TestPublishingATaskOfAComputerThatIsOffWaitsForIt(t *testing.T) {
	_, st, c, task, worker, pub := remoteDone(t)
	if _, err := st.DB().Exec(`UPDATE devices SET worked_at = ?`, time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}

	p, err := c.Publish(context.Background(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if p.URL != "" || !p.Publishing || p.Machine != "desk" || !strings.Contains(p.Note, "once it is on") {
		t.Fatalf("publish_task with the desk off = %+v", p)
	}
	if got, _ := st.Get(task.ID); !got.Publishing || got.PRURL != "" {
		t.Fatalf("the task does not wait for the desk: %+v", got)
	}
	if again, err := c.Publish(context.Background(), task.ID); err != nil || !again.Publishing {
		t.Fatalf("asking again = %+v, %v", again, err)
	}

	run(t, worker())
	got := waitState(t, st, task.ID, func(t store.Task) bool { return t.PRURL != "" && !t.Publishing })
	if got.PRNumber != 12 {
		t.Errorf("the task once the desk is back = %+v", got)
	}
	pub.mu.Lock()
	defer pub.mu.Unlock()
	if len(pub.pushed) != 1 || pub.pushed[0] != worktreeOf(t, task) || len(pub.opened) != 1 {
		t.Errorf("the desk pushed %v and opened %d pull requests", pub.pushed, len(pub.opened))
	}
}

func TestAComputerUpdatesOnlyOnceItsPublishesEnd(t *testing.T) {
	s, st, _, task, worker, pub := remoteDone(t)
	if err := st.AskPublish(task.ID); err != nil {
		t.Fatal(err)
	}
	s.Version = "v2"
	pub.pushing, pub.release = make(chan struct{}), make(chan struct{})
	updated := make(chan store.Task, 1)
	w := worker()
	w.Wait, w.Version, w.Platform = 100*time.Millisecond, "v1", runtime.GOOS+"/"+runtime.GOARCH
	w.Update = func(context.Context, string) error {
		got, _ := st.Get(task.ID)
		select {
		case updated <- got:
		default:
		}
		return errors.New("not in a test")
	}
	run(t, w)
	var once sync.Once
	release := func() { once.Do(func() { close(pub.release) }) }
	t.Cleanup(release)
	select {
	case <-pub.pushing:
	case <-time.After(10 * time.Second):
		t.Fatal("the desk was not handed the publishing")
	}
	select {
	case got := <-updated:
		t.Fatalf("the desk updated with a push under way: %+v", got)
	case <-time.After(time.Second):
	}
	release()
	select {
	case got := <-updated:
		if got.PRURL == "" || got.Publishing {
			t.Errorf("the desk updated before its publishing was settled: %+v", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the desk never updated once its publishing ended")
	}
}

func TestAComputerPublishesATaskOutOfReachOfItsWorktreesHooksAndConfiguration(t *testing.T) {
	const token = "s3cret-of-the-push"
	_, st, c, task, worker, _ := remoteDone(t)
	root := t.TempDir()
	bare := filepath.Join(root, "acme", "api.git")
	git(t, root, "init", "--quiet", "--bare", bare)
	repotest.GitHub(t, repotest.Repos(t, root, token))
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /repos/acme/api":
			io.WriteString(w, `{"private":true}`)
		case "POST /repos/acme/api/pulls":
			w.WriteHeader(http.StatusCreated)
			io.WriteString(w, `{"number":12,"html_url":"https://github.com/acme/api/pull/12"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(gh.Close)
	p := github.Publisher{Repo: github.Repo{Owner: "acme", Name: "api"}, Client: github.Client{Token: token, API: gh.URL}}
	dir := worktreeOf(t, task)
	trap := repotest.Set(t, dir, p.Repo.CloneURL())
	w := worker()
	w.Exec.Publisher = func(context.Context, string) (factory.Publisher, error) { return p, nil }
	run(t, w)

	said, err := c.Publish(context.Background(), task.ID)
	if err != nil || said.PR != 12 {
		t.Errorf("publish_task = %+v, %v", said, err)
	}
	head := gitSays(t, dir, "rev-parse", "HEAD")
	if refs := gitSays(t, bare, "for-each-ref", "--format=%(objectname) %(refname)"); refs != head+" refs/heads/kamar/"+task.ID {
		t.Errorf("GitHub has %q, not the task's branch alone, at %s", refs, head)
	}
	got, _ := st.Get(task.ID)
	trap.Check(t, token, got.Error+string(got.Report), dir, gitSays(t, dir, "rev-parse", "--path-format=absolute", "--git-common-dir"))
}

func gitSays(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}
