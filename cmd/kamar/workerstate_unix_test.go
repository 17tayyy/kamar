//go:build unix

package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestTheDesktopAppAsksKamarWorkerToDrain(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if out, err := execute(t, "worker", "drain"); err != nil || strings.TrimSpace(out) != `{"running":false,"tasks":0,"draining":false}` {
		t.Fatalf("with no worker, drain = %q, %v", out, err)
	}

	drain := drainSignal()
	if err := (workerState{PID: os.Getpid(), Tasks: []string{"a", "b"}}).save(); err != nil {
		t.Fatal(err)
	}
	if out, err := execute(t, "worker", "state"); err != nil || strings.TrimSpace(out) != `{"running":true,"tasks":2,"draining":false}` {
		t.Errorf("state = %q, %v", out, err)
	}
	out, err := execute(t, "worker", "drain")
	if err != nil || strings.TrimSpace(out) != `{"running":true,"tasks":2,"draining":true}` {
		t.Errorf("drain = %q, %v", out, err)
	}
	select {
	case <-drain:
	case <-time.After(5 * time.Second):
		t.Fatal("kamar worker was not asked to drain")
	}

	forgetWorkerState()
	if out, _ := execute(t, "worker", "state"); strings.TrimSpace(out) != `{"running":false,"tasks":0,"draining":false}` {
		t.Errorf("after the worker stopped, state = %q", out)
	}
}
