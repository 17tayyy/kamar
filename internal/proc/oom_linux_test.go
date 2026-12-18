package proc

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestProcessesRunWithTheOOMScoreSet(t *testing.T) {
	read := func(pid int) string {
		data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/oom_score_adj")
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(data))
	}
	own := read(os.Getpid())
	start := func() string {
		cmd := Command("sleep", "5")
		if err := Start(cmd); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
		return read(cmd.Process.Pid)
	}
	if got := start(); got != own {
		t.Errorf("with no score set, a process runs with oom_score_adj %s, not kamar's own %s", got, own)
	}
	SetOOMScore(func() int { return 500 })
	t.Cleanup(func() { SetOOMScore(nil) })
	if got := start(); got != "500" {
		t.Errorf("a process runs with oom_score_adj %s, not 500", got)
	}
}

// A process that reads its oom_score_adj as soon as it starts, as a gate's first command may, already runs with the
// score set: kamar gives it before the process runs, not after it started.
func TestAProcessHasTheOOMScoreFromItsFirstInstruction(t *testing.T) {
	SetOOMScore(func() int { return 777 })
	t.Cleanup(func() { SetOOMScore(nil) })
	for i := range 200 {
		cmd := Command("cat", "/proc/self/oom_score_adj")
		var out strings.Builder
		cmd.Stdout = &out
		if err := Start(cmd); err != nil {
			t.Fatal(err)
		}
		if err := cmd.Wait(); err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(out.String()); got != "777" {
			t.Fatalf("start %d: the process read oom_score_adj %q, not 777", i, got)
		}
	}
}
