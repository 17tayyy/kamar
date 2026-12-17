package factory

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/repo"
)

// readySetup is a setup that counts its runs in a file outside the worktree and leaves an untracked folder of
// dependencies, as installing them does.
func readySetup(t *testing.T) (setup string, runs func() int) {
	t.Helper()
	count := filepath.Join(t.TempDir(), "runs")
	setup = `echo run >> "` + count + `" && mkdir -p deps && cp README.md deps/`
	return setup, func() int {
		data, _ := os.ReadFile(count)
		return strings.Count(string(data), "run")
	}
}

// readyRepo is a repository whose clone this computer has, with a factory that runs tasks on it.
func readyRepo(t *testing.T) (Factory, string) {
	t.Helper()
	src := source(t)
	f := newFake(t).factory(t, false)
	if _, err := repo.Sync(context.Background(), src, repo.CloneDir(f.Data, src), ""); err != nil {
		t.Fatal(err)
	}
	return f, src
}

func commitTo(t *testing.T, src, file, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(src, file), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, src, "add", ".")
	git(t, src, "commit", "--quiet", "-m", "change "+file)
}

func prepare(t *testing.T, f Factory, rr ReadyRepo) string {
	t.Helper()
	said, err := f.Prepare(context.Background(), rr)
	if err != nil {
		t.Fatal(err)
	}
	return said
}

func readyNow(t *testing.T, f Factory) []readyWorktree {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(f.Data, "ready", "*.json"))
	var all []readyWorktree
	for _, file := range files {
		if rw, ok := readReady(file); ok {
			all = append(all, rw)
		}
	}
	return all
}

func TestATaskTakesTheReadyWorktreeAndSkipsItsSetup(t *testing.T) {
	f, src := readyRepo(t)
	setup, runs := readySetup(t)
	if said := prepare(t, f, ReadyRepo{Source: src, Setup: setup, Deps: []string{"uv.lock"}}); !strings.Contains(said, "ready") || runs() != 1 {
		t.Fatalf("prepared: %q, the setup ran %d times", said, runs())
	}
	ready := readyNow(t, f)
	if len(ready) != 1 || !strings.HasPrefix(filepath.Base(ready[0].Dir), readyPrefix) {
		t.Fatalf("ready = %+v", ready)
	}
	r, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt", Setup: setup})
	if err != nil || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if runs() != 1 {
		t.Errorf("the setup ran %d times, not once", runs())
	}
	if r.Worktree.Dir != ready[0].Dir || r.Worktree.Branch != "kamar/"+r.ID || r.Worktree.Base != "origin/main" {
		t.Errorf("the task worked in %+v", r.Worktree)
	}
	if r.Setup == nil || !r.Setup.OK || !strings.Contains(r.Setup.Output, "had ready") || strings.Contains(r.Setup.Output, "brought") {
		t.Errorf("the setup = %+v", r.Setup)
	}
	if _, err := os.Stat(filepath.Join(r.Worktree.Dir, "deps", "README.md")); err != nil {
		t.Errorf("what the setup made is gone: %v", err)
	}
	if r.Commits[0] != "work 1" || len(r.Commits) != 1 {
		t.Errorf("the branch has %v", r.Commits)
	}
	if left := readyNow(t, f); len(left) != 0 {
		t.Errorf("a taken worktree is still ready: %+v", left)
	}

	if err := f.Cleanup(context.Background(), src, r.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(r.Worktree.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the task's worktree outlived its cleanup: %v", err)
	}
	if b, _ := (repo.Clone{Dir: repo.CloneDir(f.Data, src)}).LocalBranches(context.Background(), "kamar/"+r.ID); len(b) != 0 {
		t.Errorf("the task's branch outlived its cleanup: %v", b)
	}
}

func TestABaseThatMovedOnWithoutItsDependenciesSkipsTheSetup(t *testing.T) {
	f, src := readyRepo(t)
	setup, runs := readySetup(t)
	prepare(t, f, ReadyRepo{Source: src, Setup: setup, Deps: []string{"uv.lock"}})
	commitTo(t, src, "README.md", "hello again\n")
	r, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt", Setup: setup})
	if err != nil || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if runs() != 1 {
		t.Errorf("the setup ran %d times, not once", runs())
	}
	if r.Setup == nil || !r.Setup.OK || !strings.Contains(r.Setup.Output, "brought it up to") {
		t.Errorf("the setup = %+v", r.Setup)
	}
	if got, _ := os.ReadFile(filepath.Join(r.Worktree.Dir, "README.md")); string(got) != "hello again\n" {
		t.Errorf("the worktree has the README of before: %q", got)
	}
	if got := git(t, r.Worktree.Dir, "log", "--format=%s", "origin/main..HEAD"); got != "work 1" {
		t.Errorf("the branch over its base: %q", got)
	}
}

func TestABaseThatChangedADependencyFileRunsTheSetupAgain(t *testing.T) {
	f, src := readyRepo(t)
	setup, runs := readySetup(t)
	prepare(t, f, ReadyRepo{Source: src, Setup: setup, Deps: []string{"uv.lock", "web/package-lock.json"}})
	commitTo(t, src, "uv.lock", "version = 2\n")
	r, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt", Setup: setup})
	if err != nil || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if runs() != 2 {
		t.Errorf("the setup ran %d times, not twice", runs())
	}
	if r.Setup == nil || !r.Setup.OK || strings.Contains(r.Setup.Output, "had ready") {
		t.Errorf("the setup = %+v", r.Setup)
	}
	if !strings.HasPrefix(filepath.Base(r.Worktree.Dir), readyPrefix) {
		t.Errorf("the task did not start on the ready worktree: %s", r.Worktree.Dir)
	}
}

func TestWithNoReadyWorktreeATaskMakesItsOwnAndRunsItsSetup(t *testing.T) {
	f, src := readyRepo(t)
	setup, runs := readySetup(t)
	r, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt", Setup: setup})
	if err != nil || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if runs() != 1 || r.Setup == nil || !r.Setup.OK || strings.Contains(r.Setup.Output, "ready") {
		t.Errorf("the setup ran %d times: %+v", runs(), r.Setup)
	}
	if r.Worktree.Dir != filepath.Join(f.Data, "worktrees", r.ID) {
		t.Errorf("the task worked in %s", r.Worktree.Dir)
	}
}

func TestAReadyWorktreeOfAnotherSetupIsNotTaken(t *testing.T) {
	f, src := readyRepo(t)
	setup, runs := readySetup(t)
	prepare(t, f, ReadyRepo{Source: src, Setup: setup})
	old := readyNow(t, f)[0].Dir
	r, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt", Setup: setup + " && true"})
	if err != nil || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if runs() != 2 || r.Worktree.Dir == old {
		t.Errorf("the setup ran %d times, in %s", runs(), r.Worktree.Dir)
	}
	if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the worktree ready for the old setup is still there: %v", err)
	}
}

