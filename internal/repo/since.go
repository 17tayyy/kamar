package repo

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strings"
)

// Since is what a branch changed since one of its commits, apart from what came into it from its base meanwhile.
type Since struct {
	// From is what a diff up to HEAD shows only the branch's own work against: the commit, or, when the base was merged
	// since, the tree git alone makes of the two, with each conflict marked in its file.
	From string
	// Merged is the commit of the base merged since, empty when none was; Conflicts are the files git could not merge
	// alone, Unmarked those of them whose marks a diff from From does not show, and Came those that changed in the base.
	Merged    string
	Conflicts []string
	Unmarked  []string
	Came      []string
	// Own is what the branch changed since, and Lines how many lines of it, without the marks of the conflicts; Before
	// is the branch's change as it was at the commit, and LinesBefore how many lines it had.
	Own         []Change
	Lines       int
	Before      []Change
	LinesBefore int
}

// sinceLimit is how much of the diffs of a Since is held to count their lines.
const sinceLimit = 4 << 20

// Since says what the branch changed since commit. It is false when commit is no longer in the branch's history, as
// when the branch was rewritten, and fails when what came from the base cannot be told apart.
func (w Worktree) Since(ctx context.Context, commit string) (Since, bool, error) {
	if _, err := git(ctx, w.Dir, "merge-base", "--is-ancestor", commit, "HEAD"); err != nil {
		return Since{}, false, ctx.Err()
	}
	was, err := w.leftBase(ctx, commit)
	if err != nil {
		return Since{}, false, err
	}
	now, err := w.leftBase(ctx, "HEAD")
	if err != nil {
		return Since{}, false, err
	}
	s := Since{From: commit}
	if now != was {
		s.Merged = now
		if s.From, s.Conflicts, err = w.mergedAlone(ctx, commit, now); err != nil {
			return Since{}, false, err
		}
		out, err := git(ctx, w.Dir, "diff", "--name-only", "--no-renames", "-z", was, now)
		if err != nil {
			return Since{}, false, err
		}
		s.Came = strings.FieldsFunc(out, func(r rune) bool { return r == 0 })
	}
	if s.Own, err = w.ChangesBetween(ctx, s.From, "HEAD", sinceLimit); err != nil {
		return Since{}, false, err
	}
	if s.Before, err = w.ChangesBetween(ctx, was, commit, sinceLimit); err != nil {
		return Since{}, false, err
	}
	// Git leaves no marks when it keeps one side whole, as when the other deleted the file or it is binary.
	s.Unmarked = slices.Clone(s.Conflicts)
	for _, c := range s.Own {
		if strings.Contains(c.Patch, "\n-<<<<<<< ") {
			s.Unmarked = slices.DeleteFunc(s.Unmarked, func(f string) bool { return f == c.Path || f == c.Previous })
		}
		s.Lines += c.Additions + c.Deletions
		if slices.Contains(s.Conflicts, c.Path) {
			s.Lines -= len(conflictMark.FindAllString(c.Patch, -1))
		}
	}
	for _, c := range s.Before {
		s.LinesBefore += c.Additions + c.Deletions
	}
	return s, true, nil
}

// conflictMark is a line of a diff that takes out one of the marks git puts around a conflict.
var conflictMark = regexp.MustCompile(`(?m)^-(?:<{7} .*|={7}|>{7} .*)$`)

// leftBase is the only commit where at left the base.
func (w Worktree) leftBase(ctx context.Context, at string) (string, error) {
	out, err := git(ctx, w.Dir, "merge-base", "--all", w.Base, at)
	if err != nil {
		return "", err
	}
	if out == "" || strings.Contains(out, "\n") {
		return "", fmt.Errorf("%s and %s have no single commit in common", w.Base, at)
	}
	return out, nil
}

// mergedAlone is the tree git makes of merging theirs into ours with nobody's help, and the files that conflict, which
// have both sides in it between marks where git can tell them apart.
func (w Worktree) mergedAlone(ctx context.Context, ours, theirs string) (string, []string, error) {
	cmd := exec.CommandContext(ctx, "git", "-c", "merge.conflictStyle=merge", "merge-tree", "--write-tree", "--name-only", "--no-messages", "-z", ours, theirs)
	cmd.Dir = w.Dir
	out, err := cmd.Output()
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1 || len(out) == 0) {
		return "", nil, fmt.Errorf("git merge-tree %s %s: %w", ours, theirs, err)
	}
	fields := strings.FieldsFunc(string(out), func(r rune) bool { return r == 0 })
	if len(fields) == 0 {
		return "", nil, fmt.Errorf("git merge-tree %s %s wrote no tree", ours, theirs)
	}
	return fields[0], fields[1:], nil
}
