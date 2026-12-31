package factory

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/proc"
)

// The setup and the gates kamar runs on a pull request merged into its moved base run as a task's do: in the slice
// that holds the tasks' processes to their memory limit, out of kamar's own memory, with the oom_score_adj kamar gives
// them; and a gate that goes over the limit is the one the kernel kills, said so, while kamar goes on.
func TestTheChecksOnAMovedBaseRunHeldToTheTasksMemoryLimit(t *testing.T) {
	if os.Getenv("KAMAR_TEST_SYSTEMD") == "" {
		t.Skip("set KAMAR_TEST_SYSTEMD to try it with this computer's systemd user manager")
	}
	// Neither kamar.slice nor the slices of the tests of internal/proc and internal/gates, which may run meanwhile.
	const slice = "kamar_factory_test.slice"
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = fmt.Sprintf("/run/user/%d", os.Getuid())
	}
	systemctl := func(args ...string) error {
		cmd := exec.Command("systemctl", append([]string{"--user"}, args...)...)
		cmd.Env = append(proc.CleanEnv(), "XDG_RUNTIME_DIR="+dir)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("systemctl --user %s: %v: %s", strings.Join(args, " "), err, out)
		}
		return nil
	}
	t.Cleanup(func() {
		proc.Unconfine(context.Background())
		proc.SetOOMScore(nil)
		_ = systemctl("revert", slice)
		_ = systemctl("stop", slice)
	})
	proc.SetOOMScore(func() int { return 777 })
	if err := proc.ConfineSlice(context.Background(), slice, 128<<20, func(err error) { t.Errorf("warned: %v", err) }); err != nil {
		t.Fatal(err)
	}
	// The limit as kamar sets it, with no swap nor MemoryHigh, has what goes over it killed at once: nothing here
	// changes the slice's properties.
	show := exec.Command("systemctl", "--user", "show", slice, "-p", "MemoryHigh", "-p", "MemorySwapMax")
	show.Env = append(proc.CleanEnv(), "XDG_RUNTIME_DIR="+dir)
	if out, err := show.Output(); err != nil || !strings.Contains(string(out), "MemoryHigh=infinity") || !strings.Contains(string(out), "MemorySwapMax=0") {
		t.Errorf("the slice is held to %q, %v: want no MemoryHigh and no swap", out, err)
	}

	src, head := pullSeven(t)
	seen := t.TempDir()
	where := func(name string) string {
		return fmt.Sprintf("cat /proc/self/cgroup > %s/%s.cgroup && cat /proc/self/oom_score_adj > %s/%s.oom", seen, name, seen, name)
	}
	f := Factory{Data: t.TempDir()}
	res, err := f.CheckMerged(context.Background(), MergeCheck{Source: src, FetchURL: src, Number: 7, Base: "main", Head: head,
		Setup: where("setup"), Gates: []gates.Gate{{Name: "where", Command: where("gate")}, {Name: "greedy", Command: "tail /dev/zero"}}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Setup == nil || !res.Setup.OK {
		t.Fatalf("setup: %+v", res.Setup)
	}
	for _, name := range []string{"setup", "gate"} {
		cgroup, _ := os.ReadFile(filepath.Join(seen, name+".cgroup"))
		oom, _ := os.ReadFile(filepath.Join(seen, name+".oom"))
		if !strings.Contains(string(cgroup), "/"+slice+"/") {
			t.Errorf("the %s runs out of the tasks' slice: %s", name, cgroup)
		}
		if strings.TrimSpace(string(oom)) != "777" {
			t.Errorf("the %s runs with oom_score_adj %q, not kamar's 777", name, oom)
		}
		t.Logf("the %s ran in %s with oom_score_adj %s", name, strings.TrimSpace(string(cgroup)), strings.TrimSpace(string(oom)))
	}
	if len(res.Gates) != 2 || !res.Gates[0].OK {
		t.Fatalf("gates: %+v", res.Gates)
	}
	greedy := res.Gates[1]
	if greedy.OK || greedy.TimedOut || !greedy.OutOfMemory {
		t.Errorf("the gate over the limit: ok %v, timed out %v, out of memory %v", greedy.OK, greedy.TimedOut, greedy.OutOfMemory)
	}
	if got := res.OutOfMemory(); len(got) != 1 || got[0] != "greedy" {
		t.Errorf("the check says %v ran out of memory", got)
	}
	own, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(own), slice) {
		t.Errorf("kamar runs inside the slice it limits: %s", own)
	}
	t.Logf("the greedy gate: exit %d, %s; kamar (pid %d) goes on in %s at %s", greedy.ExitCode, greedy.Output, os.Getpid(),
		strings.TrimSpace(string(own)), time.Now().Format(time.TimeOnly))
}

