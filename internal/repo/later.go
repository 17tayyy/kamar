package repo

import (
	"cmp"
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Later is a commit that came into a branch after another: Touches says it changed or removed lines that one wrote.
type Later struct {
	SHA     string
	At      time.Time
	Subject string
	Body    string
	Touches bool
}

// ErrNotInBranch is After's for a commit that is not in the branch, which may no longer be there.
var ErrNotInBranch = errors.New("the commit is not in its branch on origin")

// After are the commits that came into branch on origin after commit and until a time, oldest first, a merge as one
// with all it brought. The lines a commit wrote are those git blame gives it, or the commits it merged, and they are
// followed through renames.
func (c Clone) After(ctx context.Context, commit, branch string, until time.Time) ([]Later, error) {
	tip, err := c.Resolve(ctx, "origin/"+branch)
	if err != nil || !c.Contains(ctx, tip, commit) {
		// A cancelled git says nothing of the branch.
		return nil, cmp.Or(ctx.Err(), ErrNotInBranch)
	}
	before, err := git(ctx, c.Dir, "rev-parse", "--verify", commit+"^1")
	if err != nil {
		return nil, err
	}
	out, err := git(ctx, c.Dir, "rev-list", commit, "^"+before)
	if err != nil {
		return nil, err
	}
	wrote := strings.Fields(out)
	files, err := c.ChangedFiles(ctx, before, commit)
	if err != nil {
		return nil, err
	}
	out, err = git(ctx, c.Dir, "-c", "core.quotePath=false", "log", "--first-parent", "--diff-merges=first-parent", "--reverse", "-M",
		"--until="+until.Format(time.RFC3339), "--name-status", "--format=%x01%H%x00%cI%x00%s%x00%b%x00", commit+".."+tip)
	if err != nil {
		return nil, err
	}
	var later []Later
	for _, rec := range strings.Split(out, "\x01") {
		f := strings.SplitN(rec, "\x00", 5)
		if len(f) < 5 {
			continue
		}
		at, err := time.Parse(time.RFC3339, f[1])
		if err != nil {
			return nil, err
		}
		if at.After(until) {
			continue
		}
		l := Later{SHA: f[0], At: at, Subject: f[2], Body: strings.TrimSpace(f[3])}
		var paths []string
		for _, line := range strings.Split(f[4], "\n") {
			s := strings.Split(line, "\t")
			if len(s) < 2 {
				continue
			}
			from, to := headerPath(s[1], ""), headerPath(s[len(s)-1], "")
			if !slices.Contains(files, from) {
				continue
			}
			paths = append(paths, from)
			if to != from {
				files = append(files, to)
				paths = append(paths, to)
			}
		}
		if len(paths) > 0 {
			if l.Touches, err = c.touches(ctx, l.SHA, before, wrote, paths); err != nil {
				return nil, err
			}
		}
		later = append(later, l)
	}
	return later, nil
}

var oldSide = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+`)

// touches says whether commit changed or removed, in the files at paths, a line that one of wrote, which came after
// before, had written.
func (c Clone) touches(ctx context.Context, commit, before string, wrote, paths []string) (bool, error) {
	out, err := git(ctx, c.Dir, append([]string{"-c", "core.quotePath=false", "diff", "--unified=0", "--no-color", "--no-ext-diff", "--ignore-submodules", "-M",
		commit + "^1", commit, "--"}, paths...)...)
	if err != nil {
		return false, err
	}
	gone := map[string][]string{}
	path, inHunk := "", false
	for _, l := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(l, "diff --git "):
			path, inHunk = "", false
		case !inHunk && strings.HasPrefix(l, "--- "):
			path = strings.TrimPrefix(headerPath(l, "--- "), "a/")
		default:
			m := oldSide.FindStringSubmatch(l)
			if m == nil {
				continue
			}
			inHunk = true
			n := 1
			if m[2] != "" {
				n, _ = strconv.Atoi(m[2])
			}
			if n > 0 && path != "/dev/null" {
				gone[path] = append(gone[path], "-L", m[1]+",+"+strconv.Itoa(n))
			}
		}
	}
	for path, lines := range gone {
		out, err := git(ctx, c.Dir, append(append([]string{"blame", "--porcelain"}, lines...), before+".."+commit+"^1", "--", path)...)
		if err != nil {
			return false, err
		}
		for _, l := range strings.Split(out, "\n") {
			if sha, _, ok := strings.Cut(l, " "); ok && slices.Contains(wrote, sha) {
				return true, nil
			}
		}
	}
	return false, nil
}
