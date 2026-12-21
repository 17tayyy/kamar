package queue

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// liveRecord keeps the live changes a run sends, and fails the next sends while down.
type liveRecord struct {
	Record
	mu   sync.Mutex
	sent []LiveChanges
	// looked counts the sends that only said the changes are the same.
	looked int
	down   bool
}

func (r *liveRecord) LiveChanges(_ string, data json.RawMessage) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.down {
		return os.ErrDeadlineExceeded
	}
	if data == nil {
		r.looked++
		return nil
	}
	var c LiveChanges
	if err := json.Unmarshal(data, &c); err != nil {
		return err
	}
	r.sent = append(r.sent, c)
	return nil
}

func (r *liveRecord) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.sent)
}

func TestTheLiveChangesGoOnlyWhenTheyChanged(t *testing.T) {
	ctx := context.Background()
	dir := source(t)
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("switch", "--quiet", "-c", "work")
	rec := &liveRecord{}
	l := &live{record: rec, id: "t1", every: time.Hour, limit: 1 << 20, secrets: map[string]string{"TOKEN": "sekrit-value"}}

	l.send(ctx)
	if rec.count() != 0 {
		t.Fatal("it sent before the task had a worktree")
	}
	l.at(repo.Worktree{Dir: dir, Base: "main"})
	l.send(ctx)
	l.send(ctx)
	if rec.count() != 1 || len(rec.sent[0].Files) != 0 || rec.looked != 1 {
		t.Fatalf("a worktree that changes nothing was sent %d times, and said the same %d: %+v", rec.count(), rec.looked, rec.sent)
	}

	path := filepath.Join(dir, "new.go")
	if err := os.WriteFile(path, []byte("package x // sekrit-value\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	l.send(ctx)
	if rec.count() != 2 {
		t.Fatalf("a new file was not sent: %d sends", rec.count())
	}
	got := rec.sent[1]
	if len(got.Files) != 1 || got.Files[0].Path != "new.go" || got.Files[0].Status != "added" || got.At.IsZero() {
		t.Fatalf("sent %+v", got)
	}
	if strings.Contains(got.Files[0].Patch, "sekrit-value") || !strings.Contains(got.Files[0].Patch, "[secret TOKEN]") {
		t.Errorf("the diff shows a secret: %q", got.Files[0].Patch)
	}

	later := time.Now().Add(time.Minute)
	os.Chtimes(path, later, later)
	l.send(ctx)
	if rec.count() != 2 || rec.looked != 2 {
		t.Errorf("a file written again with the same text was sent again: %d sends, %d said the same", rec.count(), rec.looked)
	}

	rec.down = true
	os.WriteFile(path, []byte("package x\n"), 0o644)
	l.send(ctx)
	rec.down = false
	l.send(ctx)
	if rec.count() != 3 || !strings.Contains(rec.sent[2].Files[0].Patch, "+package x") {
		t.Errorf("what did not reach the server was not sent again: %d sends", rec.count())
	}
}

func TestTheLiveChangesHideTheKeyOfTheAccount(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Cleanup(func() { account.UsePaid(nil) })
	if err := account.UsePaid([]account.Paid{{Folder: "~/.claude-api", Kind: account.APIKey, Secrets: map[string]string{account.AnthropicKey: "sk-ant-live"}}}); err != nil {
		t.Fatal(err)
	}
	s, f := setup(t, "echo 'key = sk-ant-live' > live.txt\nsleep 1")
	task, _ := s.Add(store.Task{Source: source(t), Text: "Add a file"})
	s.Start(task.ID)
	task, _ = s.Get(task.ID)
	rec := &liveRecord{Record: s}
	e := Exec{Store: s, Record: rec, Factory: f, Live: func() (time.Duration, int) { return 100 * time.Millisecond, 1 << 20 }}
	if _, err := e.Run(context.Background(), task, nil); err != nil {
		t.Fatal(err)
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	raw, _ := json.Marshal(rec.sent)
	if strings.Contains(string(raw), "sk-ant-live") || !strings.Contains(string(raw), "[secret ANTHROPIC_API_KEY of the Claude account]") {
		t.Errorf("the live changes sent: %s", raw)
	}
}

func TestARunningTaskSendsWhatItsWorktreeChangesAsItWorks(t *testing.T) {
	s, f := setup(t, "echo 'package x' > live.go\nsleep 1")
	src := source(t)
	task, _ := s.Add(store.Task{Source: src, Text: "Add a file"})
	s.Start(task.ID)
	task, _ = s.Get(task.ID)
	rec := &liveRecord{Record: s}
	e := Exec{Store: s, Record: rec, Factory: f, Live: func() (time.Duration, int) { return 100 * time.Millisecond, 1 << 20 }}
	if _, err := e.Run(context.Background(), task, nil); err != nil {
		t.Fatal(err)
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	seen := false
	for _, c := range rec.sent {
		for _, f := range c.Files {
			seen = seen || f.Path == "live.go"
		}
	}
	if !seen {
		t.Errorf("the new file was not among the live changes sent: %+v", rec.sent)
	}
}

func TestWithoutLiveChangesNothingIsSent(t *testing.T) {
	rec := &liveRecord{}
	l := startLive(context.Background(), rec, "t1", 0, 1<<20, nil)
	l.at(repo.Worktree{Dir: t.TempDir(), Base: "main"})
	l.stop()
	if rec.count() != 0 {
		t.Error("it sent")
	}
}
