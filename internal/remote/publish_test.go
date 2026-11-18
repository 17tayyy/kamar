package remote

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// deskPublisher is GitHub as the desk reaches it: it records the worktrees it pushes from and the pull requests it opens.
type deskPublisher struct {
	mu     sync.Mutex
	pushed []string
	opened []github.PR
}

func (p *deskPublisher) Push(_ context.Context, w repo.Worktree) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, err := os.Stat(w.Dir); err != nil {
		return err
	}
	p.pushed = append(p.pushed, w.Dir)
	return nil
}

func (p *deskPublisher) OpenPR(_ context.Context, pr github.PR) (github.Opened, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.opened = append(p.opened, pr)
	return github.Opened{Number: 12, URL: "https://github.com/acme/api/pull/12"}, nil
}

// remoteDone is a task the desk ran and finished without a pull request, the server set to publish it through
// publish_task, and a worker for the desk whose GitHub is pub. The server publishes nothing itself: it fails the test.
func remoteDone(t *testing.T) (*store.Store, Client, store.Task, func() *Worker, *deskPublisher) {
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
	os.WriteFile(bin, []byte(`#!/bin/sh
cat > /dev/null
echo made here > made.txt
echo '{"type":"system","subtype":"init","session_id":"s1"}'
echo '{"type":"result","subtype":"success","is_error":false,"result":"Done.","session_id":"s1","num_turns":1}'
`), 0o755)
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
	stop := run(t, worker())
	got := waitState(t, st, task.ID, func(t store.Task) bool { return t.State != store.Queued && t.State != store.Running })
	stop()
	if got.State != store.Done || got.PRURL != "" {
		t.Fatalf("the desk's task = %s, %q, %s", got.State, got.PRURL, got.Error)
	}
	return st, Client{Server: url, Token: token}, got, worker, pub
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
	st, c, task, worker, pub := remoteDone(t)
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

func TestPublishingATaskOfAComputerThatIsOffWaitsForIt(t *testing.T) {
	st, c, task, worker, pub := remoteDone(t)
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
