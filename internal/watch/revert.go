package watch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// The user undoes a pull request kamar merged by itself with another that reverts its merge commit, which kamar opens
// and never merges by itself: it waits for the user like anyone else's.

// Undone and Undoing are the prefixes of the flags RevertedBy and RevertOf.
const (
	Undone  = "reverted-by:"
	Undoing = "revert-of:"
)

// RevertedBy is the flag that keeps, by a pull request kamar merged by itself, the number of the one that undoes it.
func RevertedBy(name string, number int) string { return fmt.Sprintf("%s%s#%d", Undone, name, number) }

// RevertOf is the flag that keeps, by a pull request that undoes another, the number of the one it undoes.
func RevertOf(name string, number int) string { return fmt.Sprintf("%s%s#%d", Undoing, name, number) }

// ErrNotAlone refuses to undo a pull request kamar did not merge by itself: the user merged it, or it is not merged.
var ErrNotAlone = errors.New("kamar undoes only the pull requests it merged by itself")

// RevertConflict is a revert that conflicts with what came into the base since: the files, and nothing was opened.
type RevertConflict struct {
	Files []string
}

func (c *RevertConflict) Error() string {
	return "undoing it conflicts with what merged after it, in " + strings.Join(c.Files, ", ") + ": kamar opened nothing"
}

// UndoneBy is the pull request that undoes pull request number of repository name, when one does still: it is open,
// or merged. One the user closed without merging no longer counts, and the user may undo it again.
func UndoneBy(s *store.Store, name string, number int) (store.Pull, bool) {
	raw, _, _ := s.Flag(RevertedBy(name, number))
	n, err := strconv.Atoi(raw)
	if err != nil {
		return store.Pull{}, false
	}
	p, err := s.GetPull(name, n)
	return p, err == nil && (p.Pull.Open() || p.Pull.Merged != nil)
}

// MergedAloneBy says whether kamar merged a pull request by itself.
func MergedAloneBy(s *store.Store, p store.Pull) bool {
	if p.TaskID == "" || p.Pull.Merged == nil {
		return false
	}
	v, _, _ := s.Flag(MergedAlone + p.TaskID)
	return v == p.Repo+"#"+strconv.Itoa(p.Pull.Number)
}

// Revert undoes pull request number of repository name, which kamar merged by itself: it reverts its merge commit in
// kamar's clone, on a new branch from its base as it is now, pushes it and opens the pull request that undoes it, with
// the user's reason, if any. When it was undone already and that pull request is not closed, it is that one.
func (w *Watcher) Revert(ctx context.Context, name string, number int, reason string) (github.Opened, error) {
	w.undoing.Lock()
	defer w.undoing.Unlock()
	p, err := w.Store.GetPull(name, number)
	if err != nil {
		return github.Opened{}, fmt.Errorf("kamar does not follow that pull request: %w", err)
	}
	if !MergedAloneBy(w.Store, p) {
		return github.Opened{}, ErrNotAlone
	}
	if before, ok := UndoneBy(w.Store, name, number); ok {
		return github.Opened{Number: before.Pull.Number, URL: before.Pull.URL}, nil
	}
	if p.Pull.MergeCommit == "" {
		return github.Opened{}, fmt.Errorf("GitHub does not say which commit merged %s#%d", name, number)
	}
	r, gr, client, err := w.repoNamed(ctx, name)
	if err != nil {
		return github.Opened{}, err
	}
	public := factory.WritesPublic(r.Public, func() (bool, error) { return client.Public(ctx, gr) })

	branch, err := w.revertBranch(ctx, client, gr, number)
	if err != nil {
		return github.Opened{}, err
	}
	var head string
	dir := repo.CloneDir(w.Factory.Data, r.Source)
	repo.Locked(dir, func() {
		head, err = w.revertIn(ctx, r, gr, client.Token, dir, branch, p)
	})
	if err != nil {
		return github.Opened{}, err
	}

	pr := w.Factory.RevertPR(factory.Undone{Number: number, Title: p.Pull.Title, Task: p.TaskID, Reason: reason}, branch, p.Pull.Base, public)
	opened, err := client.OpenPR(ctx, gr, pr)
	if err != nil {
		return github.Opened{}, err
	}
	if err := w.Store.SetFlag(RevertOf(name, opened.Number), strconv.Itoa(number)); err != nil {
		return opened, err
	}
	if err := w.Store.SetFlag(RevertedBy(name, number), strconv.Itoa(opened.Number)); err != nil {
		return opened, err
	}
	now := w.clock().UTC()
	saved := store.Pull{Repo: name, Pull: github.Pull{Number: opened.Number, Title: pr.Title, Body: pr.Body, State: "open", Head: branch,
		HeadSHA: head, Base: p.Pull.Base, URL: opened.URL, Created: now, Updated: now}}
	if before, err := w.Store.GetPull(name, opened.Number); err == nil {
		saved = before
	}
	if err := w.Store.SavePull(saved); err != nil {
		return opened, err
	}
	w.say("%s#%d undoes %s#%d, as the user asked: it waits for them to merge it", name, opened.Number, name, number)
	return opened, nil
}

