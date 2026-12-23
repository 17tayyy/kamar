//go:build unix

package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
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

// The service that joining leaves and the desktop app may both start kamar worker here: with the same worker.yaml, the
// server would hand the second the tasks the first runs.
func TestOnlyOneKamarWorkerRunsHere(t *testing.T) {
	config := workerHome(t)
	home := os.Getenv("HOME")
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	t.Setenv("KAMAR_DATA", filepath.Join(home, "data"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	claude := filepath.Join(home, "claude")
	for file, text := range map[string]string{
		config: "server: http://127.0.0.1:1\ntoken: t\nmachine: desk\n",
		claude: "#!/bin/sh\necho '{\"loggedIn\": false}'\nexit 1\n",
	} {
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"worker", "--claude", claude, "--author", "Ada <ada@example.com>"}

	unlock, ok, err := lockWorker()
	if err != nil || !ok {
		t.Fatalf("the first kamar worker takes the lock: %v, %v", ok, err)
	}
	if err := (workerState{PID: os.Getpid(), Tasks: []string{"a", "b"}, Locked: true}).save(); err != nil {
		t.Fatal(err)
	}
	if out, err := execute(t, args...); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("runs here already (process %d)", os.Getpid())) {
		t.Fatalf("a second kamar worker started: %v\n%s", err, out)
	}
	if out, _ := execute(t, "worker", "state"); strings.TrimSpace(out) != `{"running":true,"tasks":2,"draining":false}` {
		t.Errorf("after a second one tried, the first says %q", out)
	}

	// Killed, it leaves its state behind, and its pid may be that of another program after a restart.
	unlock()
	if out, _ := execute(t, "worker", "state"); strings.TrimSpace(out) != `{"running":false,"tasks":0,"draining":false}` {
		t.Errorf("once the first ended, state = %q", out)
	}
	if out, err := executeUntil(t, "running here, as", args...); err != nil {
		t.Errorf("once the first ended, the second = %v\n%s", err, out)
	}
}

// The desktop app runs kamar worker wait to know when the kamar worker of a service ends, and to keep WSL on until then.
func TestWaitingForKamarWorkerToEnd(t *testing.T) {
	was := workerLook
	defer func() { workerLook = was }()
	workerLook = 20 * time.Millisecond
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	wait := func() (chan error, *io.PipeWriter) {
		in, open := io.Pipe()
		cmd := newRootCmd()
		cmd.SetArgs([]string{"worker", "wait"})
		cmd.SetIn(in)
		cmd.SetOut(io.Discard)
		done := make(chan error, 1)
		go func() { done <- cmd.Execute() }()
		return done, open
	}
	ends := func(done chan error, what string) error {
		t.Helper()
		select {
		case err := <-done:
			return err
		case <-time.After(5 * time.Second):
			t.Fatal(what)
			return nil
		}
	}
	goesOn := func(done chan error, what string) {
		t.Helper()
		select {
		case err := <-done:
			t.Fatalf("%s: %v", what, err)
		case <-time.After(10 * workerLook):
		}
	}

	done, _ := wait()
	if err := ends(done, "with none running, it waits"); err != nil {
		t.Errorf("with none running = %v", err)
	}

	unlock, ok, err := lockWorker()
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := (workerState{PID: os.Getpid(), Locked: true}).save(); err != nil {
		t.Fatal(err)
	}
	done, open := wait()
	goesOn(done, "it did not wait for the one that runs")
	open.Close()
	if err := ends(done, "with its input closed, it waits"); err == nil {
		t.Error("with its input closed, it says that kamar worker ended")
	}

	done, _ = wait()
	goesOn(done, "it did not wait for the one that runs")
	unlock()
	if err := ends(done, "once kamar worker ended, it waits"); err != nil {
		t.Errorf("once kamar worker ended = %v", err)
	}
}
