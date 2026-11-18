package repo

import (
	"context"
	"os"
	"path/filepath"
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
