package repo

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func commit(t *testing.T, dir, name, content string) string {
	t.Helper()
	write(t, dir, name, content)
	run(t, dir, "git", "add", ".")
	run(t, dir, "git", "commit", "--quiet", "-m", "change "+name)
	return run(t, dir, "git", "rev-parse", "HEAD")
}

// onABranch is a repository on a branch from main, whose one commit changes b in list.txt.
func onABranch(t *testing.T) (Worktree, string) {
	t.Helper()
	dir := source(t)
	commit(t, dir, "list.txt", "a\nb\nc\nd\ne\nf\n")
	run(t, dir, "git", "checkout", "--quiet", "-b", "work")
	at := commit(t, dir, "list.txt", "a\nb\nsum\nmean\nc\nd\ne\nf\n")
	return Worktree{Dir: dir, Branch: "work", Base: "main"}, at
}

func paths(cs []Change) []string {
	var ps []string
	for _, c := range cs {
		ps = append(ps, c.Path)
	}
	return ps
}

func TestWhatABranchChangedSinceACommitLeavesOutWhatCameFromItsBase(t *testing.T) {
	ctx := context.Background()
	w, at := onABranch(t)
	run(t, w.Dir, "git", "checkout", "--quiet", "main")
	base := commit(t, w.Dir, "other.txt", "one\ntwo\n")
	run(t, w.Dir, "git", "checkout", "--quiet", "work")
	run(t, w.Dir, "git", "merge", "--quiet", "--no-edit", "main")
	s, ok, err := w.Since(ctx, at)
	if err != nil || !ok || s.Merged != base || len(s.Own) != 0 || s.Lines != 0 || s.LinesBefore != 2 || !slices.Equal(s.Came, []string{"other.txt"}) || len(s.Conflicts) != 0 {
		t.Errorf("after a clean merge = %+v, %v, %v", s, ok, err)
	}
	commit(t, w.Dir, "list_test.txt", "checks\n")
	if s, ok, err = w.Since(ctx, at); err != nil || !ok || !slices.Equal(paths(s.Own), []string{"list_test.txt"}) || s.Lines != 1 {
		t.Errorf("after a commit on the merge = %+v, %v, %v", s, ok, err)
	}
}

func TestWhatABranchChangedSinceACommitWithNothingFromItsBase(t *testing.T) {
	w, at := onABranch(t)
	commit(t, w.Dir, "list.txt", "a\nb\nsum\nc\nd\ne\nf\n")
	s, ok, err := w.Since(context.Background(), at)
	if err != nil || !ok || s.From != at || s.Merged != "" || s.Came != nil || s.Lines != 1 || !slices.Equal(paths(s.Before), []string{"list.txt"}) {
		t.Errorf("Since = %+v, %v, %v", s, ok, err)
	}
}

func TestWhatAConflictLostShowsInWhatTheBranchChangedSince(t *testing.T) {
	for _, tc := range []struct {
		name, resolved string
		lines          int
		lost           bool
	}{
		{name: "both sides kept", resolved: "a\nb\nsum\nmean\nmax\nc\nd\ne\nf\n"},
		{name: "one of the lines lost", resolved: "a\nb\nsum\nmax\nc\nd\ne\nf\n", lines: 1, lost: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, at := onABranch(t)
			run(t, w.Dir, "git", "checkout", "--quiet", "main")
			commit(t, w.Dir, "list.txt", "a\nb\nmax\nc\nd\ne\nf\n")
			run(t, w.Dir, "git", "checkout", "--quiet", "work")
			run(t, w.Dir, "sh", "-c", "git merge --quiet --no-edit main || true")
			commit(t, w.Dir, "list.txt", tc.resolved)
			// The user's own style for conflicts, with the lines both sides came from, changes nothing.
			run(t, w.Dir, "git", "config", "merge.conflictStyle", "diff3")
			s, ok, err := w.Since(context.Background(), at)
			if err != nil || !ok || !slices.Equal(s.Conflicts, []string{"list.txt"}) || s.Lines != tc.lines {
				t.Fatalf("Since = %+v, %v, %v", s, ok, err)
			}
			diff := run(t, w.Dir, "git", "diff", s.From+"..HEAD")
			if !strings.Contains(diff, "-<<<<<<<") || strings.Contains(diff, "\n-mean") != tc.lost {
				t.Errorf("the diff since the commit:\n%s", diff)
			}
		})
	}
}

func TestAConflictWithNoMarksIsToldApart(t *testing.T) {
	const long = "1\n2\n3\n4\n5\n6\n7\n8\n"
	for _, tc := range []struct {
		name, file, had, ours, theirs string
		unmarked                      []string
	}{
		{name: "deleted here and changed in the base", file: "a.txt", had: "a\n", ours: "rm a.txt", theirs: "echo b >> a.txt", unmarked: []string{"a.txt"}},
		{name: "changed here and deleted in the base", file: "a.txt", had: "a\n", ours: "echo b >> a.txt", theirs: "rm a.txt", unmarked: []string{"a.txt"}},
		{name: "binary", file: "a.bin", had: "a\x00", ours: "printf 'b\\0' > a.bin", theirs: "printf 'c\\0' > a.bin", unmarked: []string{"a.bin"}},
		{name: "git told to show it as binary", file: "a.lock", had: "a\n", ours: "echo b > a.lock; echo '*.lock -diff' > .gitattributes", theirs: "echo c > a.lock", unmarked: []string{"a.lock"}},
		{name: "renamed by each side", file: "a.txt", had: long, ours: "mv a.txt b.txt", theirs: "mv a.txt c.txt", unmarked: []string{"a.txt", "b.txt", "c.txt"}},
		{name: "marked", file: "dir/a [1].txt", had: "a\n", ours: "echo b > dir/*.txt", theirs: "echo c > dir/*.txt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := source(t)
			does := func(script string) string {
				run(t, dir, "sh", "-c", script)
				run(t, dir, "git", "add", "--all")
				run(t, dir, "git", "commit", "--quiet", "-m", "change")
				return run(t, dir, "git", "rev-parse", "HEAD")
			}
			if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(tc.file)), 0o755); err != nil {
				t.Fatal(err)
			}
			commit(t, dir, tc.file, tc.had)
			run(t, dir, "git", "checkout", "--quiet", "-b", "work")
			at := does(tc.ours)
			run(t, dir, "git", "checkout", "--quiet", "main")
			does(tc.theirs)
			run(t, dir, "git", "checkout", "--quiet", "work")
			run(t, dir, "sh", "-c", "git merge --quiet --no-edit main || git add --all && git commit --quiet -m merge")
			s, ok, err := Worktree{Dir: dir, Branch: "work", Base: "main"}.Since(context.Background(), at)
			slices.Sort(s.Unmarked)
			if err != nil || !ok || len(s.Conflicts) == 0 || !slices.Equal(s.Unmarked, tc.unmarked) {
				t.Errorf("Since = %+v, %v, %v", s, ok, err)
			}
		})
	}
}

func TestACommitARewrittenBranchNoLongerHasSaysNothing(t *testing.T) {
	w, at := onABranch(t)
	run(t, w.Dir, "git", "commit", "--quiet", "--amend", "-m", "again")
	for _, commit := range []string{at, strings.Repeat("0", 40)} {
		if s, ok, err := w.Since(context.Background(), commit); ok || err != nil {
			t.Errorf("Since(%s) = %+v, %v, %v", commit, s, ok, err)
		}
	}
}
