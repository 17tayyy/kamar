package repo

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestASnapshotChangesOnlyWhenTheWorktreeDoes(t *testing.T) {
	ctx := context.Background()
	dir := source(t)
	w := Worktree{Dir: dir, Base: "main"}
	snap := func() string {
		t.Helper()
		s, err := w.Snapshot(ctx)
		if err != nil || s == "" {
			t.Fatalf("snapshot = %q, %v", s, err)
		}
		return s
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	first := snap()
	if again := snap(); again != first {
		t.Error("nothing changed, yet the snapshot did")
	}
	write("new.txt", "one\n")
	second := snap()
	if second == first {
		t.Error("a new file left the snapshot as it was")
	}
	write("new.txt", "two\n")
	third := snap()
	if third == second {
		t.Error("changing an untracked file left the snapshot as it was")
	}
	write(".gitignore", "ignored.txt\n")
	ignored := snap()
	write("ignored.txt", "x\n")
	if snap() != ignored {
		t.Error("an ignored file changed the snapshot")
	}
	if got := run(t, dir, "git", "status", "--porcelain"); got != "?? .gitignore\n?? new.txt" && got != "?? .gitignore\n?? new.txt\n" {
		t.Errorf("the snapshot touched the worktree's index: %q", got)
	}
}

func TestTheChangesBetweenTwoSnapshotsNameEachFileAsItIs(t *testing.T) {
	ctx := context.Background()
	dir := source(t)
	w := Worktree{Dir: dir}
	run(t, dir, "git", "config", "diff.noprefix", "true")
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("gone.txt", "a\nb\n")
	write("old name.txt", "one\ntwo\nthree\n")
	before, err := w.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	write("README.md", "hello\nthere\n")
	write("año nuevo.txt", "new\n")
	write("tab\tand \"quotes\".txt", "odd\n")
	run(t, dir, "mv", "old name.txt", "new name.txt")
	run(t, dir, "rm", "gone.txt")
	after, err := w.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	files, err := w.ChangesBetween(ctx, before, after, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range files {
		got = append(got, fmt.Sprintf("%s %s %q +%d-%d", f.Status, f.Path, f.Previous, f.Additions, f.Deletions))
	}
	slices.Sort(got)
	want := []string{
		`added año nuevo.txt "" +1-0`,
		"added tab\tand \"quotes\".txt \"\" +1-0",
		`modified README.md "" +1-0`,
		`removed gone.txt "" +0-2`,
		`renamed new name.txt "old name.txt" +0-0`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("changes:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestTheChangesPastTheLimitsAreOnlyCounted(t *testing.T) {
	ctx := context.Background()
	dir := source(t)
	w := Worktree{Dir: dir}
	write := func(name, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	snap := func() string {
		t.Helper()
		s, err := w.Snapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	lines := func(from, to int) string {
		var b strings.Builder
		for i := from; i <= to; i++ {
			fmt.Fprintf(&b, "line %d\n", i)
		}
		return b.String()
	}
	write("c old.txt", lines(1, 40))
	before := snap()
	write("*.txt", "a star\n")
	write("a big.txt", strings.Repeat("a long line of a file that takes more than the limit\n", 4000))
	write("b long.txt", strings.Repeat("x", 200<<10)+"\nshort\n")
	run(t, dir, "mv", "c old.txt", "c new.txt")
	write("c new.txt", "first\n"+lines(1, 39)+"last\n")
	after := snap()
	brief := func(changes []Change) (out []string) {
		for _, c := range changes {
			s := fmt.Sprintf("%s %s +%d-%d", c.Status, c.Path, c.Additions, c.Deletions)
			if c.Patch != "" {
				s += fmt.Sprintf(" %d hunks", strings.Count("\n"+c.Patch, "\n@@ "))
			}
			out = append(out, s)
		}
		return out
	}
	want := []string{"added *.txt +1-0 1 hunks", "added a big.txt +4000-0", "added b long.txt +2-0", "renamed c new.txt +2-1 2 hunks"}
	changes, more, err := w.ChangesUpTo(ctx, before, after, 4, 100<<10)
	if err != nil || more != 0 || !slices.Equal(brief(changes), want) {
		t.Errorf("changes = %q and %d more, %v; want %q", brief(changes), more, err, want)
	}
	if all, err := w.ChangesBetween(ctx, before, after, 100<<10); err != nil || !slices.Equal(brief(all), want) {
		t.Errorf("between them = %q, %v", brief(all), err)
	}

	for i := range 500 {
		write(fmt.Sprintf("deps/%03d.js", i), "x\n")
	}
	changes, more, err = w.ChangesUpTo(ctx, before, snap(), 10, 100<<10)
	if err != nil || len(changes) != 10 || more != 494 || !slices.Equal(brief(changes[:4]), want) || changes[9].Path != "deps/005.js" {
		t.Errorf("of 504 files it gave %q and %d more, %v", brief(changes), more, err)
	}
	if changes, more, err := w.ChangesUpTo(ctx, after, after, 10, 1); err != nil || len(changes) != 0 || more != 0 {
		t.Errorf("with nothing changed it gave %v and %d more, %v", changes, more, err)
	}
	if _, _, err := w.ChangesUpTo(ctx, before, "0123456789012345678901234567890123456789", 10, 1); err == nil {
		t.Error("with a tree that is not there it gave no error")
	}
}