// pullSeven is a repository with an open pull request, #7, that adds a file to main, and its head.
func pullSeven(t *testing.T) (string, string) {
	t.Helper()
	src := source(t)
	git(t, src, "switch", "--quiet", "-c", "b7")
	if err := os.WriteFile(filepath.Join(src, "notes.md"), []byte("notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, src, "add", ".")
	git(t, src, "commit", "--quiet", "-m", "notes")
	head := git(t, src, "rev-parse", "HEAD")
	git(t, src, "update-ref", "refs/pull/7/head", head)
	git(t, src, "switch", "--quiet", "main")
	return src, head
}

// With no systemd to ask, the setup and the gates of a check on a moved base still start as a task's do, through
// what holds them to the tasks' limit: with the oom_score_adj kamar gives them, so that when memory runs out the
// kernel kills them before kamar.
func TestTheChecksOnAMovedBaseRunWithTheTasksOOMScore(t *testing.T) {
	t.Cleanup(func() { proc.SetOOMScore(nil) })
	proc.SetOOMScore(func() int { return 777 })
	src, head := pullSeven(t)
	seen := t.TempDir()
	score := func(name string) string { return fmt.Sprintf("cat /proc/self/oom_score_adj > %s/%s.oom", seen, name) }
	f := Factory{Data: t.TempDir()}
	res, err := f.CheckMerged(context.Background(), MergeCheck{Source: src, FetchURL: src, Number: 7, Base: "main", Head: head,
		Setup: score("setup"), Gates: []gates.Gate{{Name: "score", Command: score("gate")}}})
	if err != nil || !res.Passed() {
		t.Fatalf("the check: %+v, %v", res, err)
	}
	for _, name := range []string{"setup", "gate"} {
		oom, _ := os.ReadFile(filepath.Join(seen, name+".oom"))
		if strings.TrimSpace(string(oom)) != "777" {
			t.Errorf("the %s runs with oom_score_adj %q, not kamar's 777", name, oom)
		}
	}
	own, _ := os.ReadFile("/proc/self/oom_score_adj")
	t.Logf("the setup and the gate ran with oom_score_adj 777; kamar keeps its own, %s", strings.TrimSpace(string(own)))
}

// What kamar runs apart from any task, as the checks of a pull request on its moved base, would fill /tmp the same.
func TestTheSetupsAndGatesOfNoTaskHaveATemporaryFolderTooWhichGoesWithThem(t *testing.T) {
	seen := filepath.Join(t.TempDir(), "seen")
	pull, head := pullSeven(t)
	checks := Factory{Data: t.TempDir()}
	if res, err := checks.CheckMerged(t.Context(), MergeCheck{Source: pull, FetchURL: pull, Number: 7, Base: "main", Head: head, Setup: useTemp(seen, "setup"),
		Gates: []gates.Gate{{Name: "temp", Command: useTemp(seen, "gate") + ` && test -f "$TMPDIR/setup"`}}}); err != nil || !res.Passed() {
		t.Fatalf("checks = %+v, %v", res, err)
	}
	ready, src := readyRepo(t)
	prepare(t, ready, ReadyRepo{Source: src, Setup: useTemp(seen, "ready")})
	raw, _ := os.ReadFile(seen)
	dirs := strings.Fields(string(raw))
	if len(dirs) != 3 {
		t.Fatalf("the temporary folders were %q", dirs)
	}
	for i, f := range []Factory{checks, checks, ready} {
		if filepath.Dir(dirs[i]) != filepath.Join(f.Data, "tmp") {
			t.Errorf("the temporary folder %s is not in %s", dirs[i], f.Data)
		}
		if left := tempsLeft(f); len(left) > 0 {
			t.Errorf("%q is still there", left)
		}
	}
}
