// Package repo keeps kamar's own clone of each repository and the worktrees its agents work in, apart from the
// user's checkout. A clone cannot push: kamar pushes with an explicit URL, so an agent never can.
package repo

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/network"
	"github.com/17tayyy/kamar/internal/proc"
)

// Clone is kamar's copy of a repository.
type Clone struct {
	Dir    string
	Source string
}

const noPush = "DISABLED"

// Sync clones source into dir the first time and fetches it every other, and keeps the clone unable to push. A
// repository on GitHub is read with token, given to git through the environment, never kept in the clone nor within
// reach of its configuration.
func Sync(ctx context.Context, source, dir, token string) (Clone, error) {
	c := Clone{Dir: dir, Source: source}
	env := append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	auth := []string{}
	private := token != "" && strings.HasPrefix(source, config.GitHubNow().Web+"/")
	if private {
		var given []string
		auth, given = tokenFor(source, token)
		env = append(ownEnv(), given...)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
			return c, err
		}
		if err := reach(ctx, "", env, append(auth, "clone", "--quiet", "--no-local", source, dir)...); err != nil {
			return c, err
		}
	} else if err != nil {
		return c, err
	} else if private {
		if err := fetchAway(ctx, dir, source, token, []string{"--prune"}, "+refs/heads/*:refs/remotes/origin/*"); err != nil {
			return c, err
		}
	} else if err := reach(ctx, dir, env, "fetch", "--quiet", "--prune", "origin"); err != nil {
		return c, err
	}
	if err := exclude(ctx, dir, agentWorktrees); err != nil {
		return c, err
	}
	_, err := git(ctx, dir, "remote", "set-url", "--push", "origin", noPush)
	return c, err
}

// agentWorktrees is where Claude Code makes the worktrees of the subagents that ask for one of their own. Each is on a
// branch that is not the task's, and committed with the rest it would be a repository inside the repository.
const agentWorktrees = "/.claude/worktrees/"

// CloneDir is where kamar keeps the clone of a repository under its data folder.
func CloneDir(data, source string) string { return filepath.Join(data, "repos", Name(source)) }

// locks serialises the work on each clone: fetching and adding or removing worktrees, which git does not allow at
// once.
var locks sync.Map

// Locked runs do holding the lock of the clone at dir.
func Locked(dir string, do func()) {
	mu, _ := locks.LoadOrStore(dir, &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	defer mu.(*sync.Mutex).Unlock()
	do()
}

// Name turns a repository's path or URL into the name of its clone: "github.com/acme/api.git" is "api".
func Name(source string) string {
	name := strings.TrimSuffix(filepath.Base(strings.TrimRight(source, "/")), ".git")
	name = regexp.MustCompile(`[^A-Za-z0-9._-]+`).ReplaceAllString(name, "-")
	if name == "" || name == "." || name == ".." {
		return "repo"
	}
	return name
}

// DefaultBranch is the branch the clone's origin points HEAD at.
func (c Clone) DefaultBranch(ctx context.Context) (string, error) {
	out, err := git(ctx, c.Dir, "symbolic-ref", "--short", "refs/remotes/origin/HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimPrefix(out, "origin/"), nil
}

// Worktree is where one task's agents work, on a branch of its own.
type Worktree struct {
	Dir    string
	Branch string
	Base   string
}

// AddWorktree makes a worktree at dir on a new branch from origin's base.
func (c Clone) AddWorktree(ctx context.Context, dir, branch, base string) (Worktree, error) {
	start := "origin/" + base
	if _, err := git(ctx, c.Dir, "worktree", "add", "--quiet", "-b", branch, dir, start); err != nil {
		return Worktree{}, err
	}
	return Worktree{Dir: dir, Branch: branch, Base: start}, nil
}

// AddPublished makes a worktree at dir on the local branch that goes on from what origin has of it, as another computer
// pushed it, and reports whether origin has it: none is made when not. Base is the one the branch was made from, such as
// origin/main. The next push of the branch leases on what origin has now.
func (c Clone) AddPublished(ctx context.Context, dir, branch, base string) (Worktree, bool, error) {
	head, err := c.Resolve(ctx, "refs/remotes/origin/"+branch)
	if err != nil {
		return Worktree{}, false, nil
	}
	if _, err := git(ctx, c.Dir, "worktree", "add", "--quiet", "-b", branch, dir, head); err != nil {
		return Worktree{}, true, err
	}
	_, err = git(ctx, c.Dir, "update-ref", pushedRef(branch), head)
	return Worktree{Dir: dir, Branch: branch, Base: base}, true, err
}

// AddLocal makes a worktree at dir on a local branch the clone still has, as that of a worktree whose folder is gone,
// with every commit on it, pushed or not, and reports whether the clone has the branch: none is made when not. Base is
// the one the branch was made from, such as origin/main.
func (c Clone) AddLocal(ctx context.Context, dir, branch, base string) (Worktree, bool, error) {
	if _, err := c.Resolve(ctx, "refs/heads/"+branch); err != nil {
		return Worktree{}, false, nil
	}
	// Git keeps a branch for the worktree whose folder is gone until it is told to forget it.
	if err := c.PruneWorktrees(ctx); err != nil {
		return Worktree{}, true, err
	}
	if _, err := git(ctx, c.Dir, "worktree", "add", "--quiet", dir, branch); err != nil {
		return Worktree{}, true, err
	}
	return Worktree{Dir: dir, Branch: branch, Base: base}, true, nil
}

// Tag is a tag of the clone: its name, the commit it names, and when it was made.
type Tag struct {
	Name string
	SHA  string
	At   time.Time
}

// Tags lists the clone's tags that match a pattern such as "v*", oldest first.
func (c Clone) Tags(ctx context.Context, pattern string) ([]Tag, error) {
	out, err := git(ctx, c.Dir, "for-each-ref", "--sort=creatordate",
		"--format=%(refname:short)%09%(objectname)%09%(*objectname)%09%(creatordate:iso-strict)", "refs/tags/"+pattern)
	if err != nil || out == "" {
		return nil, err
	}
	var tags []Tag
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 4 {
			continue
		}
		t := Tag{Name: f[0], SHA: f[1]}
		if f[2] != "" {
			t.SHA = f[2]
		}
		t.At, _ = time.Parse(time.RFC3339, f[3])
		tags = append(tags, t)
	}
	return tags, nil
}

// Commit is a commit as the notes of a release read it.
type Commit struct {
	SHA     string
	Author  string
	Subject string
	Body    string
}

// Commits lists the commits of to that from does not have, newest first and without merges, up to limit. With from
// empty, it goes back to the tag before to that matches the pattern tags, as git describe finds it, or to the start.
func (c Clone) Commits(ctx context.Context, from, to, tags string, limit int) ([]Commit, error) {
	if from == "" {
		args := []string{"describe", "--tags", "--abbrev=0"}
		if tags != "" {
			args = append(args, "--match", tags)
		}
		if prev, err := git(ctx, c.Dir, append(args, to+"^")...); err == nil {
			from = prev
		}
	}
	span := to
	if from != "" {
		span = from + ".." + to
	}
	out, err := git(ctx, c.Dir, "log", "--no-merges", "-n", strconv.Itoa(limit), "--format=%h%x1f%an%x1f%s%x1f%b%x1e", span, "--")
	if err != nil {
		return nil, err
	}
	var commits []Commit
	for _, rec := range strings.Split(out, "\x1e") {
		f := strings.SplitN(strings.TrimSpace(rec), "\x1f", 4)
		if len(f) < 3 {
			continue
		}
		cm := Commit{SHA: f[0], Author: f[1], Subject: f[2]}
		if len(f) == 4 {
			cm.Body = strings.TrimSpace(f[3])
		}
		commits = append(commits, cm)
	}
	return commits, nil
}

// Contains reports whether commit is in the history of rev.
func (c Clone) Contains(ctx context.Context, rev, commit string) bool {
	_, err := git(ctx, c.Dir, "merge-base", "--is-ancestor", commit, rev)
	return err == nil
}

// Has reports whether the clone has a commit or ref.
func (c Clone) Has(ctx context.Context, rev string) bool {
	_, err := git(ctx, c.Dir, "cat-file", "-e", rev+"^{commit}")
	return err == nil
}

// HasFile reports whether the branch the clone's origin points HEAD at has a file, or a folder, at path.
func (c Clone) HasFile(ctx context.Context, path string) bool {
	_, err := git(ctx, c.Dir, "cat-file", "-e", "refs/remotes/origin/HEAD:"+path)
	return err == nil
}

// Resolve is the commit rev names in the clone.
func (c Clone) Resolve(ctx context.Context, rev string) (string, error) {
	return git(ctx, c.Dir, "rev-parse", "--verify", "--quiet", rev+"^{commit}")
}

// Conflicts lists the files that conflict when theirs is merged into ours, none when they merge clean. It merges in
// memory, leaving the clone as it was.
func (c Clone) Conflicts(ctx context.Context, ours, theirs string) ([]string, error) {
	cmd := exec.CommandContext(ctx, "git", "merge-tree", "--write-tree", "--name-only", "--no-messages", ours, theirs)
	cmd.Dir = c.Dir
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return nil, nil
	case !errors.As(err, &exit) || exit.ExitCode() != 1 || out.Len() == 0:
		return nil, fmt.Errorf("git merge-tree %s %s: %v: %s", ours, theirs, err, strings.TrimSpace(errOut.String()))
	}
	// The first line is the tree it wrote, the files with conflicts follow.
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	var files []string
	for _, l := range lines[1:] {
		if l = strings.TrimSpace(l); l != "" {
			files = append(files, l)
		}
	}
	return files, nil
}

