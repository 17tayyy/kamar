//go:build linux

package factory

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestWhatATrialLeftRunningStopsButTheUsersClaude(t *testing.T) {
	dir := t.TempDir()
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("no sleep")
	}
	claude := filepath.Join(t.TempDir(), "claude")
	if err := os.Symlink(sleep, claude); err != nil {
		t.Fatal(err)
	}
	start := func(bin string) (*exec.Cmd, chan struct{}) {
		cmd := exec.Command(bin, "30")
		cmd.Dir = filepath.Join(dir)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() { cmd.Wait(); close(done) }()
		return cmd, done
	}
	server, serverDone := start(sleep)
	user, userDone := start(claude)
	defer server.Process.Kill()
	defer user.Process.Kill()
	time.Sleep(200 * time.Millisecond)
	stopProcessesIn(dir)
	select {
	case <-serverDone:
	case <-time.After(5 * time.Second):
		t.Error("what the agent left running still runs")
	}
	select {
	case <-userDone:
		t.Error("the user's Claude Code was stopped")
	default:
	}
}
