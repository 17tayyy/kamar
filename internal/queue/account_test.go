package queue

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/store"
)

// TestTheLimitOfARoundInFlightIsThatOfTheAccountItRanWith: kamar's tasks run with ~/.claude-work, near its plan's
// limit, and the user moves them to ~/.claude while a round runs, which kamar hears at once. The round goes on with
// ~/.claude-work and hits its limit: that plan is full, not that of ~/.claude, which the queue goes on with.
func TestTheLimitOfARoundInFlightIsThatOfTheAccountItRanWith(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, d := range []string{".claude-work", ".claude"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude-work"))
	frees := time.Now().Add(2 * time.Hour).Truncate(time.Second)
	s, f := setup(t, limitedOnce(t, frees, "echo hi > done.txt"))
	tell := func(tasks string) {
		t.Helper()
		if err := s.SetMachineAccounts("", account.Accounts{Tasks: tasks, Known: []account.Known{
			{Folder: "~/.claude-work", Identity: account.Identity{SignedIn: true, Email: "work@example.com"}},
			{Folder: "~/.claude", Identity: account.Identity{SignedIn: true, Email: "me@example.com"}},
		}}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	tell("~/.claude-work")
	now := time.Now()
	window := func(used float64) agent.Window {
		return agent.Window{Utilization: used, ResetsAt: now.Add(3 * time.Hour), Status: "allowed"}
	}
	s.SetAccountUsage("work@example.com", agent.Usage{Status: "allowed", FiveHour: window(0.88), SevenDay: window(0.5)}, now)
	s.SetAccountUsage("me@example.com", agent.Usage{Status: "allowed", FiveHour: window(0.3), SevenDay: window(0.4)}, now)
	moved := false
	f.Runner.OnEvent = func(e agent.Event) {
		if e.Type == "system" && !moved {
			moved = true
			if _, err := account.UseForTasks(filepath.Join(home, ".claude")); err != nil {
				t.Error(err)
			}
			tell("~/.claude")
		}
	}
	task, _ := s.Add(store.Task{Source: source(t), Text: "Add done.txt"})
	if err := s.Start(task.ID); err != nil {
		t.Fatal(err)
	}
	waited := false
	f.WaitPlan = func(ctx context.Context, until time.Time) error {
		waited = true
		if u, _, err := s.AccountUsage("work@example.com"); err != nil || u.Status != "rejected" || u.FiveHour.Utilization != 1 {
			t.Errorf("the plan of the account the round ran with: %+v, %v", u, err)
		}
		if u, _, err := s.AccountUsage("me@example.com"); err != nil || u.Status != "allowed" || u.FiveHour.Utilization != 0.3 {
			t.Errorf("the account the tasks moved to took the limit of the other: %+v, %v", u, err)
		}
		if u, _, err := s.Usage(); err != nil || u.Status == "rejected" {
			t.Errorf("the plan of the tasks, which spend ~/.claude now, is full: %+v, %v", u, err)
		}
		w := &Worker{Exec: Exec{Store: s}, Pause: plan.Limits{FiveHour: 0.9}}
		if held, _ := w.paused(); !held.IsZero() {
			t.Errorf("the queue holds until %v for the limit of the account its tasks left", held)
		}
		return nil
	}
	r, err := Exec{Store: s, Factory: f}.Run(context.Background(), task, nil)
	if err != nil || !waited || !moved {
		t.Fatalf("report = %+v, err = %v, waited = %v, moved = %v", r, err, waited, moved)
	}
	if got := stateOf(t, s, task.ID); got.State != store.Done {
		t.Errorf("the task ended %s: %s", got.State, got.Error)
	}
	// What ran after the move, with ~/.claude, is that account's.
	if u, _, _ := s.AccountUsage("work@example.com"); u.Status != "rejected" {
		t.Errorf("the account the tasks left, once the task ended: %+v", u)
	}
	if u, _, _ := s.AccountUsage("me@example.com"); u.Status != "allowed" || u.FiveHour.Utilization != 0.2 {
		t.Errorf("the account the tasks moved to, once the task ended: %+v", u)
	}
}
