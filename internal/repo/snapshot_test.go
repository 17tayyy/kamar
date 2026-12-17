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
