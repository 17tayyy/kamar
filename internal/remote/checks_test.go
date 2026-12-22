package remote

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/api"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/store"
)

// checkWorld is a repository whose pull request #3 writes ok.txt on a branch of main, and the check of #3 merged into
// main that kamar's server left to the desk, with the gate given.
func checkWorld(t *testing.T, gate string) (st *store.Store, url, token, src string, c store.MergeCheck) {
	t.Helper()
	_, st, url, token, src, c = checkWorldOf(t, gate)
	return st, url, token, src, c
}

// checkWorldOf is checkWorld with kamar's server too.
func checkWorldOf(t *testing.T, gate string) (s *api.Server, st *store.Store, url, token, src string, c store.MergeCheck) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	s, st, url, token = server(t)
	src = t.TempDir()
	git(t, src, "init", "--quiet", "--initial-branch=main")
	git(t, src, "commit", "--quiet", "--allow-empty", "-m", "init")
	git(t, src, "switch", "--quiet", "-c", "b3")
	os.WriteFile(filepath.Join(src, "ok.txt"), []byte("ok\n"), 0o644)
	git(t, src, "add", ".")
	git(t, src, "commit", "--quiet", "-m", "Say ok")
	git(t, src, "update-ref", "refs/pull/3/head", "HEAD")
	head := strings.TrimSpace(gitOut(t, src, "rev-parse", "HEAD"))
	git(t, src, "switch", "--quiet", "main")
	task, _ := st.Add(store.Task{Source: src, Text: "Say ok", Machine: "desk"})
	st.Start(task.ID)
	st.Finish(task.ID, store.Done, nil, "")
	ask, _ := json.Marshal(factory.MergeCheck{Source: src, FetchURL: src, Number: 3, Base: "main", Head: head,
		Gates: []gates.Gate{{Name: "ok", Command: gate}}})
	c, err := st.AskMergeCheck(task.ID, "desk", ask, "mark", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return s, st, url, token, src, c
}

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return string(out)
}

