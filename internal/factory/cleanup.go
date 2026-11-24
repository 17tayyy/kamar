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
	_ = os.RemoveAll(TaskBrainDir(f.Data, id))
	return f.removeWorktree(ctx, source, filepath.Join(f.Data, "worktrees", id), "kamar/"+id, "kamar/"+id+"-*",
		PublicBranchOf(id, ""), publicPrefix+"*-"+branchToken(id))
}

// removeWorktree removes the worktree at dir and the clone's branches that match any of the patterns.
func (f Factory) removeWorktree(ctx context.Context, source, dir string, branches ...string) error {
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	clone := repo.Clone{Dir: repo.CloneDir(f.Data, source)}
	var err error
	repo.Locked(clone.Dir, func() {
		if err = clone.RemoveWorktree(ctx, repo.Worktree{Dir: dir}); err == nil {
			names, _ := clone.LocalBranches(ctx, branches...)
			for _, b := range names {
				_ = clone.DeleteBranch(ctx, b)
			}
		}
	})
	if err != nil {
		return os.RemoveAll(dir)
	}
	return nil
}
