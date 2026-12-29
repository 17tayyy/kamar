package watch

import (
	"context"
	"testing"

	"github.com/17tayyy/kamar/internal/factory"
)

func TestTheServerChecksNoPullRequestUntilItsDiskHasRoom(t *testing.T) {
	m := newMovedWorld(t)
	m.rename(t, 9, "IsWithinQuota", "AITakesNewConversations")
	none, ran := true, 0
	m.watcher.NoRoom = func() bool { return none }
	m.watcher.checkMerge = func(ctx context.Context, c factory.MergeCheck) (factory.MergeChecked, error) {
		ran++
		return m.watcher.Factory.CheckMerged(ctx, c)
	}
	for range 3 {
		m.follow(t)
	}
	if pending, _, _ := m.store.Flag(BasePending("acme/api", 7)); ran != 0 || pending == "" {
		t.Fatalf("with no room it ran %d checks, and #7 waits for its own: %q", ran, pending)
	}
	if as, err := m.store.Alerts(); err != nil || len(as) != 0 {
		t.Errorf("waiting for room counts as a failure: %+v, %v", as, err)
	}
	none = false
	m.follow(t)
	if ran != 1 {
		t.Errorf("with room again it ran %d checks", ran)
	}
}
