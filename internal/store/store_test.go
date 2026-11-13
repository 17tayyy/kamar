package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/gates"
)

func open(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data", "kamar.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, path
}

func TestTasksGoThroughTheQueueInOrder(t *testing.T) {
	s, _ := open(t)
	first, err := s.Add(Task{Source: "/code/api", Text: "Fix the pager", Gates: []gates.Gate{{Name: "test", Command: "go test ./..."}}, WantsPR: true})
	if err != nil {
		t.Fatal(err)
	}
	second, _ := s.Add(Task{Source: "/code/web", Text: "Fix the header"})
	if len(first.ID) != 8 || first.State != Queued || first.ID == second.ID {
		t.Fatalf("Add = %+v", first)
	}
	got, ok, err := s.Claim()
	if err != nil || !ok || got.ID != first.ID || got.State != Running || got.Started.IsZero() || !got.WantsPR || got.Gates[0].Command != "go test ./..." {
		t.Fatalf("Claim = %+v, %v, %v", got, ok, err)
	}
	if again, _ := s.Get(first.ID); again.State != Running {
		t.Errorf("a claimed task is %s", again.State)
	}
	if got, _, _ := s.Claim(); got.ID != second.ID {
		t.Errorf("the second claim took %s", got.ID)
	}
	if _, ok, err := s.Claim(); ok || err != nil {
		t.Errorf("an empty queue gave a task: %v %v", ok, err)
	}

	report := json.RawMessage(`{"ID":"x","Commits":["fix"]}`)
	if err := s.Finish(first.ID, Done, report, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPR(first.ID, 7, "https://github.com/acme/api/pull/7"); err != nil {
		t.Fatal(err)
	}
	done, err := s.Get(first.ID[:5])
	if err != nil || done.State != Done || string(done.Report) != string(report) || done.PRNumber != 7 || done.Finished.IsZero() {
		t.Errorf("Get by a prefix = %+v, %v", done, err)
	}
	if list, _ := s.List(10); len(list) != 2 || list[0].ID != second.ID {
		t.Errorf("List = %+v", list)
	}
}

func TestATaskIsCancelledOnlyWhileQueued(t *testing.T) {
	s, _ := open(t)
	queued, _ := s.Add(Task{Source: "a", Text: "x"})
	if ok, err := s.Cancel(queued.ID); !ok || err != nil {
		t.Fatalf("Cancel = %v, %v", ok, err)
	}
	if got, _ := s.Get(queued.ID); got.State != Cancelled {
		t.Errorf("state = %s", got.State)
	}
	if _, ok, _ := s.Claim(); ok {
		t.Error("a cancelled task was claimed")
	}
	running, _ := s.Add(Task{Source: "a", Text: "y"})
	if err := s.Start(running.ID); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.Cancel(running.ID); ok {
		t.Error("a running task was cancelled from the store")
	}
	if err := s.Start(running.ID); err == nil {
		t.Error("a running task was started twice")
	}
}

func TestOnlyTasksOfAGoneProcessAreAbandoned(t *testing.T) {
	s, _ := open(t)
	a, _ := s.Add(Task{Source: "a", Text: "x"})
	s.Add(Task{Source: "a", Text: "y"})
	s.Claim()
	if n, err := s.Abandon("kamar stopped", func(int) bool { return true }); n != 0 || err != nil {
		t.Errorf("a task of a live process was abandoned: %d, %v", n, err)
	}
	var asked int
	if n, err := s.Abandon("kamar stopped", func(pid int) bool { asked = pid; return false }); n != 1 || err != nil {
		t.Errorf("Abandon = %d, %v", n, err)
	}
	if asked != os.Getpid() {
		t.Errorf("the task was claimed by %d, not this process", asked)
	}
	if got, _ := s.Get(a.ID); got.State != Failed || got.Error != "kamar stopped" {
		t.Errorf("an abandoned task: %+v", got)
	}
}

func TestATaskKnowsItsIssue(t *testing.T) {
	s, _ := open(t)
	if _, ok, err := s.ForIssue("ENG-1"); ok || err != nil {
		t.Errorf("an issue without tasks: %v %v", ok, err)
	}
	first, _ := s.Add(Task{Issue: "ENG-1", Source: "a", Text: "x"})
	s.Add(Task{Source: "a", Text: "y"})
	got, ok, err := s.ForIssue("ENG-1")
	if err != nil || !ok || got.ID != first.ID || got.Issue != "ENG-1" {
		t.Errorf("ForIssue = %+v, %v, %v", got, ok, err)
	}
}

func TestADatabaseOfTheFirstVersionIsMigrated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kamar.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrateTo(db, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO tasks (id, source, text, state, created_at) VALUES ('old1', 'a', 'x', 'done', '2026-11-13T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got, err := s.Get("old1"); err != nil || got.Issue != "" || got.State != Done {
		t.Errorf("an old task after the migration: %+v, %v", got, err)
	}
}

func TestGetSaysWhatIsWrong(t *testing.T) {
	s, _ := open(t)
	s.Add(Task{Source: "a", Text: "x"})
	if _, err := s.Get("zz"); !errors.Is(err, ErrNotFound) {
		t.Errorf("an unknown id: %v", err)
	}
	if _, err := s.Get(""); !errors.Is(err, ErrNotFound) {
		t.Errorf("an empty id: %v", err)
	}
	if _, err := s.Get("%"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a wildcard: %v", err)
	}
}

func TestUsageIsTheLatestKnown(t *testing.T) {
	s, _ := open(t)
	if u, at, err := s.Usage(); err != nil || !at.IsZero() || u.Status != "" {
		t.Errorf("before any run: %+v %v %v", u, at, err)
	}
	reset := time.Unix(1794618000, 0)
	if err := s.SetUsage(agent.Usage{Status: "allowed", SevenDay: agent.Window{Utilization: 0.58, ResetsAt: reset}}); err != nil {
		t.Fatal(err)
	}
	u, at, err := s.Usage()
	if err != nil || u.SevenDay.Utilization != 0.58 || !u.SevenDay.ResetsAt.Equal(reset) || at.IsZero() {
		t.Errorf("Usage = %+v %v %v", u, at, err)
	}
}