// AddDetached makes a worktree at dir on a commit, without a branch, for reading.
func (c Clone) AddDetached(ctx context.Context, dir, commit string) (Worktree, error) {
	if _, err := git(ctx, c.Dir, "worktree", "add", "--quiet", "--detach", dir, commit); err != nil {
		return Worktree{}, err
	}
	return Worktree{Dir: dir, Base: commit}, nil
}

// AddMerged makes a worktree at dir, without a branch, on head merged into base, committed as id or as kamar when id
// is empty, to read what the two give together. Its Base is where head left base, so that what changed since spans
// both sides. When they conflict, it is base, and the files that conflict are listed.
func (c Clone) AddMerged(ctx context.Context, dir, base, head string, id Identity) (Worktree, []string, error) {
	from, err := git(ctx, c.Dir, "merge-base", base, head)
	if err != nil {
		return Worktree{}, nil, err
	}
	w, err := c.AddDetached(ctx, dir, base)
	if err != nil {
		return w, nil, err
	}
	w.Base = from
	args := []string{"-c", "user.name=kamar", "-c", "user.email=kamar@localhost", "merge", "--quiet", "--no-ff", "--no-edit", head}
	if _, err := gitEnv(ctx, w.Dir, id.Env(), args...); err != nil {
		conflicts, _ := git(ctx, w.Dir, "diff", "--name-only", "--diff-filter=U")
		_, _ = git(ctx, w.Dir, "merge", "--abort")
		if conflicts == "" {
			return w, nil, err
		}
		return w, strings.Split(conflicts, "\n"), nil
	}
	return w, nil, nil
}

// Revert makes a worktree at dir on a new branch from origin's base and commits on it, as id, the revert of commit:
// of its changes over its first parent, when it is a merge. When the revert conflicts with what came into the base
// since, it commits nothing, leaves the worktree as the base is and lists the files that conflict.
func (c Clone) Revert(ctx context.Context, dir, branch, base, commit string, id Identity) (Worktree, []string, error) {
	w, err := c.AddWorktree(ctx, dir, branch, base)
	if err != nil {
		return w, nil, err
	}
	parents, err := git(ctx, w.Dir, "rev-list", "--parents", "--max-count=1", commit)
	if err != nil {
		return w, nil, err
	}
	args := []string{"revert", "--no-edit"}
	if len(strings.Fields(parents)) > 2 {
		args = append(args, "--mainline", "1")
	}
	if _, err := gitEnv(ctx, w.Dir, id.Env(), append(args, commit)...); err != nil {
		conflicts, _ := git(ctx, w.Dir, "diff", "--name-only", "--diff-filter=U")
		_, _ = git(ctx, w.Dir, "revert", "--abort")
		if conflicts == "" {
			return w, nil, err
		}
		return w, strings.Split(conflicts, "\n"), nil
	}
	return w, nil, nil
}

