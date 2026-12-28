package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/network"
	"github.com/17tayyy/kamar/internal/repo"
)

// Left is what the worktree of a conversation holds that is only there: Files changed and not committed, and Commits
// that no other branch has, here or in origin, of the conversation's own branch or of where the worktree is now, which
// is the Branch Claude moved it to, or none. Error is why kamar could not tell, or take it away.
type Left struct {
	Dir     string `json:"dir,omitempty"`
	Branch  string `json:"branch,omitempty"`
	Files   int    `json:"files,omitempty"`
	Commits int    `json:"commits,omitempty"`
	Error   string `json:"error,omitempty"`
}

// Any says the worktree holds something that would go with it, or may.
func (l Left) Any() bool { return l.Files > 0 || l.Commits > 0 || l.Error != "" }

// String says what it holds, for a notice.
func (l Left) String() string {
	if l.Error != "" {
		return fmt.Sprintf("Its worktree stays in %s, as kamar could not take it away: %s", l.Dir, l.Error)
	}
	var parts []string
	for _, p := range []struct {
		n   int
		one string
		all string
	}{{l.Files, "a file changed and not committed", "files changed and not committed"}, {l.Commits, "a commit", "commits"}} {
		switch {
		case p.n == 1:
			parts = append(parts, p.one)
		case p.n > 1:
			parts = append(parts, fmt.Sprintf("%d %s", p.n, p.all))
		}
	}
	on := "on no branch"
	if l.Branch != "" {
		on = "on the branch " + l.Branch
	}
	return fmt.Sprintf("Its worktree stays in %s, %s: it holds %s that nothing else has.", l.Dir, on, strings.Join(parts, " and "))
}

// worktreeLine is the type of the line of kamar's own among those of a conversation that says what its worktree holds.
const worktreeLine = "kamar_worktree"

// tidiedLine is the type of the line of kamar's own that says Tidy is over, whatever it did.
const tidiedLine = "kamar_tidied"

// accountLine is the type of the line of kamar's own that says, as the conversation starts, the folder of the Claude
// Code configuration it runs with, empty for Claude Code's own.
const accountLine = "kamar_account"

// ErrNoBranch marks a base branch the repository does not have.
var ErrNoBranch = errors.New("no such branch")

// Branch is the branch of the worktree of the conversation id.
func Branch(id string) string { return "kamar/chat-" + id }

func worktreeDir(data, id string) string { return filepath.Join(data, "chats", id) }

func isWorktree(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

// isFolder says the repository at source is a folder on this computer.
func isFolder(source string) bool {
	if !filepath.IsAbs(source) {
		return false
	}
	info, err := os.Stat(source)
	return err == nil && info.IsDir()
}

// sourceDir is the folder here of the repository at source: itself, when it is a folder, or kamar's clone of it.
func sourceDir(data, source string) string {
	if isFolder(source) {
		return source
	}
	return repo.CloneDir(data, source)
}

// Dir is the folder the conversation id runs in on this computer: the home folder when spec names no repository; the
// repository itself when it is a folder here and spec asks for no worktree; or else a worktree of its own, on the
// branch kamar/chat-<id> from the tip of spec's base, made the first time and kept for it to go on in. The worktree
// is of the repository itself when it is a folder here, or else of kamar's clone, which the tasks share and no
// conversation works in.
func Dir(data, id string, spec Spec) (string, error) {
	if spec.Repo == "" {
		return os.UserHomeDir()
	}
	folder := isFolder(spec.Repo)
	if folder && !spec.Worktree {
		return spec.Repo, nil
	}
	dir := worktreeDir(data, id)
	if isWorktree(dir) {
		return dir, nil
	}
	from := spec.Repo
	if !folder {
		from = repo.CloneDir(data, spec.Repo)
	}
	var err error
	repo.Locked(from, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		c := repo.Clone{Dir: from, Source: spec.Repo}
		if !folder {
			if c, err = repo.Sync(ctx, spec.Repo, from, spec.GitHub); err != nil {
				return
			}
		}
		if err = os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
			return
		}
		if branches, berr := c.LocalBranches(ctx, Branch(id)); berr == nil && len(branches) > 0 {
			// Its worktree went, but not its branch, which may hold what it committed: it goes on from there.
			// git still knows the worktree that went, and adds none at its folder until it forgets it.
			if err = git(ctx, from, "worktree", "prune"); err != nil {
				return
			}
			err = git(ctx, from, "worktree", "add", "--quiet", dir, Branch(id))
			return
		}
		var start string
		if start, err = startOf(ctx, c, spec.Base, folder); err != nil {
			return
		}
		err = git(ctx, from, "worktree", "add", "--quiet", "--no-track", "-b", Branch(id), dir, start)
	})
	if err != nil {
		return "", err
	}
	return dir, nil
}

