package factory

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/repo"
)

const result = `{"type":"result","subtype":"success","is_error":false,"result":"done","session_id":"s-1","num_turns":4}`

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func source(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "--quiet", "--initial-branch=main")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", ".")
	git(t, dir, "commit", "--quiet", "-m", "init")
	return dir
}

func fakeClaude(t *testing.T, body string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\ncat > \"$TMPDIR/prompt.txt\"\n" + body + "\necho '" + result + "'\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

func TestImplementEndsInABranchTheGatesJudge(t *testing.T) {
	src := source(t)
	data := t.TempDir()
	t.Setenv("TMPDIR", t.TempDir())
	f := Factory{Data: data, Identity: repo.Identity{Name: "Ada", Email: "ada@example.com"}, Runner: agent.Runner{Binary: fakeClaude(t,
		`echo "$*" > "$TMPDIR/args.txt"; echo hello > done.txt && git add done.txt && git commit --quiet -m "add done.txt"`)}}
	r, err := f.Implement(context.Background(), Task{Source: src, Text: "Add done.txt saying hello\nwith more detail.",
		Gates: []gates.Gate{{Name: "file", Command: "grep -q hello done.txt"}, {Name: "clean", Command: "test -z \"$(git status --porcelain)\""}}})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Done() || r.CommittedBy || len(r.Commits) != 1 || r.Commits[0] != "add done.txt" || r.Agent.Turns != 4 {
		t.Errorf("report = %+v", r)
	}
	if r.Worktree.Branch != "kamar/"+r.ID || !strings.HasPrefix(r.Worktree.Dir, filepath.Join(data, "worktrees")) {
		t.Errorf("worktree = %+v", r.Worktree)
	}
	if data, err := os.ReadFile(r.Log); err != nil || !strings.Contains(string(data), `"type":"result"`) {
		t.Errorf("the run's log: %q %v", data, err)
	}
	prompt, err := os.ReadFile(filepath.Join(os.Getenv("TMPDIR"), "prompt.txt"))
	if err != nil || !strings.Contains(string(prompt), "Add done.txt saying hello\nwith more detail.") || !strings.Contains(string(prompt), "Do not push") {
		t.Errorf("the agent was told:\n%s", prompt)
	}
	if _, err := os.Stat(filepath.Join(src, "done.txt")); err == nil {
		t.Error("the work reached the user's checkout")
	}
	if got := git(t, r.Worktree.Dir, "log", "-1", "--format=%an <%ae>"); got != "Ada <ada@example.com>" {
		t.Errorf("the agent committed as %s", got)
	}
	if args, _ := os.ReadFile(filepath.Join(os.Getenv("TMPDIR"), "args.txt")); !strings.Contains(string(args), `--settings {"autoMemoryEnabled":false,"attribution":{"commit":""`) {
		t.Errorf("the agent ran without kamar's settings: %s", args)
	}
}

func TestImplementCommitsWhatTheAgentLeft(t *testing.T) {
	src := source(t)
	t.Setenv("TMPDIR", t.TempDir())
	f := Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: fakeClaude(t, `echo hello > done.txt`)}}
	r, err := f.Implement(context.Background(), Task{Source: src, Text: "Add done.txt", Gates: []gates.Gate{{Name: "fails", Command: "false"}}})
	if err != nil {
		t.Fatal(err)
	}
	if !r.CommittedBy || len(r.Commits) != 1 || !strings.Contains(r.DiffStat, "1 file changed") {
		t.Errorf("report = %+v", r)
	}
	if r.Done() {
		t.Error("a task whose gate failed is done")
	}
}

func TestTasksOfOneRepositoryRunAtOnce(t *testing.T) {
	src := source(t)
	t.Setenv("TMPDIR", t.TempDir())
	f := Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: fakeClaude(t, `echo "$PWD" > done.txt`)}}
	errs := make(chan error, 4)
	for i := range 4 {
		go func() {
			r, err := f.Implement(context.Background(), Task{ID: fmt.Sprintf("t%d", i), Source: src, Text: "x"})
			if err == nil && (r.ID != fmt.Sprintf("t%d", i) || len(r.Commits) != 1) {
				err = fmt.Errorf("report = %+v", r)
			}
			errs <- err
		}()
	}
	for range 4 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
}

func TestImplementWithoutChangesIsNotDone(t *testing.T) {
	src := source(t)
	t.Setenv("TMPDIR", t.TempDir())
	f := Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: fakeClaude(t, `true`)}}
	r, err := f.Implement(context.Background(), Task{Source: src, Text: "Nothing"})
	if err != nil || r.Done() || len(r.Commits) != 0 {
		t.Errorf("report = %+v, %v", r, err)
	}
}