// Fetch brings refs from url into the clone, with token as the password when url asks for one.
func (c Clone) Fetch(ctx context.Context, url, token string, refspecs ...string) error {
	return fetchAway(ctx, c.Dir, url, token, []string{"--no-tags"}, refspecs...)
}

// Worktrees are the clone's worktrees but its own checkout: where each is, and its branch, empty when it has none.
func (c Clone) Worktrees(ctx context.Context) ([]Worktree, error) {
	out, err := git(ctx, c.Dir, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	var all []Worktree
	for _, rec := range strings.Split(out, "\x00\x00") {
		var w Worktree
		for _, l := range strings.Split(rec, "\x00") {
			if dir, ok := strings.CutPrefix(l, "worktree "); ok {
				w.Dir = dir
			} else if b, ok := strings.CutPrefix(l, "branch "); ok {
				w.Branch = strings.TrimPrefix(b, "refs/heads/")
			}
		}
		if w.Dir != "" {
			all = append(all, w)
		}
	}
	if len(all) > 0 {
		all = all[1:]
	}
	return all, nil
}

// ChangedFiles are the paths of the files that differ from one commit to another.
func (c Clone) ChangedFiles(ctx context.Context, from, to string) ([]string, error) {
	out, err := git(ctx, c.Dir, "-c", "core.quotePath=false", "diff", "--name-only", "--no-renames", from, to, "--")
	if err != nil || out == "" {
		return nil, err
	}
	return strings.Split(out, "\n"), nil
}

// Detach puts the worktree at commit with no branch, carrying over what it changes that the move does not touch.
func (w Worktree) Detach(ctx context.Context, commit string) error {
	_, err := git(ctx, w.Dir, "checkout", "--quiet", "--detach", commit)
	return err
}

// Switch puts the worktree on a new branch at commit, carrying over what it changes that the move does not touch.
func (w Worktree) Switch(ctx context.Context, branch, commit string) error {
	_, err := git(ctx, w.Dir, "switch", "--quiet", "--no-guess", "-c", branch, commit)
	return err
}

// PruneWorktrees has the clone forget the worktrees whose folders are gone.
func (c Clone) PruneWorktrees(ctx context.Context) error {
	_, err := git(ctx, c.Dir, "worktree", "prune")
	return err
}

// RemoveWorktree deletes a worktree and keeps its branch.
func (c Clone) RemoveWorktree(ctx context.Context, w Worktree) error {
	_, err := git(ctx, c.Dir, "worktree", "remove", "--force", w.Dir)
	return err
}

// LocalBranches are the clone's local branches that match any of the patterns, such as "kamar/ab12-*".
func (c Clone) LocalBranches(ctx context.Context, patterns ...string) ([]string, error) {
	out, err := git(ctx, c.Dir, append([]string{"branch", "--list", "--format=%(refname:short)"}, patterns...)...)
	if err != nil || out == "" {
		return nil, err
	}
	return strings.Split(out, "\n"), nil
}

// Unpublished are the commits of a local branch that no branch of origin has, as of the last sync, newest first.
func (c Clone) Unpublished(ctx context.Context, branch string) ([]string, error) {
	out, err := git(ctx, c.Dir, "rev-list", "refs/heads/"+branch, "--not", "--remotes=origin")
	if err != nil || out == "" {
		return nil, err
	}
	return strings.Split(out, "\n"), nil
}

// RenameBranch gives a local branch no worktree is on another name, and forgets the head kamar kept of its last push.
func (c Clone) RenameBranch(ctx context.Context, branch, to string) error {
	if _, err := git(ctx, c.Dir, "branch", "-m", branch, to); err != nil {
		return err
	}
	_, err := git(ctx, c.Dir, "update-ref", "-d", pushedRef(branch))
	return err
}

// DeleteBranch removes a local branch of the clone, merged or not, and the head kamar kept of its last push.
func (c Clone) DeleteBranch(ctx context.Context, branch string) error {
	if _, err := git(ctx, c.Dir, "branch", "-D", branch); err != nil {
		return err
	}
	_, err := git(ctx, c.Dir, "update-ref", "-d", pushedRef(branch))
	return err
}

// Head is the commit the worktree is at.
func (w Worktree) Head(ctx context.Context) (string, error) {
	return git(ctx, w.Dir, "rev-parse", "HEAD")
}

// Restore puts the worktree back at commit, dropping every change since, untracked files included.
func (w Worktree) Restore(ctx context.Context, commit string) error {
	if _, err := git(ctx, w.Dir, "reset", "--quiet", "--hard", commit); err != nil {
		return err
	}
	_, err := git(ctx, w.Dir, "clean", "--quiet", "-fd")
	return err
}

// Dirty reports whether the worktree has changes that are not committed.
func (w Worktree) Dirty(ctx context.Context) (bool, error) {
	out, err := git(ctx, w.Dir, "status", "--porcelain")
	return out != "", err
}

// Snapshot is the tree of everything in the worktree now, committed or not, untracked files too but not ignored ones:
// two snapshots are the same when nothing changed in between. It leaves the worktree's own index alone.
func (w Worktree) Snapshot(ctx context.Context) (string, error) {
	index, err := git(ctx, w.Dir, "rev-parse", "--path-format=absolute", "--git-path", "index")
	if err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp("", "kamar-snapshot-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	env := []string{"GIT_INDEX_FILE=" + filepath.Join(tmp, "index")}
	if data, err := os.ReadFile(index); err == nil {
		if err := os.WriteFile(filepath.Join(tmp, "index"), data, 0o600); err != nil {
			return "", err
		}
	}
	if _, err := gitEnv(ctx, w.Dir, env, "add", "--all"); err != nil {
		return "", err
	}
	return gitEnv(ctx, w.Dir, env, "write-tree")
}

// Identity is who commits: a name and an email, as git takes them.
type Identity struct {
	Name  string
	Email string
}

// Env is the identity as the variables git reads for a commit's author and committer; none when it is empty.
func (id Identity) Env() []string {
	if id.Name == "" || id.Email == "" {
		return nil
	}
	return []string{"GIT_AUTHOR_NAME=" + id.Name, "GIT_AUTHOR_EMAIL=" + id.Email, "GIT_COMMITTER_NAME=" + id.Name, "GIT_COMMITTER_EMAIL=" + id.Email}
}

// CommitAll commits every change in the worktree as id, as kamar does with what an agent left uncommitted.
func (w Worktree) CommitAll(ctx context.Context, id Identity, message string) error {
	if _, err := git(ctx, w.Dir, "add", "--all"); err != nil {
		return err
	}
	_, err := gitEnv(ctx, w.Dir, id.Env(), "commit", "--quiet", "-m", message)
	return err
}

// CommitAside commits every change in the worktree on its branch as id, as CommitAll does, but with none of the
// repository's hooks, which may refuse work half done, and even when a git that was killed left its index locked. It
// leaves the index as it was, as the worktree is to go.
func (w Worktree) CommitAside(ctx context.Context, id Identity, message string) error {
	tree, err := w.Snapshot(ctx)
	if err != nil {
		return err
	}
	head, err := w.Head(ctx)
	if err != nil {
		return err
	}
	commit, err := gitEnv(ctx, w.Dir, id.Env(), "commit-tree", tree, "-p", head, "-m", message)
	if err != nil {
		return err
	}
	_, err = git(ctx, w.Dir, "update-ref", "HEAD", commit, head)
	return err
}

// pushHelper gives git the token from the environment of the push, so it never shows in a command line.
const pushHelper = `!f() { echo username=x-access-token; echo "password=$KAMAR_PUSH_TOKEN"; }; f`

// pushedRef is where the repository of a worktree keeps the last head kamar pushed of branch, for the next push of it
// to lease on.
func pushedRef(branch string) string {
	return "refs/kamar/pushed/" + branch
}

// replayingRef marks the rebase Replay started on the branch until it ends: one left, as when kamar's git was stopped
// halfway through it, is kamar's to undo.
func replayingRef(branch string) string {
	return "refs/kamar/replaying/" + branch
}

// FetchBase brings the tip of base at url into refs/remotes/origin/<base>, for Replay, with token as the password when
// url asks for one.
func (w Worktree) FetchBase(ctx context.Context, url, token, base string) error {
	return fetchAway(ctx, w.Dir, url, token, []string{"--no-tags"}, "+refs/heads/"+base+":refs/remotes/origin/"+base)
}

// Replay moves the commits of the worktree's branch after the commit after onto the tip of base FetchBase brought, which
// has what after had, merged or squashed, so that the branch carries only what came since. A branch that is not after
// it is left as it is. When the commits do not apply there, when ctx ends before they did, or when the worktree holds
// changes not committed, the branch stays as it was and Replay says why. The commits it makes are committed as id, or
// as this computer's git says when it is empty. A rebase of its own it finds left halfway it undoes first.
func (w Worktree) Replay(ctx context.Context, base, after string, id Identity) error {
	if err := w.EndReplay(); err != nil {
		return err
	}
	ref := "refs/heads/" + w.Branch
	head, err := git(ctx, w.Dir, "rev-parse", "--verify", ref+"^{commit}")
	if err != nil {
		return err
	}
	if _, err := git(ctx, w.Dir, "merge-base", "--is-ancestor", after, head); err != nil {
		return nil
	}
	if dirty, err := w.Dirty(ctx); err != nil || dirty {
		return fmt.Errorf("the worktree has changes not committed: commit them, or leave them out, before %s goes over %s", w.Branch, base)
	}
	if _, err := git(ctx, w.Dir, "update-ref", replayingRef(w.Branch), head); err != nil {
		return err
	}
	var env []string
	if id.Name != "" && id.Email != "" {
		env = []string{"GIT_COMMITTER_NAME=" + id.Name, "GIT_COMMITTER_EMAIL=" + id.Email}
	}
	_, err = gitEnv(ctx, w.Dir, env, "rebase", "--quiet", "--onto", "refs/remotes/origin/"+base, after, w.Branch)
	undone := w.EndReplay()
	switch {
	case err == nil:
		return undone
	case ctx.Err() != nil:
		err = fmt.Errorf("kamar ran out of time moving the commits of %s after %.7s onto %s, and left the branch as it was: %v", w.Branch, after, base, err)
	default:
		err = fmt.Errorf("the commits of %s after %.7s do not apply on %s as it is now: %v", w.Branch, after, base, err)
	}
	if undone != nil {
		return fmt.Errorf("%w; and %v", err, undone)
	}
	return err
}

// EndReplay undoes what is left of a rebase Replay started on the branch, as when kamar's git was stopped halfway
// through it, which leaves the branch as it was before it. It has a time of its own, as the time of what stopped it may
// be over.
func (w Worktree) EndReplay() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	marker := replayingRef(w.Branch)
	if _, err := git(ctx, w.Dir, "rev-parse", "--verify", "--quiet", marker); err != nil {
		return nil
	}
	for _, state := range []string{"rebase-merge", "rebase-apply"} {
		path, err := git(ctx, w.Dir, "rev-parse", "--git-path", state)
		if err != nil {
			return err
		}
		if !filepath.IsAbs(path) {
			path = filepath.Join(w.Dir, path)
		}
		if _, err := os.Stat(path); err != nil {
			continue
		}
		if _, err := git(ctx, w.Dir, "rebase", "--abort"); err != nil {
			return fmt.Errorf("undoing the rebase kamar left halfway in %s: %v", w.Dir, err)
		}
		break
	}
	_, err := git(ctx, w.Dir, "update-ref", "-d", marker)
	return err
}

// ForgetPushed forgets what kamar pushed last of the worktree's branch, so that its next push leases on what the remote
// has of it, if anything, as when the branch's pull request was merged and its repository may have deleted it.
func (w Worktree) ForgetPushed(ctx context.Context) error {
	_, err := git(ctx, w.Dir, "update-ref", "-d", pushedRef(w.Branch))
	return err
}

// Push sends the branch to url, where it gets the same name, with token as the password when url asks for one. The
// branch is the task's alone, so a branch whose agent rebased it is pushed over what it had, but only while url's
// branch is still the head kamar pushed last from here: that lease keeps whatever somebody else pushed there since.
// For a branch kamar pushed before it kept that head, the lease is url's branch as it is now, when the local branch
// was once there, as kamar's own pushes left it; otherwise the branch is pushed only when url's is behind it, or not
// there. When url's branch is not what the lease expects, as when somebody brought it up to date by hand and the agent
// worked on top, the branch is pushed leasing on url's when it has all of it; when it does not, Push says which commits
// of url's it lacks. Git goes to url from an away of the worktree, whose hooks and configuration the token never
// reaches. No hook runs, that of Git LFS included, so a branch that brings files of its own is not pushed.
func (w Worktree) Push(ctx context.Context, url, token string) error {
	if _, err := os.Stat(w.Dir); err != nil {
		return fmt.Errorf("git push to %s: the worktree %s is not on this computer: %w", url, w.Dir, err)
	}
	ref := "refs/heads/" + w.Branch
	head, err := git(ctx, w.Dir, "rev-parse", "--verify", ref+"^{commit}")
	if err != nil {
		return fmt.Errorf("git push to %s: %w", url, err)
	}
	a, err := goAway(ctx, w.Dir, url, token)
	if err != nil {
		return fmt.Errorf("git push to %s: %w", url, err)
	}
	defer a.end()
	last, err := git(ctx, w.Dir, "rev-parse", "--verify", "--quiet", pushedRef(w.Branch))
	if err != nil || last == "" {
		last = w.wasThere(ctx, a)
	}
	var lease []string
	if last != "" {
		lease = []string{"--force-with-lease=" + ref + ":" + last}
	}
	lfs := a.unsentLFS(ctx, w, head, last)
	if lfs.sure {
		return lfs.refused(ctx, a, w, head)
	}
	out, err := a.push(ctx, head, ref, lease...)
	if err != nil && ctx.Err() == nil && strings.Contains(out, "[rejected]") {
		// url's branch is not what kamar pushed last, as when somebody brought it up to date by hand: a branch that
		// still has all of it is pushed leasing on it, and one that does not says what it lacks.
		there, lacks, cerr := a.behind(ctx, w.Branch, head)
		switch {
		case cerr != nil:
			out = fmt.Sprintf("%s (checking %s there: %v)", strings.TrimSpace(out), w.Branch, cerr)
		case len(lacks) > 0:
			return fmt.Errorf("git push to %s: %s there has commits the branch lacks: %s", url, w.Branch, strings.Join(lacks, "; "))
		default:
			out, err = a.push(ctx, head, ref, "--force-with-lease="+ref+":"+there)
		}
	}
	if err != nil {
		if ctx.Err() != nil && !errors.Is(err, context.Cause(ctx)) {
			err = context.Cause(ctx)
		}
		if len(lfs.files) > 0 && strings.Contains(out, lfsUnknown) {
			return lfs.refused(ctx, a, w, head)
		}
		if msg := strings.TrimSpace(out); msg != "" {
			return fmt.Errorf("git push to %s: %v: %s", url, err, msg)
		}
		return fmt.Errorf("git push to %s: %w", url, err)
	}
	// The branch is pushed whether or not its head is kept: without it, the next push leases on what url has, when
	// the branch was there.
	_, _ = git(ctx, w.Dir, "update-ref", pushedRef(w.Branch), head)
	return nil
}

// shellQuote is s as one word of a shell command.
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// LastPushed is the head of the worktree's branch that kamar pushed last from this repository, or "" when it pushed none.
func (w Worktree) LastPushed(ctx context.Context) string {
	sha, err := git(ctx, w.Dir, "rev-parse", "--verify", "--quiet", pushedRef(w.Branch))
	if err != nil {
		return ""
	}
	return sha
}

// maxLacks is how many of the commits url's branch has over the local one behind lists, the newest first.
const maxLacks = 10

// behind fetches branch from a's url and says the commit it points to and, when head does not have it, the commits it
// has that head lacks, as a short sha and its subject each.
func (a *away) behind(ctx context.Context, branch, head string) (string, []string, error) {
	if err := a.fetch(ctx, []string{"--no-tags"}, "refs/heads/"+branch); err != nil {
		return "", nil, err
	}
	there, err := a.git(ctx, "rev-parse", "--verify", "FETCH_HEAD^{commit}")
	if err != nil {
		return "", nil, err
	}
	if _, err := a.git(ctx, "merge-base", "--is-ancestor", there, head); err == nil {
		return there, nil, nil
	}
	out, err := a.git(ctx, "log", "--format=%h %s", head+".."+there)
	if err != nil {
		return "", nil, err
	}
	if out == "" {
		return "", nil, fmt.Errorf("%s is not in %s, yet it has no commits over it", there, head)
	}
	lacks := strings.Split(out, "\n")
	if len(lacks) > maxLacks {
		lacks = append(lacks[:maxLacks], fmt.Sprintf("and %d more", len(lacks)-maxLacks))
	}
	return there, lacks, nil
}

// wasThere is the commit the branch points to where a reaches, when the local branch once pointed to it too, as its
// reflog says: the branch as kamar pushed it, and nobody else since. It is empty otherwise, or when that cannot be read.
func (w Worktree) wasThere(ctx context.Context, a *away) string {
	out, err := a.remote(ctx, "ls-remote", "--heads", a.url, "refs/heads/"+w.Branch)
	if err != nil {
		return ""
	}
	there := ""
	for _, line := range strings.Split(out, "\n") {
		if sha, name, ok := strings.Cut(strings.TrimSpace(line), "\t"); ok && name == "refs/heads/"+w.Branch {
			there = sha
		}
	}
	if there == "" {
		return ""
	}
	been, err := git(ctx, w.Dir, "reflog", "show", "--format=%H", "refs/heads/"+w.Branch)
	if err != nil || !slices.Contains(strings.Fields(been), there) {
		return ""
	}
	return there
}

// remoteGit runs git in dir, with env as its whole environment, for a command that reaches another repository, again
// while the network fails, and returns what it printed the last time. LC_ALL=C has to be in env: network.FailedGit
// reads git's messages in English.
func remoteGit(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	var out []byte
	var err error
	tries := network.Retry(ctx, func() bool {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = dir
		cmd.Env = env
		// When ctx ends, the process git reaches the network with ends too, and a clone takes its folder away.
		proc.OwnGroup(cmd)
		cmd.Cancel = func() error { proc.Terminate(cmd); return nil }
		cmd.WaitDelay = time.Second
		out, err = cmd.CombinedOutput()
		return err != nil && network.FailedGit(string(out))
	})
	if err != nil && ctx.Err() != nil {
		err = context.Cause(ctx)
	}
	return string(out), network.Tried(tries, err)
}

// reach is remoteGit for a command whose output only matters when it fails.
func reach(ctx context.Context, dir string, env []string, args ...string) error {
	if out, err := remoteGit(ctx, dir, env, args...); err != nil {
		return fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(out))
	}
	return nil
}

