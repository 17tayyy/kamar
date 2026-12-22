package factory

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/17tayyy/kamar/internal/repo"
)

// Cleanup removes a task's worktree and its local branch, once its pull request is merged or closed: what it made
// lives on in the pull request and GitHub's branch.
func (f Factory) Cleanup(ctx context.Context, source, id string) error {
	_ = os.RemoveAll(TaskBrainDir(f.Data, id))
	dropMCP(f.Data, id)
	return f.dropFolders(ctx, source, id, append(branchesOf(id), asideOf(id)+"*")...)
}

// branchesOf are the patterns of the local branches a task works on.
func branchesOf(id string) []string {
	return []string{"kamar/" + id, "kamar/" + id + "-*", PublicBranchOf(id, ""), publicPrefix + "*-" + branchToken(id)}
}

// asideOf starts the names of the local branches with what a task did on this computer that was never published, once it
// goes on here from what another computer published. They stay until the task is done with.
func asideOf(id string) string { return "kamar-aside/" + id + "/" }

// dropWorktree removes a task's worktree and its local branch from this computer, if it has them.
func (f Factory) dropWorktree(ctx context.Context, source, id string) error {
	return f.dropFolders(ctx, source, id, branchesOf(id)...)
}

// dropFolders removes the folders a task worked in on this computer, if it has them, and the local branches that match
// any of the patterns: without one, its branch stays.
func (f Factory) dropFolders(ctx context.Context, source, id string, branches ...string) error {
	err := errors.Join(f.dropReviewCopies(ctx, source, id),
		f.removeWorktree(ctx, source, filepath.Join(f.Data, "worktrees", id), branches...))
	// A worktree the task took ready is found by what kamar noted when it took it, whatever its branch or HEAD now.
	for _, dir := range takenBy(f.Data, id) {
		if rerr := f.removeWorktree(ctx, source, dir); rerr != nil {
			err = errors.Join(err, rerr)
			continue
		}
		_ = os.Remove(takenFile(f.Data, dir))
	}
	return err
}

// reviewCopyDir is where the reviewer of a task's round n works.
func (f Factory) reviewCopyDir(id string, n int) string {
	return filepath.Join(f.Data, "worktrees", fmt.Sprintf("review-%s-%d", id, n))
}

// dropReviewCopies removes the copies a task's reviews left on this computer, once what still works in them, the
// reviewer among it, is stopped: a review removes its own when it ends, so one is left only when kamar died meanwhile.
func (f Factory) dropReviewCopies(ctx context.Context, source, id string) error {
	prefix := "review-" + id + "-"
	entries, _ := os.ReadDir(filepath.Join(f.Data, "worktrees"))
	var err error
	for _, e := range entries {
		n, aerr := strconv.Atoi(strings.TrimPrefix(e.Name(), prefix))
		if aerr != nil || !strings.HasPrefix(e.Name(), prefix) {
			continue
		}
		dir := f.reviewCopyDir(id, n)
		if serr := stopCutRound(ctx, dir); serr != nil {
			err = errors.Join(err, serr)
			continue
		}
		err = errors.Join(err, f.removeWorktree(ctx, source, dir))
	}
	return err
}

// removeWorktree removes the worktree at dir, and those on the clone's branches that match any of the patterns, as a
// task's that started on a worktree kept ready, and those branches.
func (f Factory) removeWorktree(ctx context.Context, source, dir string, branches ...string) error {
	clone := repo.Clone{Dir: repo.CloneDir(f.Data, source)}
	_, statErr := os.Stat(dir)
	if _, err := os.Stat(clone.Dir); err != nil {
		if errors.Is(statErr, os.ErrNotExist) {
			return nil
		}
		return os.RemoveAll(dir)
	}
	var err error
	repo.Locked(clone.Dir, func() {
		var names []string
		if len(branches) > 0 {
			names, _ = clone.LocalBranches(ctx, branches...)
		}
		var dirs []string
		if statErr == nil {
			dirs = append(dirs, dir)
		}
		if all, lerr := clone.Worktrees(ctx); lerr == nil {
			for _, w := range all {
				if w.Branch != "" && slices.Contains(names, w.Branch) && w.Dir != dir {
					dirs = append(dirs, w.Dir)
				}
			}
		}
		if len(dirs) == 0 && len(names) == 0 {
			return
		}
		for _, d := range dirs {
			if rerr := clone.RemoveWorktree(ctx, repo.Worktree{Dir: d}); rerr != nil {
				err = errors.Join(err, os.RemoveAll(d))
			}
		}
		_ = clone.PruneWorktrees(ctx)
		for _, b := range names {
			_ = clone.DeleteBranch(ctx, b)
		}
	})
	return err
}