// startOf is the commit a conversation's worktree starts from: the tip of base, or of the default branch, in origin.
// In a folder of the user's, what they committed to their own branch and origin never had comes too, and a fetch that
// fails, as with no network, leaves what the folder knows of origin.
func startOf(ctx context.Context, c repo.Clone, base string, folder bool) (string, error) {
	if base == "" {
		if folder {
			base = repo.DefaultBranchOf(ctx, c.Dir)
		} else {
			var err error
			if base, err = c.DefaultBranch(ctx); err != nil {
				return "", err
			}
		}
	}
	origin, local := "refs/remotes/origin/"+base, "refs/heads/"+base
	if folder {
		fetch(ctx, c.Dir, base)
	}
	switch hasOrigin, hasLocal := c.Has(ctx, origin), folder && c.Has(ctx, local); {
	case hasOrigin && (!hasLocal || wasOrigins(ctx, c.Dir, local, origin)):
		return origin, nil
	case hasLocal:
		return local, nil
	}
	return "", fmt.Errorf("%w: %s has no branch called %s", ErrNoBranch, repo.Name(c.Source), base)
}

// wasOrigins says the branch local has nothing of its own: origin has all of it, or had it before somebody rewrote the
// branch there, as the log of what dir knew of origin tells.
func wasOrigins(ctx context.Context, dir, local, origin string) bool {
	if git(ctx, dir, "merge-base", "--is-ancestor", local, origin) == nil {
		return true
	}
	left, err := gitOut(ctx, dir, "merge-base", "--fork-point", origin, local)
	if err != nil {
		return false
	}
	tip, err := gitOut(ctx, dir, "rev-parse", local)
	return err == nil && left == tip
}

// fetch brings branch from origin, also when it was rewritten there.
func fetch(ctx context.Context, dir, branch string) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	network.Retry(ctx, func() bool {
		cmd := exec.CommandContext(ctx, "git", "fetch", "--quiet", "origin", "+refs/heads/"+branch+":refs/remotes/origin/"+branch)
		cmd.Dir, cmd.WaitDelay = dir, time.Second
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
		out, err := cmd.CombinedOutput()
		return err != nil && network.FailedGit(string(out))
	})
}

// changes are the files of the worktree at dir that are not as committed, one a line, whatever the user's git is set to
// show: a new folder's, one by one, and those of a submodule too.
func changes(ctx context.Context, dir string) (string, error) {
	return gitOut(ctx, dir, "status", "--porcelain", "--untracked-files=all", "--ignore-submodules=none")
}

// held is what the worktree of the conversation id on the repository at source holds, and the repository it is of;
// false when it has no worktree here.
func held(ctx context.Context, data, id, source string) (l Left, from string, ok bool, err error) {
	l = Left{Dir: worktreeDir(data, id), Branch: Branch(id)}
	if source == "" || !isWorktree(l.Dir) {
		return l, "", false, nil
	}
	from = sourceDir(data, source)
	out, err := changes(ctx, l.Dir)
	if err != nil {
		return l, from, true, err
	}
	if out != "" {
		l.Files = strings.Count(out, "\n") + 1
	}
	if l.Branch, err = gitOut(ctx, l.Dir, "branch", "--show-current"); err != nil {
		return l, from, true, err
	}
	own := []string{Branch(id)}
	if l.Branch != "" && l.Branch != own[0] {
		own = append(own, l.Branch)
	}
	l.Commits, err = ahead(ctx, l.Dir, true, own...)
	return l, from, true, err
}

// heldAlone is held while nothing else of kamar's changes the repository: git fails to read its branches when one goes
// meanwhile, as another conversation's does with its worktree.
func heldAlone(data, id, source string) (l Left, ok bool, err error) {
	look := func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		l, _, ok, err = held(ctx, data, id, source)
	}
	if source == "" {
		look()
	} else {
		repo.Locked(sourceDir(data, source), look)
	}
	return l, ok, err
}