// Commits lists the subjects of the commits the branch has over its base, oldest first.
func (w Worktree) Commits(ctx context.Context) ([]string, error) {
	out, err := git(ctx, w.Dir, "log", "--reverse", "--format=%s", w.Base+"..HEAD")
	if err != nil || out == "" {
		return nil, err
	}
	return strings.Split(out, "\n"), nil
}

// DiffStat is git's summary of what the branch changed over its base.
func (w Worktree) DiffStat(ctx context.Context) (string, error) {
	return git(ctx, w.Dir, "diff", "--shortstat", w.Base+"...HEAD")
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	return gitEnv(ctx, dir, nil, args...)
}

func gitEnv(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), "GIT_TERMINAL_PROMPT=0"), env...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(errOut.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

// gitRead has read take what git writes as it comes, to its end.
func gitRead(ctx context.Context, dir string, read func(io.Reader) error, args ...string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	var errOut bytes.Buffer
	cmd.Stderr = &errOut
	out, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		return err
	}
	bad := read(out)
	if bad != nil {
		cancel()
	}
	if err := cmd.Wait(); err != nil && bad == nil {
		return fmt.Errorf("git %s: %v: %s", args[0], err, strings.TrimSpace(errOut.String()))
	}
	return bad
}

// Branch is a branch of a repository with when its last commit was made and what it says.
type Branch struct {
	Name    string
	When    time.Time
	Subject string
}

