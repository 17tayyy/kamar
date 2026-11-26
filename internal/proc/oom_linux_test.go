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
