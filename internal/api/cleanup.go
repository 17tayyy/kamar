package api

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"

	"github.com/17tayyy/kamar/internal/store"
)

// Worktrees removes a task's worktree and branch on kamar's server: the factory.
type Worktrees interface {
	Cleanup(ctx context.Context, source, id string) error
}

// PullClosed cleans up after a pull request of kamar's that got merged or closed: the task's worktree and branch go,
// on the server or, when it next asks for work, on the computer that ran it.
func (s *Server) PullClosed(ctx context.Context, task string) {
	t, err := s.Store.Glance(task)
	if task == "" || err != nil {
		return
	}
	// What the task left on this server before the user moved it to another computer goes too.
	moved := func() {
		if ids, err := s.Store.TakeLeftovers(store.ServerMachine); err == nil && s.Worktrees != nil {
			for _, id := range ids {
				if left, err := s.Store.Glance(id); err == nil {
					if err := s.Worktrees.Cleanup(ctx, left.Source, left.ID); err != nil {
						log.Printf("task %s: removing the worktree it left here: %v", left.ID, err)
					}
				}
			}
		}
	}
	if t.Machine != "" {
		_ = s.Store.WantCleanup(t.ID)
		moved()
		return
	}
	if s.Worktrees == nil {
		return
	}
	if err := s.Worktrees.Cleanup(ctx, t.Source, t.ID); err != nil {
		log.Printf("task %s: removing its worktree: %v", t.ID, err)
		return
	}
	_ = s.Store.CleanedUp(t.ID)
}

// pullOf finds a pull request kamar follows by owner/name#number.
func (s *Server) pullOf(ref string) (store.Pull, error) {
	name, n, ok := strings.Cut(ref, "#")
	number, err := strconv.Atoi(n)
	if !ok || err != nil {
		return store.Pull{}, fmt.Errorf("say the pull request as owner/name#number, not %q", ref)
	}
	pulls, err := s.Store.Pulls(name, false, 5000)
	if err != nil {
		return store.Pull{}, err
	}
	for _, p := range pulls {
		if p.Pull.Number == number {
			return p, nil
		}
	}
	return store.Pull{}, fmt.Errorf("kamar does not follow %s", ref)
}