// Branches returns a repository's branches, local and of its origin, the most recently committed to first.
func Branches(ctx context.Context, dir string, limit int) ([]Branch, error) {
	out, err := git(ctx, dir, "for-each-ref", "--sort=-committerdate", "--format=%(refname)%09%(committerdate:iso-strict)%09%(subject)", "refs/heads", "refs/remotes/origin")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var branches []Branch
	for _, line := range strings.Split(out, "\n") {
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) != 3 {
			continue
		}
		name := strings.TrimPrefix(strings.TrimPrefix(parts[0], "refs/heads/"), "refs/remotes/origin/")
		if name == "HEAD" || seen[name] {
			continue
		}
		seen[name] = true
		when, _ := time.Parse(time.RFC3339, parts[1])
		branches = append(branches, Branch{Name: name, When: when, Subject: parts[2]})
		if len(branches) == limit {
			break
		}
	}
	return branches, nil
}

// BranchSummary is what a branch has beyond base: its commits, newest first and at most limit, and the size of its
// change.
func BranchSummary(ctx context.Context, dir, base, branch string, limit int) ([]string, string, error) {
	ref := func(name string) string {
		for _, r := range []string{"refs/remotes/origin/" + name, "refs/heads/" + name} {
			if _, err := git(ctx, dir, "rev-parse", "--verify", "--quiet", r); err == nil {
				return r
			}
		}
		return name
	}
	b, from := ref(branch), ref(base)
	log, err := git(ctx, dir, "log", "--format=%h %s (%an, %ar)", fmt.Sprintf("-%d", limit), from+".."+b)
	if err != nil {
		return nil, "", err
	}
	stat, err := git(ctx, dir, "diff", "--shortstat", from+"..."+b)
	if err != nil {
		return nil, "", err
	}
	var commits []string
	if log != "" {
		commits = strings.Split(log, "\n")
	}
	return commits, stat, nil
}

