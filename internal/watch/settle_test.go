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