// ahead is how many commits the branches given have, those that are there, that no other branch has, in the repository
// at dir or in origin; with head, those of where dir is now too, which may be on no branch.
func ahead(ctx context.Context, dir string, head bool, branches ...string) (int, error) {
	args := []string{"rev-list", "--count"}
	if head {
		args = append(args, "HEAD")
	}
	var others []string
	for _, b := range branches {
		if (repo.Clone{Dir: dir}).Has(ctx, "refs/heads/"+b) {
			args = append(args, "refs/heads/"+b)
		}
		others = append(others, "--exclude="+b)
	}
	out, err := gitOut(ctx, dir, append(append(append(args, "--not"), others...), "--branches", "--remotes")...)
	if err != nil {
		return 0, err
	}
	var n int
	_, err = fmt.Sscan(out, &n)
	return n, err
}

// Tidy takes away the worktree of the conversation id, which was archived, and its branch, when they hold nothing that
// is only there, ending its Claude Code first; otherwise both stay, and so does its Claude Code. What they hold is said
// on OnLine, as a line of the conversation's, and so is that Tidy is over, always: what is written to a conversation
// while it ends is refused. One in a turn, also one that starts while it looks, or with no worktree here, it leaves as
// it is.
func (h *Host) Tidy(id, source string) {
	defer h.holdFolder(id)()
	defer func() {
		if h.OnLine != nil {
			h.OnLine(id, []byte(`{"type":"`+tidiedLine+`"}`))
		}
	}()
	if h.InTurn(id) {
		return
	}
	l, ok, err := heldAlone(h.Data, id, source)
	if !ok {
		// Its folder may have gone and not its branch, when kamar stopped in between.
		_ = removeWorktree(h.Data, id, source)
		return
	}
	if err == nil && !l.Any() {
		if !h.closeQuiet(id) {
			return
		}
		if l, _, err = heldAlone(h.Data, id, source); err == nil && !l.Any() {
			err = removeWorktree(h.Data, id, source)
		}
	}
	if err != nil {
		l.Error = err.Error()
	}
	if line, err := json.Marshal(map[string]any{"type": worktreeLine, "worktree": l}); err == nil && h.OnLine != nil {
		h.OnLine(id, line)
	}
}

// Remove takes away the worktree Dir made for the conversation id on the repository at source, and its branch, once
// the conversation is closed: the worktree only when it holds no change left uncommitted, nor commits on no branch, and
// the branch only when it holds no commit another lacks, so that nothing of the user's goes. A repository that is a folder here, and the home
// folder, it leaves as they are. The files the user attached go always.
func Remove(data, id, source string) error {
	if err := os.RemoveAll(FilesDir(data, id)); err != nil {
		return err
	}
	return removeWorktree(data, id, source)
}

func removeWorktree(data, id, source string) error {
	if source == "" {
		return nil
	}
	dir, from := worktreeDir(data, id), source
	if isFolder(source) {
		if !isWorktree(dir) && !(repo.Clone{Dir: source}).Has(context.Background(), "refs/heads/"+Branch(id)) {
			return nil
		}
	} else if from = repo.CloneDir(data, source); !isWorktree(from) {
		return nil
	}
	var err error
	repo.Locked(from, func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if isWorktree(dir) {
			var out string
			if out, err = changes(ctx, dir); err != nil || out != "" {
				return
			}
			var loose int
			if loose, err = ahead(ctx, dir, true); err != nil || loose > 0 {
				return
			}
			if err = (repo.Clone{Dir: from}).RemoveWorktree(ctx, repo.Worktree{Dir: dir}); err != nil {
				return
			}
		} else if err = git(ctx, from, "worktree", "prune"); err != nil {
			return
		}
		c := repo.Clone{Dir: from}
		if branches, berr := c.LocalBranches(ctx, Branch(id)); berr != nil || len(branches) == 0 {
			return
		}
		var n int
		if n, err = ahead(ctx, from, false, Branch(id)); err != nil || n > 0 {
			return
		}
		err = c.DeleteBranch(ctx, Branch(id))
	})
	return err
}
