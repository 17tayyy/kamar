package watch

import (
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/store"
)

func TestATaskThatNeedsAPersonIsDoneOnceItsPullRequestIsMerged(t *testing.T) {
	c := newConflictWorld(t)
	c.store.SetPR(c.taskID, 7, "https://github.com/acme/api/pull/7")
	if err := c.store.Hold(c.taskID, "look at it"); err != nil {
		t.Fatal(err)
	}
	if task := c.follow(t); task.State != store.NeedsHuman {
		t.Fatalf("with its pull request open the task is %s", task.State)
	}
	p, err := c.store.GetPull("acme/api", 7)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	p.Pull.State, p.Pull.Merged = "closed", &now
	if err := c.store.SavePull(p); err != nil {
		t.Fatal(err)
	}
	if task := c.follow(t); task.State != store.Done || task.Error != "" {
		t.Errorf("with its pull request merged the task is %s: %q", task.State, task.Error)
	}
}

func TestWhatTheUserAskedOfATaskAsItsPullRequestMergedStillWaits(t *testing.T) {
	c := newConflictWorld(t)
	c.store.SetPR(c.taskID, 7, "https://github.com/acme/api/pull/7")
	c.follow(t)
	p, err := c.store.GetPull("acme/api", 7)
	if err != nil {
		t.Fatal(err)
	}
	merged := time.Now().Add(-time.Hour)
	p.Pull.State, p.Pull.Merged = "closed", &merged
	if err := c.store.SavePull(p); err != nil {
		t.Fatal(err)
	}
	ends := func(by string) store.Task {
		t.Helper()
		if _, err := c.store.DB().Exec(`UPDATE tasks SET state = ?, error = 'the reviewer gave no verdict', finished_at = ? WHERE id = ?`,
			store.NeedsHuman, time.Now().UTC().Format(time.RFC3339), c.taskID); err != nil {
			t.Fatal(err)
		}
		if _, err := c.store.DB().Exec(`INSERT INTO task_replies (task, after, by, at, round) VALUES (?, ?, ?, ?, 2)`,
			c.taskID, store.Done, by, time.Now().UTC().Format(time.RFC3339)); err != nil {
			t.Fatal(err)
		}
		return c.follow(t)
	}
	if task := ends(store.ByKamar); task.State != store.Done {
		t.Errorf("a try of kamar's own after the merge left the task %s: %q", task.State, task.Error)
	}
	time.Sleep(1100 * time.Millisecond)
	if task := ends(store.ByUser); task.State != store.NeedsHuman || task.Error == "" {
		t.Errorf("what the user asked after the merge left the task %s: %q", task.State, task.Error)
	}
}