// DefaultBranchOf is the branch a repository's origin points HEAD at; when it says none, main or master, whichever
// the repository has, or the branch it is on.
func DefaultBranchOf(ctx context.Context, dir string) string {
	if out, err := git(ctx, dir, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil {
		return strings.TrimPrefix(out, "origin/")
	}
	for _, b := range []string{"main", "master"} {
		if _, err := git(ctx, dir, "rev-parse", "--verify", "--quiet", "refs/heads/"+b); err == nil {
			return b
		}
	}
	if out, err := git(ctx, dir, "branch", "--show-current"); err == nil && out != "" {
		return out
	}
	return "main"
}

// Made is a commit the branch has over its base.
type Made struct {
	SHA     string    `json:"sha"`
	Subject string    `json:"subject"`
	Author  string    `json:"author"`
	Date    time.Time `json:"date"`
}

// Log lists the commits the branch has over its base, oldest first.
func (w Worktree) Log(ctx context.Context) ([]Made, error) {
	out, err := git(ctx, w.Dir, "log", "--reverse", "--format=%H%x1f%s%x1f%an%x1f%aI", w.Base+"..HEAD")
	if err != nil || out == "" {
		return nil, err
	}
	var commits []Made
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\x1f")
		if len(f) != 4 {
			continue
		}
		at, _ := time.Parse(time.RFC3339, f[3])
		commits = append(commits, Made{SHA: f[0], Subject: f[1], Author: f[2], Date: at})
	}
	return commits, nil
}

