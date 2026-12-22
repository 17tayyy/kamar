package repo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func source(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run(t, dir, "git", "init", "--quiet", "--initial-branch=main")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "git", "add", ".")
	run(t, dir, "git", "commit", "--quiet", "-m", "init")
	return dir
}

func TestACloneWorksOnItsOwnBranchAndCannotPush(t *testing.T) {
	ctx := context.Background()
	src := source(t)
	data := t.TempDir()
	c, err := Sync(ctx, src, filepath.Join(data, "repos", Name(src)), "")
	if err != nil {
		t.Fatal(err)
	}
	if got := run(t, c.Dir, "git", "remote", "get-url", "--push", "origin"); got != noPush {
		t.Errorf("the clone pushes to %q", got)
	}
	base, err := c.DefaultBranch(ctx)
	if err != nil || base != "main" {
		t.Fatalf("DefaultBranch = %q, %v", base, err)
	}
	w, err := c.AddWorktree(ctx, filepath.Join(data, "worktrees", "t1"), "kamar/t1", base)
	if err != nil {
		t.Fatal(err)
	}
	if dirty, err := w.Dirty(ctx); err != nil || dirty {
		t.Errorf("a new worktree is dirty: %v %v", dirty, err)
	}
	if err := os.WriteFile(filepath.Join(w.Dir, "new.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if dirty, _ := w.Dirty(ctx); !dirty {
		t.Error("a new file does not make the worktree dirty")
	}
	if err := w.CommitAll(ctx, Identity{Name: "Ada", Email: "ada@example.com"}, "add new.txt"); err != nil {
		t.Fatal(err)
	}
	if got := run(t, w.Dir, "git", "log", "-1", "--format=%an <%ae> %cn <%ce>"); got != "Ada <ada@example.com> Ada <ada@example.com>" {
		t.Errorf("committed as %s", got)
	}
	if commits, err := w.Commits(ctx); err != nil || !slices.Equal(commits, []string{"add new.txt"}) {
		t.Errorf("Commits = %v, %v", commits, err)
	}
	if stat, _ := w.DiffStat(ctx); !strings.Contains(stat, "1 file changed") {
		t.Errorf("DiffStat = %q", stat)
	}
	if out, err := exec.Command("git", "-C", w.Dir, "push", "origin", "kamar/t1").CombinedOutput(); err == nil {
		t.Errorf("an agent could push from the worktree:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(src, "new.txt")); err == nil {
		t.Error("the work reached the user's checkout")
	}
	if branches := run(t, src, "git", "branch", "--list", "kamar/*"); branches != "" {
		t.Errorf("the user's checkout got branches: %s", branches)
	}
	head, err := w.Head(ctx)
	if err != nil || len(head) != 40 {
		t.Fatalf("Head = %q, %v", head, err)
	}
	os.WriteFile(filepath.Join(w.Dir, "README.md"), []byte("changed\n"), 0o644)
	os.WriteFile(filepath.Join(w.Dir, "stray.txt"), []byte("x\n"), 0o644)
	if err := w.Restore(ctx, head); err != nil {
		t.Fatal(err)
	}
	if dirty, _ := w.Dirty(ctx); dirty {
		t.Error("Restore left changes behind")
	}
	bare := filepath.Join(t.TempDir(), "upstream.git")
	run(t, data, "git", "init", "--quiet", "--bare", bare)
	if err := w.Push(ctx, bare, "a-token"); err != nil {
		t.Fatal(err)
	}
	if got := run(t, bare, "git", "log", "-1", "--format=%s", "kamar/t1"); got != "add new.txt" {
		t.Errorf("the upstream's kamar/t1 is at %q", got)
	}
	if err := c.RemoveWorktree(ctx, w); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(w.Dir); err == nil {
		t.Error("the worktree is still there")
	}
	if got := run(t, c.Dir, "git", "branch", "--list", "kamar/t1"); got == "" {
		t.Error("removing the worktree deleted its branch")
	}
}

func TestAPullRequestIsReadInADetachedWorktree(t *testing.T) {
	ctx := context.Background()
	src := source(t)
	run(t, src, "git", "switch", "--quiet", "-c", "feature")
	os.WriteFile(filepath.Join(src, "feature.txt"), []byte("x\n"), 0o644)
	run(t, src, "git", "add", ".")
	run(t, src, "git", "commit", "--quiet", "-m", "feature")
	head := run(t, src, "git", "rev-parse", "HEAD")
	run(t, src, "git", "update-ref", "refs/pull/7/head", head)
	run(t, src, "git", "switch", "--quiet", "main")
	c, err := Sync(ctx, src, filepath.Join(t.TempDir(), "api"), "")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Fetch(ctx, src, "", "+refs/pull/7/head:refs/kamar/pull/7"); err != nil {
		t.Fatal(err)
	}
	w, err := c.AddDetached(ctx, filepath.Join(t.TempDir(), "pull-7"), "refs/kamar/pull/7")
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := w.Head(ctx); got != head {
		t.Errorf("the worktree is at %s, not %s", got, head)
	}
	if _, err := os.Stat(filepath.Join(w.Dir, "feature.txt")); err != nil {
		t.Error("the pull request's file is not in the worktree")
	}
	if err := c.RemoveWorktree(ctx, w); err != nil {
		t.Fatal(err)
	}
}

func TestSyncFetchesWhatTheSourceGotSince(t *testing.T) {
	ctx := context.Background()
	src := source(t)
	dir := filepath.Join(t.TempDir(), "api")
	if _, err := Sync(ctx, src, dir, ""); err != nil {
		t.Fatal(err)
	}
	run(t, src, "git", "commit", "--quiet", "--allow-empty", "-m", "later")
	if _, err := Sync(ctx, src, dir, ""); err != nil {
		t.Fatal(err)
	}
	if got := run(t, dir, "git", "log", "-1", "--format=%s", "origin/main"); got != "later" {
		t.Errorf("origin/main is at %q", got)
	}
	if got := run(t, dir, "git", "remote", "get-url", "--push", "origin"); got != noPush {
		t.Errorf("a second sync left the clone pushing to %q", got)
	}
	// The worktrees Claude Code makes for subagents are ignored, said once however many syncs.
	if data, err := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude")); err != nil || strings.Count(string(data), agentWorktrees+"\n") != 1 {
		t.Errorf("the clone ignores %q, %v", data, err)
	}
}

func TestName(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/acme/api.git": "api",
		"git@github.com:acme/web.git":     "web",
		"/home/me/code/wong/":             "wong",
		"/":                               "repo",
		"weird name":                      "weird-name",
	} {
		if got := Name(in); got != want {
			t.Errorf("Name(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestThePushHelperGivesTheTokenFromTheEnvironment(t *testing.T) {
	cmd := exec.Command("git", "-c", "credential.helper=", "-c", "credential.helper="+pushHelper, "credential", "fill")
	cmd.Env = append(os.Environ(), "KAMAR_PUSH_TOKEN=s3cret", "GIT_TERMINAL_PROMPT=0")
	cmd.Stdin = strings.NewReader("protocol=https\nhost=github.com\n\n")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "username=x-access-token\n") || !strings.Contains(string(out), "password=s3cret\n") {
		t.Errorf("git would push with:\n%s", out)
	}
	if strings.Contains(pushHelper, "s3cret") {
		t.Error("the token is in the helper")
	}
}

func TestTagsAndWhatTheyContain(t *testing.T) {
	ctx := context.Background()
	src := source(t)
	first := run(t, src, "git", "rev-parse", "HEAD")
	run(t, src, "git", "tag", "v1.0.0")
	run(t, src, "git", "commit", "--quiet", "--allow-empty", "-m", "later")
	later := run(t, src, "git", "rev-parse", "HEAD")
	run(t, src, "git", "tag", "-a", "v1.1.0", "-m", "release")
	run(t, src, "git", "tag", "other")
	c, err := Sync(ctx, src, filepath.Join(t.TempDir(), "api"), "")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Fetch(ctx, src, "", "+refs/tags/*:refs/tags/*"); err != nil {
		t.Fatal(err)
	}
	tags, err := c.Tags(ctx, "v*")
	if err != nil || len(tags) != 2 || tags[0].Name != "v1.0.0" || tags[1].Name != "v1.1.0" || tags[1].SHA != later || tags[0].At.IsZero() {
		t.Fatalf("Tags = %+v, %v", tags, err)
	}
	if !c.Contains(ctx, "v1.1.0", first) || c.Contains(ctx, "v1.0.0", later) || c.Contains(ctx, "v1.1.0", "0000000000000000000000000000000000000000") {
		t.Error("Contains is wrong")
	}
}

func TestBranchesAndWhatTheyHave(t *testing.T) {
	ctx := context.Background()
	src := source(t)
	run(t, src, "git", "checkout", "--quiet", "-b", "retry-webhooks")
	os.WriteFile(filepath.Join(src, "retry.go"), []byte("package x\n\nfunc Retry() {}\n"), 0o644)
	run(t, src, "git", "add", ".")
	run(t, src, "git", "commit", "--quiet", "-m", "Retry webhooks that time out")
	run(t, src, "git", "checkout", "--quiet", "main")
	branches, err := Branches(ctx, src, 10)
	i := slices.IndexFunc(branches, func(b Branch) bool { return b.Name == "retry-webhooks" })
	if err != nil || len(branches) != 2 || i < 0 || branches[i].Subject != "Retry webhooks that time out" || branches[i].When.IsZero() {
		t.Fatalf("Branches = %+v, %v", branches, err)
	}
	commits, stat, err := BranchSummary(ctx, src, "main", "retry-webhooks", 10)
	if err != nil || len(commits) != 1 || !strings.Contains(commits[0], "Retry webhooks that time out (t, ") || !strings.Contains(stat, "1 file changed, 3 insertions") {
		t.Errorf("BranchSummary = %q, %q, %v", commits, stat, err)
	}
	if b := DefaultBranchOf(ctx, src); b != "main" {
		t.Errorf("DefaultBranchOf = %q", b)
	}
}

func TestTheCommitsBetweenTwoReleases(t *testing.T) {
	dir := source(t)
	run(t, dir, "git", "tag", "v1")
	for _, m := range []string{"fix: the header", "feat: dark mode\n\nFor the night."} {
		run(t, dir, "git", "commit", "--quiet", "--allow-empty", "-m", m)
		if strings.HasPrefix(m, "fix") {
			// A tag of a build in between, which is no release.
			run(t, dir, "git", "tag", "build-abc1234")
		}
	}
	run(t, dir, "git", "tag", "v2")
	c := Clone{Dir: dir}
	for _, from := range []string{"v1", ""} {
		got, err := c.Commits(context.Background(), from, "v2", "v*", 50)
		if err != nil || len(got) != 2 || got[0].Subject != "feat: dark mode" || got[0].Body != "For the night." || got[1].Subject != "fix: the header" ||
			got[0].Author != "t" || got[0].SHA == "" {
			t.Errorf("from %q: %+v, %v", from, got, err)
		}
	}
	if got, _ := c.Commits(context.Background(), "", "v2", "", 50); len(got) != 1 {
		t.Errorf("with no pattern, from the tag before whatever it is: %+v", got)
	}
	if first, _ := c.Commits(context.Background(), "", "v1", "v*", 50); len(first) != 1 || first[0].Subject != "init" {
		t.Errorf("the first release: %+v", first)
	}
}

func TestTheBranchsCommitsAndChangesFileByFile(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Ann", "GIT_AUTHOR_EMAIL=a@a", "GIT_COMMITTER_NAME=Ann", "GIT_COMMITTER_EMAIL=a@a")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "--quiet", "--initial-branch=main")
	os.WriteFile(filepath.Join(dir, "old.go"), []byte("package a\n\nfunc A() {}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "gone.txt"), []byte("bye\n"), 0o644)
	run("add", ".")
	run("commit", "--quiet", "-m", "init")
	run("checkout", "--quiet", "-b", "work")
	run("mv", "old.go", "new.go")
	os.WriteFile(filepath.Join(dir, "new.go"), []byte("package a\n\nfunc A() {}\n\nfunc B() {}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "added.go"), []byte("package a\n"), 0o644)
	run("rm", "--quiet", "gone.txt")
	run("add", ".")
	run("commit", "--quiet", "-m", "move and add")
	w := Worktree{Dir: dir, Base: "main"}
	log, err := w.Log(context.Background())
	if err != nil || len(log) != 1 || log[0].Subject != "move and add" || log[0].Author != "Ann" || len(log[0].SHA) != 40 {
		t.Fatalf("Log = %+v, %v", log, err)
	}
	changes, err := w.Changes(context.Background(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Change{}
	for _, c := range changes {
		by[c.Path] = c
	}
	if c := by["new.go"]; c.Status != "renamed" || c.Previous != "old.go" || c.Additions != 2 || !strings.HasPrefix(c.Patch, "@@") {
		t.Errorf("the renamed file = %+v", c)
	}
	if c := by["added.go"]; c.Status != "added" || c.Additions != 1 {
		t.Errorf("the added file = %+v", c)
	}
	if c := by["gone.txt"]; c.Status != "removed" || c.Deletions != 1 {
		t.Errorf("the removed file = %+v", c)
	}
	if small, _ := w.Changes(context.Background(), 10); small[0].Patch != "" && small[1].Patch != "" {
		t.Error("diffs past the limit were kept")
	}
	lines, err := w.ChangedLines(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	has := func(path string, first, last int) bool {
		return slices.ContainsFunc(lines[path], func(l Lines) bool { return l.Has(first, last) })
	}
	for _, c := range []struct {
		path        string
		first, last int
		want        bool
	}{
		{"new.go", 4, 4, true}, {"new.go", 5, 5, true}, {"new.go", 1, 1, false}, {"new.go", 2, 3, false}, {"new.go", 1, 4, true},
		{"added.go", 1, 1, true}, {"added.go", 2, 2, false},
		{"gone.txt", 1, 1, true},
		{"old.go", 1, 1, false}, {"README.md", 1, 1, false},
	} {
		if got := has(c.path, c.first, c.last); got != c.want {
			t.Errorf("%s:%d-%d in the diff = %v, want %v (%+v)", c.path, c.first, c.last, got, c.want, lines)
		}
	}
}

func TestTheLinesAHunkTakesIn(t *testing.T) {
	got := parseChangedLines("diff --git a/x.go b/x.go\n--- a/x.go\n+++ b/x.go\n@@ -3 +3 @@\n-a\n+b\n@@ -9,2 +8,0 @@\n-c\n-d\n" +
		"@@ -20,0 +20,2 @@\n+++ b/not-a-file\n+e\n")
	want := []Lines{{3, 3}, {9, 8}, {20, 21}}
	if !slices.Equal(got["x.go"], want) || len(got) != 1 {
		t.Errorf("lines = %+v, want x.go %+v", got, want)
	}
	if !(Lines{9, 8}).Has(8, 8) || !(Lines{9, 8}).Has(9, 9) || (Lines{9, 8}).Has(10, 12) {
		t.Error("a place of removed lines does not take in the lines beside it")
	}
}

func TestWhatASessionLeftUncommittedIsAmongItsChanges(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	run("init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a\n"), 0o644)
	run("add", ".")
	run("commit", "-qm", "init")
	run("checkout", "-qb", "work")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a\nchanged\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "new.txt"), []byte("new\n"), 0o644)
	changes, err := (Worktree{Dir: dir, Base: "main"}).WorkingChanges(ctx, 1<<20)
	if err != nil || len(changes) != 2 || changes[0].Path != "a.txt" || changes[1].Path != "new.txt" || changes[1].Status != "added" {
		t.Fatalf("changes = %+v, %v", changes, err)
	}
}

func TestPushingAWorktreeThatIsNotHereSaysSo(t *testing.T) {
	w := Worktree{Dir: filepath.Join(t.TempDir(), "gone"), Branch: "kamar/1"}
	err := w.Push(context.Background(), "https://github.com/acme/api.git", "")
	if err == nil || !strings.Contains(err.Error(), "is not on this computer") {
		t.Errorf("Push = %v", err)
	}
}

func TestConflictsListsTheFilesBothSidesChangedApart(t *testing.T) {
	ctx := context.Background()
	src := source(t)
	write := func(file, text string) {
		if err := os.WriteFile(filepath.Join(src, file), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run(t, src, "git", "switch", "--quiet", "-c", "task")
	write("README.md", "hello from the task\n")
	write("task.go", "package task\n")
	run(t, src, "git", "add", ".")
	run(t, src, "git", "commit", "--quiet", "-m", "task")
	run(t, src, "git", "switch", "--quiet", "main")
	write("other.go", "package other\n")
	run(t, src, "git", "add", ".")
	run(t, src, "git", "commit", "--quiet", "-m", "other")
	clean := run(t, src, "git", "rev-parse", "HEAD")
	write("README.md", "hello from main\n")
	run(t, src, "git", "commit", "--quiet", "-am", "readme")
	c := Clone{Dir: src}
	if files, err := c.Conflicts(ctx, "task", clean); err != nil || len(files) != 0 {
		t.Errorf("a base that merges clean has conflicts: %v, %v", files, err)
	}
	if files, err := c.Conflicts(ctx, "task", "main"); err != nil || !slices.Equal(files, []string{"README.md"}) {
		t.Errorf("Conflicts = %v, %v", files, err)
	}
	if status := run(t, src, "git", "status", "--porcelain"); status != "" {
		t.Errorf("finding the conflicts left the clone changed: %q", status)
	}
	if _, err := c.Conflicts(ctx, "task", "nothing"); err == nil {
		t.Error("a commit that does not exist has no error")
	}
}

func TestTheLinesOfFilesWithAccentsAndSpaces(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Ann", "GIT_AUTHOR_EMAIL=a@a", "GIT_COMMITTER_NAME=Ann", "GIT_COMMITTER_EMAIL=a@a")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "--quiet", "--initial-branch=main")
	os.WriteFile(filepath.Join(dir, "café.go"), []byte("a\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "old name.go"), []byte("a\n"), 0o644)
	run("add", ".")
	run("commit", "--quiet", "-m", "init")
	run("checkout", "--quiet", "-b", "work")
	os.WriteFile(filepath.Join(dir, "café.go"), []byte("a\nb\n"), 0o644)
	run("mv", "old name.go", "new name.go")
	os.WriteFile(filepath.Join(dir, "new name.go"), []byte("a\nb\n"), 0o644)
	run("commit", "--quiet", "-am", "work")
	lines, err := Worktree{Dir: dir, Base: "main"}.ChangedLines(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := []Lines{{2, 2}}; !slices.Equal(lines["café.go"], want) || !slices.Equal(lines["new name.go"], want) || len(lines) != 2 {
		t.Errorf("lines = %+v", lines)
	}
	if got := parseChangedLines("diff --git \"a/caf\\303\\251.go\" \"b/caf\\303\\251.go\"\n--- \"a/caf\\303\\251.go\"\n+++ \"b/caf\\303\\251.go\"\n@@ -1,0 +2 @@\n+b\n"); !slices.Equal(got["café.go"], []Lines{{2, 2}}) {
		t.Errorf("a quoted path = %+v", got)
	}
}

func TestARebasedBranchIsPushedOverWhatKamarPushedOfIt(t *testing.T) {
	ctx := context.Background()
	src := source(t)
	data := t.TempDir()
	c, err := Sync(ctx, src, filepath.Join(data, "repos", Name(src)), "")
	if err != nil {
		t.Fatal(err)
	}
	w, err := c.AddWorktree(ctx, filepath.Join(data, "worktrees", "t1"), "kamar/t1", "main")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(w.Dir, "task.txt"), []byte("task\n"), 0o644)
	if err := w.CommitAll(ctx, Identity{Name: "Ada", Email: "ada@example.com"}, "add task.txt"); err != nil {
		t.Fatal(err)
	}
	bare := filepath.Join(t.TempDir(), "upstream.git")
	run(t, data, "git", "init", "--quiet", "--bare", bare)
	if err := w.Push(ctx, bare, ""); err != nil {
		t.Fatal(err)
	}
	first := run(t, w.Dir, "git", "rev-parse", "HEAD")
	// main moves on, and the task's agent rebases its branch on it: the branch no longer has what was pushed.
	os.WriteFile(filepath.Join(src, "main.txt"), []byte("main\n"), 0o644)
	run(t, src, "git", "add", ".")
	run(t, src, "git", "commit", "--quiet", "-m", "main moves on")
	run(t, w.Dir, "git", "fetch", "--quiet", "origin", "main")
	run(t, w.Dir, "git", "rebase", "--quiet", "origin/main")
	rebased := run(t, w.Dir, "git", "rev-parse", "HEAD")
	if rebased == first {
		t.Fatal("the rebase left the branch where it was")
	}
	if err := w.Push(ctx, bare, ""); err != nil {
		t.Fatalf("pushing the rebased branch: %v", err)
	}
	if got := run(t, bare, "git", "rev-parse", "kamar/t1"); got != rebased {
		t.Errorf("the upstream's kamar/t1 is at %s, not at the rebased %s", got, rebased)
	}
	// Somebody else pushes to the branch: kamar's next push does not take it away.
	other := filepath.Join(t.TempDir(), "other")
	run(t, data, "git", "clone", "--quiet", "--branch", "kamar/t1", bare, other)
	os.WriteFile(filepath.Join(other, "other.txt"), []byte("other\n"), 0o644)
	run(t, other, "git", "add", ".")
	run(t, other, "git", "commit", "--quiet", "-m", "somebody else's")
	run(t, other, "git", "push", "--quiet", "origin", "kamar/t1")
	theirs := run(t, other, "git", "rev-parse", "HEAD")
	run(t, w.Dir, "git", "commit", "--quiet", "--amend", "-m", "add task.txt again")
	short := run(t, other, "git", "rev-parse", "--short", "HEAD")
	if err := w.Push(ctx, bare, ""); err == nil || !strings.Contains(err.Error(), "kamar/t1 there has commits the branch lacks: "+short+" somebody else's") {
		t.Errorf("pushing over somebody else's push = %v", err)
	}
	if got := run(t, bare, "git", "rev-parse", "kamar/t1"); got != theirs {
		t.Errorf("the upstream's kamar/t1 is at %s, not at what somebody else pushed, %s", got, theirs)
	}
	if err := c.RemoveWorktree(ctx, w); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteBranch(ctx, "kamar/t1"); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", c.Dir, "rev-parse", "--verify", "--quiet", pushedRef("kamar/t1")).CombinedOutput(); err == nil {
		t.Errorf("deleting the branch kept the head kamar pushed of it: %s", out)
	}
}

func TestABranchThatGoesOnOnAnotherComputerIsPushedOverWhatTheFirstPushed(t *testing.T) {
	ctx := context.Background()
	upstream := filepath.Join(t.TempDir(), "upstream.git")
	run(t, filepath.Dir(upstream), "git", "clone", "--quiet", "--bare", source(t), upstream)
	clone := func() (Clone, string) {
		t.Helper()
		data := t.TempDir()
		c, err := Sync(ctx, upstream, filepath.Join(data, "repos", Name(upstream)), "")
		if err != nil {
			t.Fatal(err)
		}
		return c, filepath.Join(data, "worktrees", "t1")
	}
	commit := func(dir, file string) {
		t.Helper()
		os.WriteFile(filepath.Join(dir, file), []byte(file+"\n"), 0o644)
		run(t, dir, "git", "add", ".")
		run(t, dir, "git", "commit", "--quiet", "-m", "add "+file)
	}
	desk, dir := clone()
	first, err := desk.AddWorktree(ctx, dir, "kamar/t1", "main")
	if err != nil {
		t.Fatal(err)
	}
	commit(first.Dir, "desk.txt")
	if err := first.Push(ctx, upstream, ""); err != nil {
		t.Fatal(err)
	}
	pushed := run(t, first.Dir, "git", "rev-parse", "HEAD")

	laptop, dir := clone()
	second, published, err := laptop.AddPublished(ctx, dir, "kamar/t1", first.Base)
	if err != nil || !published {
		t.Fatalf("AddPublished = %v, %v", published, err)
	}
	if got := run(t, second.Dir, "git", "rev-parse", "HEAD"); got != pushed {
		t.Fatalf("it goes on from %s, not from the pushed %s", got, pushed)
	}
	if got := run(t, second.Dir, "git", "rev-parse", pushedRef("kamar/t1")); got != pushed {
		t.Errorf("its next push leases on %s, not on the pushed %s", got, pushed)
	}
	// The agent there rewrites the branch, as a rebase does: it no longer has the commit the first computer pushed.
	run(t, second.Dir, "git", "commit", "--quiet", "--amend", "-m", "add desk.txt, reworded")
	commit(second.Dir, "laptop.txt")
	if err := second.Push(ctx, upstream, ""); err != nil {
		t.Fatalf("pushing the rewritten branch from the second computer: %v", err)
	}
	rewritten := run(t, second.Dir, "git", "rev-parse", "HEAD")
	if got := run(t, upstream, "git", "rev-parse", "kamar/t1"); got != rewritten {
		t.Errorf("the upstream's kamar/t1 is at %s, not at %s", got, rewritten)
	}

	// On a third, somebody pushes after it took the branch: its push does not take that away.
	shelf, dir := clone()
	third, _, err := shelf.AddPublished(ctx, dir, "kamar/t1", first.Base)
	if err != nil {
		t.Fatal(err)
	}
	commit(second.Dir, "theirs.txt")
	run(t, second.Dir, "git", "push", "--quiet", upstream, "HEAD:refs/heads/kamar/t1")
	theirs := run(t, second.Dir, "git", "rev-parse", "HEAD")
	run(t, third.Dir, "git", "commit", "--quiet", "--amend", "-m", "add laptop.txt, reworded")
	if err := third.Push(ctx, upstream, ""); err == nil || !strings.Contains(err.Error(), "theirs.txt") {
		t.Errorf("pushing over somebody else's commit: %v", err)
	}
	if got := run(t, upstream, "git", "rev-parse", "kamar/t1"); got != theirs {
		t.Errorf("the upstream's kamar/t1 is at %s, not at the one somebody pushed, %s", got, theirs)
	}
}

func TestABranchPushedBeforeKamarKeptItsHeadLeasesOnWhatItPushed(t *testing.T) {
	ctx := context.Background()
	src := source(t)
	data := t.TempDir()
	c, err := Sync(ctx, src, filepath.Join(data, "repos", Name(src)), "")
	if err != nil {
		t.Fatal(err)
	}
	w, err := c.AddWorktree(ctx, filepath.Join(data, "worktrees", "t1"), "kamar/t1", "main")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(w.Dir, "task.txt"), []byte("task\n"), 0o644)
	run(t, w.Dir, "git", "add", ".")
	run(t, w.Dir, "git", "commit", "--quiet", "-m", "add task.txt")
	bare := filepath.Join(t.TempDir(), "upstream.git")
	run(t, data, "git", "init", "--quiet", "--bare", bare)
	// Pushed as kamar did before it kept the head it pushed.
	run(t, w.Dir, "git", "push", "--quiet", bare, "kamar/t1:kamar/t1")
	os.WriteFile(filepath.Join(src, "main.txt"), []byte("main\n"), 0o644)
	run(t, src, "git", "add", ".")
	run(t, src, "git", "commit", "--quiet", "-m", "main moves on")
	run(t, w.Dir, "git", "fetch", "--quiet", "origin", "main")
	run(t, w.Dir, "git", "rebase", "--quiet", "origin/main")
	rebased := run(t, w.Dir, "git", "rev-parse", "HEAD")
	if err := w.Push(ctx, bare, ""); err != nil {
		t.Fatalf("pushing the rebased branch: %v", err)
	}
	if got := run(t, bare, "git", "rev-parse", "kamar/t1"); got != rebased {
		t.Errorf("the upstream's kamar/t1 is at %s, not at the rebased %s", got, rebased)
	}

	// A branch somebody else pushed to, of which kamar kept no head, is not pushed over.
	run(t, w.Dir, "git", "update-ref", "-d", pushedRef("kamar/t1"))
	other := filepath.Join(t.TempDir(), "other")
	run(t, data, "git", "clone", "--quiet", "--branch", "kamar/t1", bare, other)
	os.WriteFile(filepath.Join(other, "other.txt"), []byte("other\n"), 0o644)
	run(t, other, "git", "add", ".")
	run(t, other, "git", "commit", "--quiet", "-m", "somebody else's")
	run(t, other, "git", "push", "--quiet", "origin", "kamar/t1")
	theirs := run(t, other, "git", "rev-parse", "HEAD")
	run(t, w.Dir, "git", "commit", "--quiet", "--amend", "-m", "add task.txt again")
	if err := w.Push(ctx, bare, ""); err == nil {
		t.Error("kamar pushed over somebody else's push")
	}
	if got := run(t, bare, "git", "rev-parse", "kamar/t1"); got != theirs {
		t.Errorf("the upstream's kamar/t1 is at %s, not at what somebody else pushed, %s", got, theirs)
	}
}

func TestABranchSomebodyBroughtUpToDateIsPushedOnTopOfIt(t *testing.T) {
	ctx := context.Background()
	src := source(t)
	data := t.TempDir()
	c, err := Sync(ctx, src, filepath.Join(data, "repos", Name(src)), "")
	if err != nil {
		t.Fatal(err)
	}
	w, err := c.AddWorktree(ctx, filepath.Join(data, "worktrees", "t1"), "kamar/t1", "main")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(w.Dir, "task.txt"), []byte("task\n"), 0o644)
	run(t, w.Dir, "git", "add", ".")
	run(t, w.Dir, "git", "commit", "--quiet", "-m", "add task.txt")
	bare := filepath.Join(t.TempDir(), "upstream.git")
	run(t, data, "git", "init", "--quiet", "--bare", bare)
	run(t, src, "git", "push", "--quiet", bare, "main")
	if err := w.Push(ctx, bare, ""); err != nil {
		t.Fatal(err)
	}
	// main moves on, and somebody merges it into the branch by hand and pushes it.
	other := filepath.Join(t.TempDir(), "other")
	run(t, data, "git", "clone", "--quiet", bare, other)
	run(t, other, "git", "checkout", "--quiet", "main")
	os.WriteFile(filepath.Join(other, "main.txt"), []byte("main\n"), 0o644)
	run(t, other, "git", "add", ".")
	run(t, other, "git", "commit", "--quiet", "-m", "main moves on")
	run(t, other, "git", "push", "--quiet", "origin", "main")
	run(t, other, "git", "checkout", "--quiet", "kamar/t1")
	run(t, other, "git", "merge", "--quiet", "--no-edit", "main")
	run(t, other, "git", "push", "--quiet", "origin", "kamar/t1")
	merged := run(t, other, "git", "rev-parse", "HEAD")
	// The agent works on top of that merge.
	run(t, w.Dir, "git", "fetch", "--quiet", bare, "kamar/t1")
	run(t, w.Dir, "git", "merge", "--quiet", "--ff-only", "FETCH_HEAD")
	os.WriteFile(filepath.Join(w.Dir, "more.txt"), []byte("more\n"), 0o644)
	run(t, w.Dir, "git", "add", ".")
	run(t, w.Dir, "git", "commit", "--quiet", "-m", "add more.txt")
	head := run(t, w.Dir, "git", "rev-parse", "HEAD")
	if err := w.Push(ctx, bare, ""); err != nil {
		t.Fatalf("pushing the branch on top of the merge: %v", err)
	}
	if got := run(t, bare, "git", "rev-parse", "kamar/t1"); got != head {
		t.Errorf("the upstream's kamar/t1 is at %s, not at %s", got, head)
	}
	if base := run(t, bare, "git", "merge-base", "kamar/t1", merged); base != merged {
		t.Errorf("the pushed branch lost the merge %s", merged)
	}
	if got := run(t, w.Dir, "git", "rev-parse", pushedRef("kamar/t1")); got != head {
		t.Errorf("kamar kept %s as the head it pushed, not %s", got, head)
	}
}

func TestABranchThatLacksWhatSomebodyPushedSaysWhichCommits(t *testing.T) {
	ctx := context.Background()
	src := source(t)
	data := t.TempDir()
	c, err := Sync(ctx, src, filepath.Join(data, "repos", Name(src)), "")
	if err != nil {
		t.Fatal(err)
	}
	w, err := c.AddWorktree(ctx, filepath.Join(data, "worktrees", "t1"), "kamar/t1", "main")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(w.Dir, "task.txt"), []byte("task\n"), 0o644)
	run(t, w.Dir, "git", "add", ".")
	run(t, w.Dir, "git", "commit", "--quiet", "-m", "add task.txt")
	bare := filepath.Join(t.TempDir(), "upstream.git")
	run(t, data, "git", "init", "--quiet", "--bare", bare)
	if err := w.Push(ctx, bare, ""); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "other")
	run(t, data, "git", "clone", "--quiet", "--branch", "kamar/t1", bare, other)
	for _, subject := range []string{"fix the typo", "add a test"} {
		run(t, other, "git", "commit", "--quiet", "--allow-empty", "-m", subject)
	}
	run(t, other, "git", "push", "--quiet", "origin", "kamar/t1")
	theirs := run(t, other, "git", "rev-parse", "HEAD")
	log := run(t, other, "git", "log", "--format=%h %s", "-2")
	os.WriteFile(filepath.Join(w.Dir, "more.txt"), []byte("more\n"), 0o644)
	run(t, w.Dir, "git", "add", ".")
	run(t, w.Dir, "git", "commit", "--quiet", "-m", "add more.txt")
	err = w.Push(ctx, bare, "")
	if want := "kamar/t1 there has commits the branch lacks: " + strings.ReplaceAll(log, "\n", "; "); err == nil || !strings.HasSuffix(err.Error(), want) {
		t.Errorf("Push = %v, want it to end in %q", err, want)
	}
	if got := run(t, bare, "git", "rev-parse", "kamar/t1"); got != theirs {
		t.Errorf("the upstream's kamar/t1 is at %s, not at what somebody else pushed, %s", got, theirs)
	}
}

func TestAPushWhoseRemoteBranchCannotBeCheckedSaysWhy(t *testing.T) {
	ctx := context.Background()
	src := source(t)
	data := t.TempDir()
	c, err := Sync(ctx, src, filepath.Join(data, "repos", Name(src)), "")
	if err != nil {
		t.Fatal(err)
	}
	w, err := c.AddWorktree(ctx, filepath.Join(data, "worktrees", "t1"), "kamar/t1", "main")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(w.Dir, "task.txt"), []byte("task\n"), 0o644)
	run(t, w.Dir, "git", "add", ".")
	run(t, w.Dir, "git", "commit", "--quiet", "-m", "add task.txt")
	bare := filepath.Join(t.TempDir(), "upstream.git")
	run(t, data, "git", "init", "--quiet", "--bare", bare)
	if err := w.Push(ctx, bare, ""); err != nil {
		t.Fatal(err)
	}
	// Somebody deletes the branch: the lease refuses the push, and there is no branch to fetch and compare.
	run(t, bare, "git", "update-ref", "-d", "refs/heads/kamar/t1")
	err = w.Push(ctx, bare, "")
	if err == nil || !strings.Contains(err.Error(), "stale info") || !strings.Contains(err.Error(), "(checking kamar/t1 there: git fetch "+bare) {
		t.Errorf("Push = %v", err)
	}
}

// rebasing says whether a rebase is under way in the worktree at dir.
func rebasing(t *testing.T, dir string) bool {
	t.Helper()
	for _, state := range []string{"rebase-merge", "rebase-apply"} {
		path := run(t, dir, "git", "rev-parse", "--git-path", state)
		if !filepath.IsAbs(path) {
			path = filepath.Join(dir, path)
		}
		if _, err := os.Stat(path); err == nil {
			return true
		}
	}
	return false
}

func TestARebaseKamarCouldNotEndLeavesTheBranchAsItWas(t *testing.T) {
	ctx := context.Background()
	src := source(t)
	data := t.TempDir()
	c, err := Sync(ctx, src, filepath.Join(data, "repos", Name(src)), "")
	if err != nil {
		t.Fatal(err)
	}
	w, err := c.AddWorktree(ctx, filepath.Join(data, "worktrees", "t1"), "kamar/t1", "main")
	if err != nil {
		t.Fatal(err)
	}
	ada := Identity{Name: "Ada", Email: "ada@example.com"}
	commit := func(file, message string) string {
		t.Helper()
		os.WriteFile(filepath.Join(w.Dir, file), []byte(message+"\n"), 0o644)
		if err := w.CommitAll(ctx, ada, message); err != nil {
			t.Fatal(err)
		}
		return run(t, w.Dir, "git", "rev-parse", "HEAD")
	}
	merged := commit("task.txt", "add task.txt")
	head := commit("more.txt", "add more.txt")
	// main squashed the first commit, and moved on.
	os.WriteFile(filepath.Join(src, "task.txt"), []byte("add task.txt\n"), 0o644)
	os.WriteFile(filepath.Join(src, "main.txt"), []byte("main\n"), 0o644)
	run(t, src, "git", "add", ".")
	run(t, src, "git", "commit", "--quiet", "-m", "add task.txt (#7)")
	if err := w.FetchBase(ctx, src, "", "main"); err != nil {
		t.Fatal(err)
	}
	stands := func(when string) {
		t.Helper()
		if rebasing(t, w.Dir) || run(t, w.Dir, "git", "rev-parse", "HEAD") != head || run(t, w.Dir, "git", "branch", "--show-current") != "kamar/t1" {
			t.Errorf("%s the worktree is rebasing, or not on kamar/t1 at %s: %s", when, head, run(t, w.Dir, "git", "status", "--short", "--branch"))
		}
		if _, err := exec.Command("git", "-C", w.Dir, "rev-parse", "--verify", "--quiet", replayingRef("kamar/t1")).Output(); err == nil {
			t.Errorf("%s kamar's rebase is still marked", when)
		}
	}

	// kamar stopped halfway through a rebase of its own, before it could undo it.
	run(t, w.Dir, "git", "update-ref", replayingRef("kamar/t1"), head)
	stop := exec.Command("git", "rebase", "--quiet", "--exec", "false", "--onto", "refs/remotes/origin/main", merged, "kamar/t1")
	stop.Dir = w.Dir
	stop.Env = append(os.Environ(), "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := stop.CombinedOutput(); err == nil || !rebasing(t, w.Dir) {
		t.Fatalf("the rebase left halfway: %v %s", err, out)
	}
	// And then a hook of the worktree's is slow, so that kamar's git runs out of time halfway through the next one: the
	// one before is undone first, and this one after, though its time is over.
	hooks := run(t, w.Dir, "git", "rev-parse", "--git-path", "hooks")
	if !filepath.IsAbs(hooks) {
		hooks = filepath.Join(w.Dir, hooks)
	}
	os.MkdirAll(hooks, 0o755)
	hook := filepath.Join(hooks, "post-checkout")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexec >/dev/null 2>&1\nsleep 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	short, cancel := context.WithTimeout(ctx, time.Second)
	err = w.Replay(short, "main", merged, ada)
	cancel()
	if err == nil || !strings.Contains(err.Error(), "ran out of time") {
		t.Errorf("a rebase that runs out of time = %v", err)
	}
	stands("after it")

	os.Remove(hook)
	if err := w.Replay(ctx, "main", merged, ada); err != nil {
		t.Fatal(err)
	}
	if got := run(t, w.Dir, "git", "log", "--format=%s", "refs/remotes/origin/main..kamar/t1"); got != "add more.txt" {
		t.Errorf("over main the branch has %q", got)
	}
}
