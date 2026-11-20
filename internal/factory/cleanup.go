package factory

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/17tayyy/kamar/internal/repo"
)

// Cleanup removes a task's worktree and its local branch, once its pull request is merged or closed: what it made
// lives on in the pull request and GitHub's branch.
func (f Factory) Cleanup(ctx context.Context, source, id string) error {
	dir := filepath.Join(f.Data, "worktrees", id)
	branch := "kamar/" + id
	if b, err := (repo.Worktree{Dir: dir}).CurrentBranch(ctx); err == nil {
		if of, ok := TaskOfBranch(b); ok && of == id {
			branch = b
		}
	}
	return f.removeWorktree(ctx, source, dir, branch)
}

func (f Factory) removeWorktree(ctx context.Context, source, dir, branch string) error {
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	clone := repo.Clone{Dir: repo.CloneDir(f.Data, source)}
	var err error
	repo.Locked(clone.Dir, func() {
		if err = clone.RemoveWorktree(ctx, repo.Worktree{Dir: dir, Branch: branch}); err == nil {
			_ = clone.DeleteBranch(ctx, branch)
		}
	})
	if err != nil {
		return os.RemoveAll(dir)
	}
	return nil
}