// repoNamed is the configured repository whose GitHub repository is name, with how to reach it.
func (w *Watcher) repoNamed(ctx context.Context, name string) (config.Repo, github.Repo, github.Client, error) {
	var errs []error
	for _, r := range w.Config.Get().Repos {
		gr, client, err := w.GitHub(ctx, r.Source)
		switch {
		case strings.EqualFold(gr.String(), name) && err != nil:
			return config.Repo{}, gr, client, fmt.Errorf("kamar cannot reach %s on GitHub: %w", name, err)
		case err == nil && strings.EqualFold(gr.String(), name):
			return r, gr, client, nil
		case err != nil && gr.Name == "":
			errs = append(errs, err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return config.Repo{}, github.Repo{}, github.Client{}, fmt.Errorf("%s is not one of kamar's repositories, or kamar cannot reach it on GitHub: %w", name, err)
	}
	return config.Repo{}, github.Repo{}, github.Client{}, fmt.Errorf("%s is not one of kamar's repositories", name)
}

// revertBranch is a branch GitHub does not have yet for undoing pull request number: revert-<number>, or with a
// count after it when that one is taken.
func (w *Watcher) revertBranch(ctx context.Context, client github.Client, gr github.Repo, number int) (string, error) {
	for k := 1; k <= 20; k++ {
		branch := fmt.Sprintf("revert-%d", number)
		if k > 1 {
			branch += fmt.Sprintf("-%d", k)
		}
		sha, err := client.BranchHead(ctx, gr, branch)
		if err != nil {
			return "", err
		}
		if sha == "" {
			return branch, nil
		}
	}
	return "", fmt.Errorf("%s has every revert-%d branch kamar would make: delete the old ones", gr, number)
}

// revertIn reverts p's merge commit in kamar's clone at dir, on branch from its base, and pushes the branch; it is the
// commit it pushed. It leaves neither the worktree nor the branch in the clone.
func (w *Watcher) revertIn(ctx context.Context, r config.Repo, gr github.Repo, token, dir, branch string, p store.Pull) (string, error) {
	clone, err := repo.Sync(ctx, r.Source, dir, token)
	if err != nil {
		return "", err
	}
	if !clone.Has(ctx, p.Pull.MergeCommit) {
		return "", fmt.Errorf("kamar's clone of %s does not have %s, the commit that merged #%d", gr, short(p.Pull.MergeCommit), p.Pull.Number)
	}
	if _, err := clone.Resolve(ctx, "origin/"+p.Pull.Base); err != nil {
		return "", fmt.Errorf("kamar's clone of %s has no branch %s, the base of #%d", gr, p.Pull.Base, p.Pull.Number)
	}
	if mine, _ := clone.LocalBranches(ctx, branch); len(mine) > 0 {
		if err := clone.DeleteBranch(ctx, branch); err != nil {
			return "", err
		}
	}
	at := filepath.Join(w.Factory.Data, "reverts", fmt.Sprintf("%s-%d-%d", repo.Name(r.Source), p.Pull.Number, time.Now().UnixNano()))
	wt, conflicts, err := clone.Revert(ctx, at, branch, p.Pull.Base, p.Pull.MergeCommit, w.Factory.Identity)
	defer func() {
		_ = clone.RemoveWorktree(context.WithoutCancel(ctx), repo.Worktree{Dir: at})
		_ = os.RemoveAll(at)
		_ = clone.DeleteBranch(context.WithoutCancel(ctx), branch)
	}()
	if err != nil {
		return "", err
	}
	if len(conflicts) > 0 {
		return "", &RevertConflict{Files: conflicts}
	}
	head, err := wt.Head(ctx)
	if err != nil {
		return "", err
	}
	if err := wt.Push(ctx, w.fetchURL(gr), token); err != nil {
		return "", err
	}
	return head, nil
}
