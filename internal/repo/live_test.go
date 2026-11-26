package repo

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLiveIsWhatTheWorktreeChangesNowTheFilesWrittenLastFirst(t *testing.T) {
	ctx := context.Background()
	dir := source(t)
	write := func(name, text string, at time.Time) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	run(t, dir, "git", "switch", "--quiet", "-c", "work")
	base := time.Now().Add(-time.Hour).Truncate(time.Second)
	write("done.go", "package done\n", base)
	run(t, dir, "git", "add", "done.go")
	run(t, dir, "git", "commit", "--quiet", "-m", "Start the work")
	write("README.md", "hello\nchanged\n", base.Add(time.Minute))
	write("new.go", "package x\n\nfunc X() {}", base.Add(3*time.Minute))
	write("image.png", "\x89PNG\x00\x01\x02", base.Add(2*time.Minute))
	write("huge.txt", strings.Repeat("a line\n", 400), base.Add(4*time.Minute))

	now, err := Worktree{Dir: dir, Base: "main"}.Live(ctx, 1000)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	byPath := map[string]Touched{}
	for _, f := range now.Files {
		order = append(order, f.Path)
		byPath[f.Path] = f
	}
	if got := strings.Join(order, " "); got != "huge.txt new.go image.png README.md done.go" {
		t.Fatalf("files = %s", got)
	}
	if f := byPath["new.go"]; f.Status != "added" || f.Additions != 3 || f.Patch != "@@ -0,0 +1,3 @@\n+package x\n+\n+func X() {}\n\\ No newline at end of file" ||
		!f.At.Equal(base.Add(3*time.Minute)) {
		t.Errorf("the new file = %+v", f)
	}
	if f := byPath["huge.txt"]; f.Status != "added" || f.Additions != 400 || f.Patch != "" {
		t.Errorf("a new file bigger than the limit = %+v", f)
	}
	if f := byPath["image.png"]; f.Status != "added" || f.Patch != "" || f.Additions != 0 {
		t.Errorf("a binary file = %+v", f)
	}
	if f := byPath["README.md"]; f.Status != "modified" || f.Additions != 1 || !strings.Contains(f.Patch, "+changed") {
		t.Errorf("a changed file = %+v", f)
	}
	if f := byPath["done.go"]; f.Status != "added" || !strings.Contains(f.Patch, "+package done") {
		t.Errorf("a committed file = %+v", f)
	}
	if len(now.Commits) != 1 || now.Commits[0].Subject != "Start the work" {
		t.Errorf("commits = %+v", now.Commits)
	}

	small, err := Worktree{Dir: dir, Base: "main"}.Live(ctx, 120)
	if err != nil {
		t.Fatal(err)
	}
	used := 0
	for _, f := range small.Files {
		used += len(f.Patch)
	}
	if used > 120 || small.Files[1].Patch == "" || small.Files[4].Patch != "" || small.Files[4].Additions != 1 {
		t.Errorf("with a limit of 120 bytes the diffs take %d: %+v", used, small.Files)
	}
}

func TestLiveOfAWorktreeThatChangesNothing(t *testing.T) {
	dir := source(t)
	now, err := Worktree{Dir: dir, Base: "main"}.Live(context.Background(), 1<<20)
	if err != nil || len(now.Files) != 0 || now.Files == nil || now.Commits == nil {
		t.Errorf("Live = %+v, %v", now, err)
	}
}

func TestLiveKeepsTheNewFilesWrittenLast(t *testing.T) {
	dir := source(t)
	old := time.Now().Add(-time.Hour)
	for i := range liveUntracked + 20 {
		path := filepath.Join(dir, fmt.Sprintf("a%03d.txt", i))
		os.WriteFile(path, []byte("x\n"), 0o644)
		os.Chtimes(path, old, old)
	}
	last := filepath.Join(dir, "z-last.txt")
	os.WriteFile(last, []byte("newest\n"), 0o644)
	now, err := Worktree{Dir: dir, Base: "main"}.Live(context.Background(), 1<<20)
	if err != nil || len(now.Files) != liveUntracked || now.Files[0].Path != "z-last.txt" || now.Files[0].Patch == "" {
		t.Fatalf("%d files, first %+v, %v", len(now.Files), now.Files[0], err)
	}
}

func TestTheStampChangesOnlyWithWhatLiveReads(t *testing.T) {
	ctx := context.Background()
	dir := source(t)
	w := Worktree{Dir: dir, Base: "main"}
	stamp := func() string {
		t.Helper()
		s, err := w.Stamp(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	clean := stamp()
	if stamp() != clean {
		t.Fatal("the stamp of a worktree that did not change changed")
	}
	os.WriteFile(filepath.Join(dir, "new.txt"), []byte("a\n"), 0o644)
	added := stamp()
	if added == clean {
		t.Error("a new file did not change the stamp")
	}
	os.WriteFile(filepath.Join(dir, "new.txt"), []byte("ab\n"), 0o644)
	if stamp() == added {
		t.Error("a new file that grew did not change the stamp")
	}
	os.WriteFile(filepath.Join(dir, "README.md"), []byte("changed\n"), 0o644)
	edited := stamp()
	run(t, dir, "git", "add", ".")
	run(t, dir, "git", "commit", "--quiet", "-m", "more")
	if s := stamp(); s == edited || s == clean {
		t.Error("a commit did not change the stamp")
	}
}
