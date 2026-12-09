package gates

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/proc"
)

// A gate that takes more memory than the limit of the task's processes is the one the kernel kills: kamar, which
// starts it from outside the limit, goes on, and says why the gate failed.
func TestAGateOverTheMemoryLimitDiesAndKamarGoesOn(t *testing.T) {
	if os.Getenv("KAMAR_TEST_SYSTEMD") == "" {
		t.Skip("set KAMAR_TEST_SYSTEMD to try it with this computer's systemd user manager")
	}
	// Not under kamar-test.slice, which the test of internal/proc stops while this one may run.
	const slice = "kamar_gates_test.slice"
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
		_ = systemctl("revert", slice)
		_ = systemctl("stop", slice)
	})
	if err := proc.ConfineSlice(context.Background(), slice, 64<<20, func(err error) { t.Errorf("warned: %v", err) }); err != nil {
		t.Fatal(err)
	}
	// With swap, the slice would page out what goes past its limit for a long while before the kernel kills anything,
	// and past MemoryHigh the kernel slows the gate down to reclaim, which without swap it cannot.
	if err := systemctl("set-property", "--runtime", slice, "MemorySwapMax=0", "MemoryHigh=infinity"); err != nil {
		t.Fatal(err)
	}
	// tail keeps the line it reads, and /dev/zero has none that ends.
	start := time.Now()
	out := Run(context.Background(), t.TempDir(), []Gate{{Name: "greedy", Command: "tail /dev/zero"}, {Name: "after", Command: "echo still here"}}, 2*time.Minute)
	greedy, after := out[0], out[1]
	t.Logf("the greedy gate ended in %s with exit %d: %s", time.Since(start).Round(time.Millisecond), greedy.ExitCode, greedy.Output)
	if greedy.OK || greedy.TimedOut || !greedy.OutOfMemory {
		t.Errorf("the gate over the limit: ok %v, timed out %v, out of memory %v, want it killed for memory", greedy.OK, greedy.TimedOut, greedy.OutOfMemory)
	}
	if !strings.Contains(greedy.Output, "memory limit") {
		t.Errorf("its output does not say why it died: %q", greedy.Output)
	}
	if !after.OK || after.Output != "still here" {
		t.Errorf("the gate after it: %+v", after)
	}
	// A gate of another task that dies by a signal while this one goes over the limit is not said to: the kills
	// counted are those of each gate's own scope.
	other := make(chan Outcome, 1)
	go func() {
		other <- Run(context.Background(), t.TempDir(), []Gate{{Name: "killed", Command: "sleep 1; kill -KILL $$"}}, time.Minute)[0]
	}()
	time.Sleep(200 * time.Millisecond)
	again := Run(context.Background(), t.TempDir(), []Gate{{Name: "greedy", Command: "tail /dev/zero"}}, 2*time.Minute)[0]
	killed := <-other
	if !again.OutOfMemory {
		t.Errorf("the greedy gate, beside another: %+v", again)
	}
	if killed.OK || killed.OutOfMemory || strings.Contains(killed.Output, "memory limit") {
		t.Errorf("the gate killed by a signal while another went over the limit: out of memory %v, %q", killed.OutOfMemory, killed.Output)
	}
	t.Logf("beside it, the gate killed by a signal ended with exit %d, not said out of memory: %q", killed.ExitCode, killed.Output)
	own, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(own), slice) {
		t.Errorf("kamar runs inside the slice it limits: %s", own)
	}
	if n := proc.OOMKills(); n < 1 {
		t.Errorf("the slice counts %d kills for memory", n)
	}
	t.Logf("kamar (pid %d) goes on, in %s", os.Getpid(), strings.TrimSpace(string(own)))
}