// Change is a file the branch changes over its base, with its diff as GitHub shows one: from its first hunk.
type Change struct {
	Path      string `json:"path"`
	Previous  string `json:"previous,omitempty"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Patch     string `json:"patch,omitempty"`
}

// Changes lists what the branch changes over its base, file by file with its diff, leaving out the diffs past
// about limit bytes in all.
func (w Worktree) Changes(ctx context.Context, limit int) ([]Change, error) {
	out, err := git(ctx, w.Dir, "diff", "--no-color", "--no-ext-diff", "-M", w.Base+"...HEAD")
	if err != nil {
		return nil, err
	}
	return parseDiff(out, limit), nil
}

// Patch is the branch's diff over its base with no lines of context, with the paths as they are, unquoted: what the
// branch adds and removes, line by line. It is the branch's, as Push sends it, wherever the worktree's HEAD is.
func (w Worktree) Patch(ctx context.Context) (string, error) {
	return git(ctx, w.Dir, "-c", "core.quotePath=false", "diff", "--unified=0", "--no-color", "--no-ext-diff", "-M", w.Base+"..."+w.tip())
}

// tip is the branch as Push sends it, or HEAD for a worktree with no branch.
func (w Worktree) tip() string {
	if w.Branch == "" {
		return "HEAD"
	}
	return "refs/heads/" + w.Branch
}

// CommitMark starts, in CommitPatches, the diff of each commit, followed by its short hash.
const CommitMark = "kamar-commit "

// CommitPatches are the diffs of each commit the branch has over its base, oldest first, with no lines of context and
// the paths unquoted, each after a line of CommitMark and the commit's short hash: what a push of the branch takes to
// the remote's history, line added by line added, even what a later commit took out again. Merges show no diff,
// whatever the version of git or its settings, as log.diffMerges, would show by default: the branch's whole diff has
// what a merge brings in. They are the branch's, as Push sends it, wherever the worktree's HEAD is.
func (w Worktree) CommitPatches(ctx context.Context) (string, error) {
	return git(ctx, w.Dir, "-c", "core.quotePath=false", "log", "--reverse", "-p", "--diff-merges=off", "--unified=0", "--no-color",
		"--no-ext-diff", "-M", "--format="+CommitMark+"%h", w.Base+".."+w.tip())
}

// Lines is a run of lines of a file, from First to Last. A run with Last before First is a place where the branch
// removed lines, between the line before and First.
type Lines struct{ First, Last int }

// Has says the run takes in a line from first to last. A place of removed lines takes in the line on each side of it,
// and a removed file, at 0, any line.
func (l Lines) Has(first, last int) bool {
	if l.First == 0 {
		return true
	}
	lo, hi := min(l.First, l.Last), max(l.First, l.Last)
	return first <= hi && last >= lo
}

// ChangedLines are the lines the branch adds or changes over its base, by the path of their file as the branch has
// it. A file the branch removes has a single run of no lines, at 0.
func (w Worktree) ChangedLines(ctx context.Context) (map[string][]Lines, error) {
	out, err := git(ctx, w.Dir, "-c", "core.quotePath=false", "diff", "--unified=0", "--no-color", "--no-ext-diff", "-M", w.Base+"...HEAD")
	if err != nil {
		return nil, err
	}
	return parseChangedLines(out), nil
}

// headerPath is the path a line of a diff's header names after prefix, as git writes it: quoted, with C escapes, when
// it has characters git quotes, and followed by a tab when it has spaces. Empty when the line names no such path.
func headerPath(line, prefix string) string {
	rest := strings.TrimRight(strings.TrimPrefix(line, prefix), "\t")
	if strings.HasPrefix(rest, `"`) {
		unquoted, err := strconv.Unquote(rest)
		if err != nil {
			return ""
		}
		rest = unquoted
	}
	return rest
}

var hunkHeader = regexp.MustCompile(`^@@ -\d+(?:,\d+)? \+(\d+)(?:,(\d+))? @@`)

func parseChangedLines(out string) map[string][]Lines {
	changed := map[string][]Lines{}
	var path, previous string
	// inHunk says the lines are a hunk's, whose + and - lines are the file's, not git's headers; renamed says the file
	// was renamed, which, with no hunk, takes in its first line.
	var inHunk, renamed bool
	flush := func() {
		if renamed && !inHunk && path != "" {
			changed[path] = append(changed[path], Lines{First: 1, Last: 0})
		}
	}
	for _, l := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(l, "diff --git "):
			flush()
			path, previous, inHunk, renamed = "", "", false, false
		case inHunk && !strings.HasPrefix(l, "@@"):
		case strings.HasPrefix(l, "--- "):
			previous = strings.TrimPrefix(headerPath(l, "--- "), "a/")
		case l == "+++ /dev/null" && previous != "":
			path = previous
			changed[path] = append(changed[path], Lines{First: 0, Last: -1})
		case strings.HasPrefix(l, "+++ "):
			path = strings.TrimPrefix(headerPath(l, "+++ "), "b/")
		case strings.HasPrefix(l, "rename to "):
			path, renamed = headerPath(l, "rename to "), true
		default:
			m := hunkHeader.FindStringSubmatch(l)
			if m == nil || path == "" {
				continue
			}
			inHunk = true
			first, _ := strconv.Atoi(m[1])
			n := 1
			if m[2] != "" {
				n, _ = strconv.Atoi(m[2])
			}
			if n == 0 {
				// Only removed: git names the line before the gap.
				changed[path] = append(changed[path], Lines{First: first + 1, Last: first})
				continue
			}
			changed[path] = append(changed[path], Lines{First: first, Last: first + n - 1})
		}
	}
	flush()
	return changed
}

// ChangesBetween is what changed from one commit, or Snapshot, to another, file by file.
func (w Worktree) ChangesBetween(ctx context.Context, from, to string, limit int) ([]Change, error) {
	out, err := git(ctx, w.Dir, "-c", "core.quotePath=false", "diff", "--no-color", "--no-ext-diff", "--src-prefix=a/", "--dst-prefix=b/", "-M", from, to)
	if err != nil {
		return nil, err
	}
	return parseDiff(out, limit), nil
}

// ChangesUpTo is ChangesBetween for when anything may have changed, such as every file of the dependencies: it gives up to
// files of them, and how many more there are, and holds no more of git's output than that takes.
func (w Worktree) ChangesUpTo(ctx context.Context, from, to string, files, limit int) (changes []Change, more int, err error) {
	total := 0
	var paths []string
	err = gitRead(ctx, w.Dir, func(out io.Reader) error {
		r := bufio.NewReader(out)
		for {
			status, err := r.ReadString(0)
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
			total++
			names := 1
			if strings.ContainsAny(status[:1], "RC") {
				names = 2
			}
			for range names {
				path, err := r.ReadString(0)
				if err != nil {
					return err
				}
				if total <= files {
					paths = append(paths, strings.TrimSuffix(path, "\x00"))
				}
			}
		}
	}, "diff", "--name-status", "-z", "-M", from, to)
	if err != nil || total == 0 {
		return nil, 0, err
	}
	args := []string{"--literal-pathspecs", "-c", "core.quotePath=false", "diff", "--no-color", "--no-ext-diff", "--src-prefix=a/", "--dst-prefix=b/", "-M", from, to}
	if total > files {
		more = total - files
		args = append(append(args, "--"), paths...)
	}
	err = gitRead(ctx, w.Dir, func(out io.Reader) error {
		changes, err = readDiff(out, limit)
		return err
	}, args...)
	if err != nil {
		return nil, 0, err
	}
	return changes, more, nil
}