func TestAComputerRunsTheCheckOfAPullRequestLeftToItAndSaysHowItWent(t *testing.T) {
	// The gate fails once it sees the pull request's change, merged into main.
	st, url, token, src, c := checkWorld(t, "test -f ok.txt && exit 3")
	data := t.TempDir()
	var mu sync.Mutex
	var said []string
	w := &Worker{Client: Client{Server: url, Token: token}, Machine: "desk", Slots: 1,
		Exec: queue.Exec{Factory: factory.Factory{Data: data}}, Wait: 200 * time.Millisecond,
		Say: func(l string) { mu.Lock(); said = append(said, l); mu.Unlock() }}
	run(t, w)

	var got store.MergeCheck
	for range 400 {
		if got, _, _ = st.MergeCheckOf(c.Task); got.Done {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !got.Done || got.Failure != "" {
		t.Fatalf("the desk did not say how the check went: %+v", got)
	}
	var res factory.MergeChecked
	if err := json.Unmarshal(got.Result, &res); err != nil {
		t.Fatal(err)
	}
	if res.Tip != strings.TrimSpace(gitOut(t, src, "rev-parse", "main")) || len(res.Gates) != 1 || res.Gates[0].OK || res.Gates[0].ExitCode != 3 {
		t.Errorf("the check's result = %+v", res)
	}
	if entries, _ := os.ReadDir(filepath.Join(data, "checks")); len(entries) != 0 {
		t.Errorf("the check's worktree is left on the desk: %v", entries)
	}
	if _, err := os.Stat(filepath.Join(data, "repos")); err != nil {
		t.Errorf("the check did not run with the desk's own clone: %v", err)
	}
	mu.Lock()
	all := strings.Join(said, "\n")
	mu.Unlock()
	for _, want := range []string{"#3, of task " + c.Task + ": checking it merged into main as it is now", "#3: it fails its gates merged into main"} {
		if !strings.Contains(all, want) {
			t.Errorf("the worker does not say %q:\n%s", want, all)
		}
	}
	t.Logf("the desk said:\n%s", all)
}

func TestACheckTakesASlotOfTheComputerItIsLeftTo(t *testing.T) {
	st, url, token, src, c := checkWorld(t, "true")
	queued, _ := st.Add(store.Task{Source: src, Text: "Next", Machine: "desk"})
	client := Client{Server: url, Token: token}
	ctx := context.Background()

	if got, err := client.Claim(ctx, Ask{Machine: "laptop", Slots: 1}); err != nil || len(got.Checks) != 0 {
		t.Fatalf("another computer was handed the desk's check: %+v %v", got.Checks, err)
	}
	got, err := client.Claim(ctx, Ask{Machine: "desk", Slots: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Checks) != 1 || got.Checks[0].ID != c.ID || got.Checks[0].Task != c.Task || got.Checks[0].Check.Number != 3 {
		t.Fatalf("the desk was not handed the check: %+v", got.Checks)
	}
	if len(got.Tasks) != 0 {
		t.Errorf("the desk, with one slot, was handed a task beside the check: %+v", got.Tasks)
	}
	// While it runs the check, its one slot is taken.
	got, err = client.Claim(ctx, Ask{Machine: "desk", Slots: 1, Checks: []int64{c.ID}})
	if err != nil || len(got.Tasks) != 0 || len(got.Checks) != 0 || len(got.StopChecks) != 0 {
		t.Fatalf("while the desk runs the check it got %+v, %v", got, err)
	}
	if err := (Recorder{Client: client}).Checked(c.ID, &factory.MergeChecked{Tip: "abc"}, ""); err != nil {
		t.Fatal(err)
	}
	if err := (Recorder{Client: client}).Checked(c.ID, &factory.MergeChecked{Tip: "abc"}, ""); err == nil {
		t.Errorf("the server took the outcome of a check that ended already")
	}
	got, err = client.Claim(ctx, Ask{Machine: "desk", Slots: 1})
	if err != nil || len(got.Tasks) != 1 || got.Tasks[0].Task.ID != queued.ID {
		t.Fatalf("once the check ended the desk did not get its task: %+v, %v", got.Tasks, err)
	}
}

func TestACheckNoLongerTheComputersIsStopped(t *testing.T) {
	st, url, token, _, c := checkWorld(t, "true")
	client := Client{Server: url, Token: token}
	if _, err := client.Claim(context.Background(), Ask{Machine: "desk", Slots: 1}); err != nil {
		t.Fatal(err)
	}
	// The server asked for another check of the task meanwhile, as when its pull request moved on.
	if _, err := st.AskMergeCheck(c.Task, "desk", c.Ask, "another mark", time.Now()); err != nil {
		t.Fatal(err)
	}
	got, err := client.Claim(context.Background(), Ask{Machine: "desk", Slots: 2, Checks: []int64{c.ID}})
	if err != nil || len(got.StopChecks) != 1 || got.StopChecks[0] != c.ID || len(got.Checks) != 1 || got.Checks[0].ID == c.ID {
		t.Fatalf("the desk is not told to stop the old check and run the new one: %+v, %v", got, err)
	}
}

// A kamar worker of before the checks does not say which it runs: it is handed none, and the server keeps that it waits
// for an update.
func TestAComputerWithAKamarOfBeforeChecksIsHandedNone(t *testing.T) {
	st, url, token, _, c := checkWorld(t, "true")
	client := Client{Server: url, Token: token}
	var got Claimed
	old := map[string]any{"machine": "desk", "version": "v1.40.0", "slots": 1, "running": []string{}, "wait": 0}
	if err := client.post(context.Background(), "/api/worker/claim", old, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Checks) != 0 {
		t.Errorf("an old kamar was handed checks: %+v", got.Checks)
	}
	for _, flag := range []string{store.OldWorker("desk"), store.StaysWorker("desk")} {
		if v, _, _ := st.Flag(flag); v != "v1.40.0" {
			t.Errorf("the server does not keep %s: %q", flag, v)
		}
	}
	if left, _, _ := st.MergeCheckOf(c.Task); left.Worker != "" {
		t.Errorf("the check was given to the old kamar: %+v", left)
	}
	got, err := client.Claim(context.Background(), Ask{Machine: "desk", Version: "v1.41.0", Slots: 1})
	if err != nil || len(got.Checks) != 1 {
		t.Fatalf("the updated desk got %+v, %v", got.Checks, err)
	}
	for _, flag := range []string{store.OldWorker("desk"), store.StaysWorker("desk")} {
		if v, _, _ := st.Flag(flag); v != "" {
			t.Errorf("the server still keeps %s: %q", flag, v)
		}
	}
}

// A computer asking for work while it runs a check that is no longer its is told to stop it at once, not once its
// claim stops waiting for work.
func TestACheckNoLongerTheComputersIsStoppedWithoutWaiting(t *testing.T) {
	st, url, token, _, c := checkWorld(t, "true")
	client := Client{Server: url, Token: token}
	if _, err := client.Claim(context.Background(), Ask{Machine: "desk", Slots: 1}); err != nil {
		t.Fatal(err)
	}
	if err := st.DropMergeCheckOf(c.Task); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	got, err := client.Claim(context.Background(), Ask{Machine: "desk", Slots: 1, Checks: []int64{c.ID}, Wait: 10 * time.Second})
	if err != nil || len(got.StopChecks) != 1 || got.StopChecks[0] != c.ID {
		t.Fatalf("the desk is not told to stop the check: %+v, %v", got, err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("the desk was told to stop it only after %s", took)
	}
}

func TestACheckThatWaitedForItsComputerPassesTheGatesTheRepositoryHasNow(t *testing.T) {
	for _, own := range []bool{false, true} {
		t.Run(fmt.Sprintf("own gates %v", own), func(t *testing.T) {
			s, st, url, token, src, c := checkWorldOf(t, "true")
			if own {
				if _, err := st.DB().Exec(`UPDATE tasks SET own_gates = 1 WHERE id = ?`, c.Task); err != nil {
					t.Fatal(err)
				}
			}
			s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: src, Gates: []string{"ui= true"}}}})
			w := &Worker{Client: Client{Server: url, Token: token}, Machine: "desk", Slots: 1,
				Exec: queue.Exec{Factory: factory.Factory{Data: t.TempDir()}}, Wait: 200 * time.Millisecond}
			run(t, w)
			var got store.MergeCheck
			for range 400 {
				if got, _, _ = st.MergeCheckOf(c.Task); got.Done {
					break
				}
				time.Sleep(25 * time.Millisecond)
			}
			var res factory.MergeChecked
			if err := json.Unmarshal(got.Result, &res); err != nil {
				t.Fatalf("%v: %+v", err, got)
			}
			want := map[bool]string{false: "ui", true: "ok"}[own]
			if len(res.Gates) != 1 || res.Gates[0].Gate.Name != want {
				t.Errorf("the check ran %+v, not %s", res.Gates, want)
			}
		})
	}
}