func TestPrepareKeepsTheReadyWorktreeUpToDate(t *testing.T) {
	f, src := readyRepo(t)
	setup, runs := readySetup(t)
	rr := ReadyRepo{Source: src, Setup: setup, Deps: []string{"uv.lock"}}
	prepare(t, f, rr)
	dir := readyNow(t, f)[0].Dir
	if said := prepare(t, f, rr); said != "" || runs() != 1 {
		t.Errorf("a ready worktree up to date: %q, the setup ran %d times", said, runs())
	}
	commitTo(t, src, "README.md", "hello again\n")
	if said := prepare(t, f, rr); !strings.Contains(said, "no change to its dependency files") || runs() != 1 {
		t.Errorf("a base that moved on: %q, the setup ran %d times", said, runs())
	}
	commitTo(t, src, "uv.lock", "version = 2\n")
	if said := prepare(t, f, rr); !strings.Contains(said, "uv.lock changed") || runs() != 2 {
		t.Errorf("a base that changed uv.lock: %q, the setup ran %d times", said, runs())
	}
	head := git(t, src, "rev-parse", "HEAD")
	if ready := readyNow(t, f); len(ready) != 1 || ready[0].Dir != dir || ready[0].Commit != head {
		t.Errorf("ready = %+v, the base is at %s", ready, head)
	}
	if got := git(t, dir, "rev-parse", "HEAD"); got != head {
		t.Errorf("the ready worktree is at %s, the base at %s", got, head)
	}
}