// IgnoreUntracked has git ignore, in this clone's worktrees, the files and folders no one tracks now, such as what a
// setup made (a .env, the dependencies), so that nothing commits them.
func (w Worktree) IgnoreUntracked(ctx context.Context) error {
	out, err := git(ctx, w.Dir, "ls-files", "--others", "--exclude-standard", "--directory", "-z")
	if err != nil || out == "" {
		return err
	}
	var lines []string
	for _, p := range strings.Split(strings.TrimRight(out, "\x00"), "\x00") {
		if p != "" {
			lines = append(lines, "/"+p)
		}
	}
	return exclude(ctx, w.Dir, lines...)
}

// exclude has git ignore what lines say, as a .gitignore writes it, in every worktree of the clone dir is of.
func exclude(ctx context.Context, dir string, lines ...string) error {
	file, err := git(ctx, dir, "rev-parse", "--path-format=absolute", "--git-path", "info/exclude")
	if err != nil {
		return err
	}
	have, _ := os.ReadFile(file)
	known := map[string]bool{}
	for _, l := range strings.Split(string(have), "\n") {
		known[strings.TrimSpace(l)] = true
	}
	var add strings.Builder
	for _, line := range lines {
		if !known[line] {
			add.WriteString(line + "\n")
			known[line] = true
		}
	}
	if add.Len() == 0 {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if len(have) > 0 && !strings.HasSuffix(string(have), "\n") {
		f.WriteString("\n")
	}
	_, err = f.WriteString(add.String())
	return err
}

// WorkingChanges is what the worktree changes over its base, committed or not, new files included: what a session
// left, which it may not have committed.
func (w Worktree) WorkingChanges(ctx context.Context, limit int) ([]Change, error) {
	from, err := git(ctx, w.Dir, "merge-base", w.Base, "HEAD")
	if err != nil {
		return nil, err
	}
	out, err := git(ctx, w.Dir, "diff", "--no-color", "--no-ext-diff", "-M", from)
	if err != nil {
		return nil, err
	}
	untracked, err := git(ctx, w.Dir, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, err
	}
	for i, f := range strings.Split(strings.TrimRight(untracked, "\x00"), "\x00") {
		if f == "" || i >= 300 || len(out) > 2*limit {
			break
		}
		// git diff --no-index says it found a difference with exit status 1.
		cmd := exec.CommandContext(ctx, "git", "diff", "--no-color", "--no-ext-diff", "--no-index", "--", "/dev/null", f)
		cmd.Dir = w.Dir
		d, _ := cmd.Output()
		if len(d) > 0 {
			out += "\n" + strings.TrimSpace(string(d))
		}
	}
	return parseDiff(strings.TrimPrefix(out, "\n"), limit), nil
}

// WorkingDiffStat is the summary of WorkingChanges for files git already tracks.
func (w Worktree) WorkingDiffStat(ctx context.Context) (string, error) {
	from, err := git(ctx, w.Dir, "merge-base", w.Base, "HEAD")
	if err != nil {
		return "", err
	}
	return git(ctx, w.Dir, "diff", "--shortstat", from)
}

// parseDiff cuts a whole diff into its files.
func parseDiff(out string, limit int) []Change {
	changes, _ := readDiff(strings.NewReader(out), limit)
	return changes
}

// readDiff cuts a diff into its files as it reads it, leaving out the diffs past about limit bytes in all: it never holds
// more than that, and a piece of a line.
func readDiff(in io.Reader, limit int) ([]Change, error) {
	var changes []Change
	var c *Change
	var patch strings.Builder
	used, hunk, whole := 0, false, true
	end := func() {
		if c == nil {
			return
		}
		if c.Previous == c.Path {
			c.Previous = ""
		}
		if hunk && whole {
			c.Patch = strings.TrimRight(patch.String(), "\n")
			used += len(c.Patch)
		}
		changes = append(changes, *c)
		patch.Reset()
		c, hunk, whole = nil, false, true
	}
	r := bufio.NewReaderSize(in, 64<<10)
	// starts says the piece read is the start of a line: a line longer than r holds comes in several.
	for starts := true; ; {
		piece, err := r.ReadSlice('\n')
		if err != nil && err != io.EOF && err != bufio.ErrBufferFull {
			return nil, err
		}
		l := strings.TrimSuffix(string(piece), "\n")
		if head, ok := strings.CutPrefix(l, "diff --git "); ok && starts {
			end()
			c = &Change{Status: "modified"}
			if i := strings.Index(head, " b/"); strings.HasPrefix(head, "a/") && i > 0 {
				c.Previous, c.Path = head[2:i], head[i+3:]
			}
		} else if c != nil {
			switch {
			case !starts:
			case strings.HasPrefix(l, "@@"):
				hunk = true
			case hunk && strings.HasPrefix(l, "+"):
				c.Additions++
			case hunk && strings.HasPrefix(l, "-"):
				c.Deletions++
			case hunk:
			case strings.HasPrefix(l, "new file mode"):
				c.Status = "added"
			case strings.HasPrefix(l, "deleted file mode"):
				c.Status = "removed"
			case strings.HasPrefix(l, "rename from "):
				c.Status, c.Previous = "renamed", headerPath(l, "rename from ")
			case strings.HasPrefix(l, "rename to "):
				c.Path = headerPath(l, "rename to ")
			case strings.HasPrefix(l, "+++ ") && l != "+++ /dev/null":
				c.Path = strings.TrimPrefix(headerPath(l, "+++ "), "b/")
			case strings.HasPrefix(l, "--- ") && l != "--- /dev/null" && c.Path == "":
				c.Path = strings.TrimPrefix(headerPath(l, "--- "), "a/")
			}
			if hunk && whole {
				patch.Write(piece)
				// The end of its last line is left out.
				if whole = used+patch.Len()-1 <= limit; !whole {
					patch.Reset()
				}
			}
		}
		if err == io.EOF {
			end()
			return changes, nil
		}
		starts = err == nil
	}
}
