package factory

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"

	"github.com/17tayyy/kamar/internal/proc"
	"github.com/17tayyy/kamar/internal/repo"
)

// Cleanup removes a task's worktree and its local branch, once its pull request is merged or closed: what it made
// lives on in the pull request and GitHub's branch.
func (f Factory) Cleanup(ctx context.Context, source, id string) error {
	_ = os.RemoveAll(TaskBrainDir(f.Data, id))
	_ = os.RemoveAll(CapturesDir(f.Data, id))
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
	branches = append(slices.Clone(branches), subtreeBranches(f.reviewCopyDir(id, 0))+"*")
	err := errors.Join(f.dropReviewCopies(ctx, id),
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

// reviewCopyDir is where the reviewer of a task's round n works, named after the process that runs it too: see
// SweepReviews.
func (f Factory) reviewCopyDir(id string, n int) string {
	return filepath.Join(f.Data, "worktrees", fmt.Sprintf("review-%s-%d-%d", id, n, os.Getpid()))
}

// reviewCopyName reads the task and the process in the name of a review's copy, or of what its subagents worked in.
var reviewCopyName = regexp.MustCompile(`^review-(.+)-\d+-(\d+)(?:\.agents)?$`)

// SweepReviews ends the reviews a process no longer running left, as a kamar killed while they ran: their reviewers, who
// would go on working for nobody, and their copies. It is for when kamar starts, since a task cut in its first review
// has nothing to go on with, and so may never go on nor be cleaned up.
func (f Factory) SweepReviews(ctx context.Context) error {
	return f.endReviews(ctx, func(_ string, pid int) bool { return pid != os.Getpid() && !proc.Alive(pid) })
}

// dropReviewCopies ends the reviews of a task left on this computer, whatever process ran them.
func (f Factory) dropReviewCopies(ctx context.Context, id string) error {
	return f.endReviews(ctx, func(of string, _ int) bool { return of == id })
}

// endReviews stops what works in the copies of the reviews that left says, the reviewer among it, and removes them. A
// review does so itself when it ends, so one is left only when kamar died meanwhile. The clone forgets them the next
// time it is pruned.
func (f Factory) endReviews(ctx context.Context, left func(id string, pid int) bool) error {
	entries, _ := os.ReadDir(filepath.Join(f.Data, "worktrees"))
	var err error
	for _, e := range entries {
		m := reviewCopyName.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		if pid, perr := strconv.Atoi(m[2]); perr != nil || !left(m[1], pid) {
			continue
		}
		dir := filepath.Join(f.Data, "worktrees", e.Name())
		if serr := stopCutRound(ctx, dir); serr != nil {
			err = errors.Join(err, serr)
			continue
		}
		err = errors.Join(err, os.RemoveAll(dir))
	}
	return err
}

// removeWorktree removes the worktree at dir with those of its subagents, those on the clone's branches that match any
// of the patterns, as a task's that started on a worktree kept ready, and those branches.
func (f Factory) removeWorktree(ctx context.Context, source, dir string, branches ...string) error {
	clone := repo.Clone{Dir: repo.CloneDir(f.Data, source)}
	_, statErr := os.Stat(dir)
	subtrees, _ := os.ReadDir(subtreesDir(dir))
	if _, err := os.Stat(clone.Dir); err != nil {
		return errors.Join(os.RemoveAll(dir), os.RemoveAll(subtreesDir(dir)))
	}
	var err error
	repo.Locked(clone.Dir, func() {
		names, _ := clone.LocalBranches(ctx, append(slices.Clone(branches), subtreeBranches(dir)+"*")...)
		_ = os.Remove(subtreesDir(dir)) // Only an empty one.
		var dirs []string
		if statErr == nil {
			dirs = append(dirs, dir)
		}
		// By its folder too: a subagent may have left its worktree on another branch.
		for _, e := range subtrees {
			dirs = append(dirs, filepath.Join(subtreesDir(dir), e.Name()))
		}
		if all, lerr := clone.Worktrees(ctx); lerr == nil {
			for _, w := range all {
				if w.Branch != "" && slices.Contains(names, w.Branch) && !slices.Contains(dirs, w.Dir) {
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
		err = errors.Join(err, os.RemoveAll(subtreesDir(dir)))
		_ = clone.PruneWorktrees(ctx)
		for _, b := range names {
			_ = clone.DeleteBranch(ctx, b)
		}
	})
	return err
}