func TestNothingIsMadeReadyWhileATaskRunsOrWithoutAClone(t *testing.T) {
	f, src := readyRepo(t)
	setup, runs := readySetup(t)
	ends := taskStarts()
	if said := prepare(t, f, ReadyRepo{Source: src, Setup: setup}); said != "" || runs() != 0 || len(readyNow(t, f)) != 0 {
		t.Errorf("made ready while a task ran: %q", said)
	}
	ends()
	if said := prepare(t, f, ReadyRepo{Source: source(t), Setup: setup}); said != "" || runs() != 0 {
		t.Errorf("made ready a repository with no clone here: %q", said)
	}
}

func TestATaskThatStartsStopsTheWorktreeBeingMadeReady(t *testing.T) {
	f, src := readyRepo(t)
	started := filepath.Join(t.TempDir(), "started")
	done := make(chan error, 1)
	go func() {
		_, err := f.Prepare(context.Background(), ReadyRepo{Source: src, Setup: `touch "` + started + `" && sleep 60`})
		done <- err
	}()
	deadline := time.Now().Add(30 * time.Second)
	for {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the setup never started")
		}
		time.Sleep(10 * time.Millisecond)
	}
	ends := taskStarts()
	defer ends()
	if err := <-done; !errors.Is(err, errTaskStarted) {
		t.Errorf("Prepare ended with %v", err)
	}
	if ready := readyNow(t, f); len(ready) != 0 {
		t.Errorf("ready = %+v", ready)
	}
	if left, _ := filepath.Glob(filepath.Join(f.Data, "worktrees", readyPrefix+"*")); len(left) != 0 {
		t.Errorf("the half-made worktree is still there: %v", left)
	}
}

func TestPruneReadyRemovesWhatServesNoRepositoryOfKamar(t *testing.T) {
	f, src := readyRepo(t)
	setup, _ := readySetup(t)
	prepare(t, f, ReadyRepo{Source: src, Setup: setup})
	dir := readyNow(t, f)[0].Dir
	f.PruneReady(context.Background(), []ReadyRepo{{Source: src, Setup: setup}})
	if len(readyNow(t, f)) != 1 {
		t.Fatal("a ready worktree of a repository of kamar's was removed")
	}
	f.PruneReady(context.Background(), nil)
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) || len(readyNow(t, f)) != 0 {
		t.Errorf("the worktree ready for a repository kamar left is still there: %v", err)
	}
	clone := repo.Clone{Dir: repo.CloneDir(f.Data, src)}
	if all, _ := clone.Worktrees(context.Background()); len(all) != 0 {
		t.Errorf("the clone still knows of %+v", all)
	}
}

func TestPruneReadyRemovesAHalfMadeWorktreeButNotATasks(t *testing.T) {
	f, src := readyRepo(t)
	setup, _ := readySetup(t)
	prepare(t, f, ReadyRepo{Source: src, Setup: setup})
	r, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt", Setup: setup})
	if err != nil || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	clone := repo.Clone{Dir: repo.CloneDir(f.Data, src)}
	head, _ := clone.Resolve(context.Background(), "origin/main")
	half, err := clone.AddDetached(context.Background(), filepath.Join(f.Data, "worktrees", readyPrefix+"half"), head)
	if err != nil {
		t.Fatal(err)
	}
	f.PruneReady(context.Background(), []ReadyRepo{{Source: src, Setup: setup}})
	if _, err := os.Stat(half.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the half-made worktree is still there: %v", err)
	}
	if _, err := os.Stat(r.Worktree.Dir); err != nil {
		t.Errorf("the task's worktree is gone: %v", err)
	}
}

func TestTouchesDeps(t *testing.T) {
	got := touchesDeps([]string{"README.md", "web/package-lock.json", "api/uv.lock", "requirements-dev.txt", "go.sum"},
		[]string{"package-lock.json", "uv.lock", "requirements*.txt", "/go.sum"})
	if strings.Join(got, ",") != "web/package-lock.json,api/uv.lock,requirements-dev.txt,go.sum" {
		t.Errorf("touchesDeps = %v", got)
	}
	if got := touchesDeps([]string{"web/package-lock.json"}, []string{"api/package-lock.json"}); len(got) != 0 {
		t.Errorf("a path of another folder matched: %v", got)
	}
}

