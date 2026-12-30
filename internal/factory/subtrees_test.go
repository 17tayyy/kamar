package factory

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/repo"
)

// worktreeHook is the command settings have Claude Code make a worktree with, empty without one.
func worktreeHook(t *testing.T, settings string) string {
	t.Helper()
	var s struct {
		Hooks map[string][]struct {
			Hooks []struct{ Command string }
		}
	}
	if err := json.Unmarshal([]byte(settings), &s); err != nil {
		t.Fatalf("settings %q: %v", settings, err)
	}
	on := s.Hooks["WorktreeCreate"]
	if len(on) != 1 || len(on[0].Hooks) != 1 {
		return ""
	}
	return on[0].Hooks[0].Command
}

// subagentAt has the hook make the worktree of a subagent of the agent at w, as Claude Code does, and returns it.
func subagentAt(t *testing.T, w repo.Worktree) string {
	t.Helper()
	settings, err := withSubtrees(agentSettings, w.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(subtreesDir(w.Dir), 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", worktreeHook(t, settings))
	cmd.Dir, cmd.Stdin = t.TempDir(), strings.NewReader(`{"hook_event_name":"WorktreeCreate","name":"agent-1"}`)
	out, err := cmd.Output()
	dir := strings.TrimSpace(string(out))
	if err != nil || filepath.Dir(dir) != subtreesDir(w.Dir) {
		t.Fatalf("the hook gave %q, %v", out, err)
	}
	return dir
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=a", "-c", "user.email=a@example.com"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// taskAt makes the worktree of a task in a folder whose name the shell would split, with a commit of the task's.
func taskAt(t *testing.T, id, branch string) (Factory, string, repo.Clone, repo.Worktree) {
	t.Helper()
	ctx := context.Background()
	src, f := source(t), Factory{Data: filepath.Join(t.TempDir(), "kamar's data")}
	clone, err := repo.Sync(ctx, src, repo.CloneDir(f.Data, src), "")
	if err != nil {
		t.Fatal(err)
	}
	w, err := clone.AddWorktree(ctx, filepath.Join(f.Data, "worktrees", id), branch, "main")
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(w.Dir, "task.txt"), "of the task\n")
	gitIn(t, w.Dir, "add", ".")
	gitIn(t, w.Dir, "commit", "-qm", "the task's")
	return f, src, clone, w
}

func TestASubagentsWorktreeStartsFromTheTasksAndGoesWithIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, src, clone, w := taskAt(t, "t1", "kamar/t1")
	idle, merged, left, dirty, moved := subagentAt(t, w), subagentAt(t, w), subagentAt(t, w), subagentAt(t, w), subagentAt(t, w)
	if _, err := os.Stat(filepath.Join(idle, "task.txt")); err != nil {
		t.Errorf("a subagent's worktree lacks what the task committed: %v", err)
	}
	for _, d := range []string{merged, left} {
		write(t, filepath.Join(d, filepath.Base(d)+".txt"), "of a subagent\n")
		gitIn(t, d, "add", ".")
		gitIn(t, d, "commit", "-qm", "a subagent's")
	}
	write(t, filepath.Join(dirty, "draft.txt"), "of a subagent\n")
	gitIn(t, moved, "switch", "-qc", "elsewhere")
	write(t, filepath.Join(moved, "draft.txt"), "of a subagent\n")
	if out := gitIn(t, w.Dir, "status", "--porcelain", "--ignored"); out != "" {
		t.Errorf("the task's worktree has something of its subagents': %s", out)
	}
	gitIn(t, w.Dir, "merge", "-q", "--no-edit", gitIn(t, merged, "branch", "--show-current"))

	f.tidySubtrees(ctx, src, w)
	for d, want := range map[string]bool{idle: false, merged: false, left: true, dirty: true, moved: true} {
		_, err := os.Stat(d)
		if got := err == nil; got != want {
			t.Errorf("after the run %s is there: %v, want %v", d, got, want)
		}
		if names, _ := clone.LocalBranches(ctx, subtreeBranches(w.Dir)+strings.TrimPrefix(filepath.Base(d), subtreePrefix)); (len(names) == 1) != want {
			t.Errorf("after the run the branch of %s: %v, want it there: %v", d, names, want)
		}
	}

	other := repo.Worktree{Dir: filepath.Join(f.Data, "worktrees", "t11")}
	if _, err := clone.AddWorktree(ctx, other.Dir, "kamar/t11", "main"); err != nil {
		t.Fatal(err)
	}
	others := subagentAt(t, other)
	if err := f.Cleanup(ctx, src, "t1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(subtreesDir(w.Dir)); err == nil {
		t.Error("the worktrees of the task's subagents outlive it")
	}
	if names, _ := clone.LocalBranches(ctx, "part/*"); len(names) != 1 || !strings.HasPrefix(names[0], subtreeBranches(other.Dir)) {
		t.Errorf("the branches left: %v, want only that of the other task", names)
	}
	if all, err := clone.Worktrees(ctx); err != nil || len(all) != 2 {
		t.Errorf("the worktrees left: %+v, %v, want the other task's and its subagent's", all, err)
	}
	if _, err := os.Stat(others); err != nil {
		t.Errorf("the worktree of another task's subagent went too: %v", err)
	}
}

// What the subagents of a reviewer worked in goes with its copy, also when kamar died before it could remove it.
func TestAReviewersSubagentsWorktreesGoWithItsCopy(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, src, clone, w := taskAt(t, "t1", "kamar/t1")
	head, _ := w.Head(ctx)
	copyOf := func() (repo.Worktree, func(), string) {
		cp, drop, err := f.reviewCopy(ctx, Task{Source: src}, "t1", 1, w, head)
		if err != nil {
			t.Fatal(err)
		}
		sub := subagentAt(t, cp)
		write(t, filepath.Join(sub, "draft.txt"), "of a subagent\n")
		return cp, drop, sub
	}
	gone := func(cp repo.Worktree, branches int) {
		t.Helper()
		for _, d := range []string{cp.Dir, subtreesDir(cp.Dir)} {
			if _, err := os.Stat(d); err == nil {
				t.Errorf("%s is still there", d)
			}
		}
		if names, _ := clone.LocalBranches(ctx, "part/*"); len(names) != branches {
			t.Errorf("the branches left: %v, want %d", names, branches)
		}
	}
	cp, drop, _ := copyOf()
	drop()
	gone(cp, 0)

	cp, _, _ = copyOf()
	if err := f.dropReviewCopies(ctx, "t1"); err != nil {
		t.Fatal(err)
	}
	gone(cp, 1)
	if err := f.Cleanup(ctx, src, "t1"); err != nil {
		t.Fatal(err)
	}
	gone(cp, 0)
}

// Git names the branch it merges in the commit it makes, which on a public repository anyone reads.
func TestWhatTheAgentMergesOfItsSubagentsNamesNeitherKamarNorTheTask(t *testing.T) {
	t.Parallel()
	const id = "c0ffee12"
	_, _, _, w := taskAt(t, id, PublicBranchOf(id, ""))
	for _, d := range []string{subagentAt(t, w), subagentAt(t, w)} {
		write(t, filepath.Join(d, filepath.Base(d)+".txt"), "of a subagent\n")
		gitIn(t, d, "add", ".")
		gitIn(t, d, "commit", "-qm", "a subagent's")
		gitIn(t, w.Dir, "merge", "-q", "--no-edit", gitIn(t, d, "branch", "--show-current"))
	}
	messages := gitIn(t, w.Dir, "log", "--format=%B", "origin/main..HEAD")
	if !strings.Contains(messages, "Merge branch 'part/") {
		t.Fatalf("git made no commit for the second merge:\n%s", messages)
	}
	for _, name := range []string{"kamar", id, "agent-"} {
		if strings.Contains(messages, name) {
			t.Errorf("the task's commits name %q:\n%s", name, messages)
		}
	}
}