func TestATaskThatNeverSaidHowItWentStartsAsNewWithoutTheReadyWorktreeItTook(t *testing.T) {
	f, src := readyRepo(t)
	setup, _ := readySetup(t)
	prepare(t, f, ReadyRepo{Source: src, Setup: setup})
	task := Task{ID: "ab12cd34", Source: src, Text: "Add work.txt", Setup: setup}
	r, err := f.Run(context.Background(), task)
	if err != nil || !strings.HasPrefix(filepath.Base(r.Worktree.Dir), readyPrefix) {
		t.Fatalf("it took no ready worktree: %+v, %v", r, err)
	}
	// Its computer went off before any report of it arrived, and it comes back here with nothing said to it.
	again, err := f.Run(context.Background(), task)
	if err != nil || !again.Done() || len(again.Commits) != 1 {
		t.Fatalf("started again: %+v, %v", again, err)
	}
	if _, err := os.Stat(r.Worktree.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the worktree it took before is still here: %v", err)
	}
	if took := takenBy(f.Data, task.ID); len(took) != 0 {
		t.Errorf("it is still noted as the one that took %v", took)
	}
}

func TestATakenWorktreeWithItsHeadDetachedIsNotPrunedAndGoesWithItsTask(t *testing.T) {
	f, src := readyRepo(t)
	setup, _ := readySetup(t)
	rr := ReadyRepo{Source: src, Setup: setup}
	prepare(t, f, rr)
	r, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt", Setup: setup})
	if err != nil || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	// The agent left it off its branch, as a rebase halfway or a checkout of a commit does.
	git(t, r.Worktree.Dir, "checkout", "--quiet", "--detach", "HEAD~1")
	f.PruneReady(context.Background(), []ReadyRepo{rr})
	if _, err := os.Stat(r.Worktree.Dir); err != nil {
		t.Fatalf("the task's worktree was pruned: %v", err)
	}
	if err := f.Cleanup(context.Background(), src, r.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(r.Worktree.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the task's worktree outlived its cleanup: %v", err)
	}
	if _, err := os.Stat(takenFile(f.Data, r.Worktree.Dir)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the note that the task took it outlived its cleanup: %v", err)
	}
	clone := repo.Clone{Dir: repo.CloneDir(f.Data, src)}
	if b, _ := clone.LocalBranches(context.Background(), "main"); len(b) != 1 {
		t.Errorf("the cleanup took other branches with it: %v", b)
	}
}

func TestAReadyWorktreeMadeWithOtherSecretsIsNotTaken(t *testing.T) {
	f, src := readyRepo(t)
	setup, runs := readySetup(t)
	prepare(t, f, ReadyRepo{Source: src, Setup: setup, Secrets: map[string]string{"API_KEY": "old"}})
	old := readyNow(t, f)[0].Dir
	r, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt", Setup: setup, Secrets: map[string]string{"API_KEY": "new"}})
	if err != nil || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if runs() != 2 || r.Worktree.Dir == old {
		t.Errorf("the setup ran %d times, in %s", runs(), r.Worktree.Dir)
	}
	if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the worktree ready with the old secrets is still there: %v", err)
	}

	prepare(t, f, ReadyRepo{Source: src, Setup: setup, Secrets: map[string]string{"API_KEY": "new"}})
	r, err = f.Run(context.Background(), Task{Source: src, Text: "Add work.txt", Setup: setup, Secrets: map[string]string{"API_KEY": "new"}})
	if err != nil || !r.Done() || runs() != 3 || r.Setup == nil || !strings.Contains(r.Setup.Output, "had ready") {
		t.Errorf("with the same secrets: the setup ran %d times, %+v, %v", runs(), r.Setup, err)
	}
}

func TestPrepareMakesAnotherWhenTheSecretsChange(t *testing.T) {
	f, src := readyRepo(t)
	setup, runs := readySetup(t)
	prepare(t, f, ReadyRepo{Source: src, Setup: setup, Secrets: map[string]string{"API_KEY": "old"}})
	old := readyNow(t, f)[0].Dir
	if said := prepare(t, f, ReadyRepo{Source: src, Setup: setup, Secrets: map[string]string{"API_KEY": "new"}}); said == "" || runs() != 2 {
		t.Errorf("new secrets: %q, the setup ran %d times", said, runs())
	}
	if ready := readyNow(t, f); len(ready) != 1 || ready[0].Dir == old {
		t.Errorf("ready = %+v", ready)
	}
}
