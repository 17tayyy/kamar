//go:build unix

package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/exetest"
	"github.com/17tayyy/kamar/internal/proc"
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
	exetest.Write(t, claude, "#!/bin/sh\necho '{\"loggedIn\": false}'\nexit 1\n")
	for file, text := range map[string]string{
		config: "server: http://127.0.0.1:1\ntoken: t\nmachine: desk\n",
	} {
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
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

// waiting is kamar worker wait as the desktop app runs it: what it ends with, and its input, open until closed.
func waiting(t *testing.T) (chan error, *io.PipeWriter) {
	t.Helper()
	was := workerLook
	workerLook = 20 * time.Millisecond
	in, open := io.Pipe()
	cmd := newRootCmd()
	cmd.SetArgs([]string{"worker", "wait"})
	cmd.SetIn(in)
	cmd.SetOut(io.Discard)
	done, ended := make(chan error, 1), make(chan struct{})
	go func() { defer close(ended); done <- cmd.Execute() }()
	t.Cleanup(func() { open.Close(); <-ended; workerLook = was })
	return done, open
}

func ends(t *testing.T, done chan error, what string) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal(what)
		return nil
	}
}

func goesOn(t *testing.T, done chan error, what string) {
	t.Helper()
	select {
	case err := <-done:
		t.Fatalf("%s: %v", what, err)
	case <-time.After(200 * time.Millisecond):
	}
}

// The desktop app runs kamar worker wait to know when the kamar worker of a service ends, and to keep WSL on until then.
func TestWaitingForKamarWorkerToEnd(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	done, _ := waiting(t)
	if err := ends(t, done, "with none running, it waits"); err != nil {
		t.Errorf("with none running = %v", err)
	}

	unlock, ok, err := lockWorker()
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := (workerState{PID: os.Getpid(), Locked: true}).save(); err != nil {
		t.Fatal(err)
	}
	done, open := waiting(t)
	goesOn(t, done, "it did not wait for the one that runs")
	open.Close()
	if err := ends(t, done, "with its input closed, it waits"); err == nil {
		t.Error("with its input closed, it says that kamar worker ended")
	}

	done, _ = waiting(t)
	goesOn(t, done, "it did not wait for the one that runs")
	unlock()
	if err := ends(t, done, "once kamar worker ended, it waits"); err != nil {
		t.Errorf("once kamar worker ended = %v", err)
	}
}

// A service may start another at once, as systemd does by default in 100 ms: with no moment without one, the one it
// waited for ended all the same.
func TestWaitingForAKamarWorkerThatAnotherReplaces(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	unlock, ok, err := lockWorker()
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	defer unlock()
	first := exec.Command("sleep", "60")
	if err := first.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Process.Kill(); _ = first.Wait() }()
	if err := (workerState{PID: first.Process.Pid, Locked: true}).save(); err != nil {
		t.Fatal(err)
	}
	done, _ := waiting(t)
	goesOn(t, done, "it did not wait for the one that runs")
	if err := (workerState{PID: os.Getpid(), Locked: true}).save(); err != nil {
		t.Fatal(err)
	}
	if err := ends(t, done, "another took its place, and it waits"); err != nil {
		t.Errorf("once another took its place = %v", err)
	}
}

// Between the lock and its state kamar worker takes a moment to start, in which the desktop app would start its own.
func TestAKamarWorkerThatStartsRunsAlready(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	// The one before was killed, and left its state.
	if err := (workerState{PID: 2147483646, Tasks: []string{"a"}, Locked: true}).save(); err != nil {
		t.Fatal(err)
	}
	unlock, ok, err := lockWorker()
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if out, err := execute(t, "worker", "state"); err != nil || strings.TrimSpace(out) != `{"running":true,"tasks":0,"draining":false}` {
		t.Errorf("as it starts, state = %q, %v", out, err)
	}
	if out, err := execute(t, "worker", "drain"); err == nil || !strings.Contains(err.Error(), "is starting") {
		t.Errorf("as it starts, drain = %q, %v", out, err)
	}
	done, _ := waiting(t)
	goesOn(t, done, "it did not wait for the one that starts")
	unlock()
	if err := ends(t, done, "it ended as it started, and it waits"); err != nil {
		t.Errorf("once it ended = %v", err)
	}
	if out, _ := execute(t, "worker", "state"); strings.TrimSpace(out) != `{"running":false,"tasks":0,"draining":false}` {
		t.Errorf("once it ended, state = %q", out)
	}
}

// The user may work with the folder the tasks have: kamar worker takes the one it starts with as theirs, and only as it
// goes on in the process of the one before, as after an update, may that folder be the tasks' alone.
func TestKamarWorkerTellsTheUsersClaudeFolderFromTheTasksOnlyAsItWasUpdated(t *testing.T) {
	for _, c := range []struct {
		name string
		pid  int
		want string
	}{
		{"started anew", 0, ".claude-work"},
		{"after another that was killed", 1 << 30, ".claude-work"},
		{"just updated", os.Getpid(), ".claude"},
	} {
		t.Run(c.name, func(t *testing.T) {
			config := workerHome(t)
			home := os.Getenv("HOME")
			t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
			t.Setenv("KAMAR_DATA", filepath.Join(home, "data"))
			t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude-work"))
			t.Setenv("KAMAR_USER_CLAUDE_CONFIG_DIR", "")
			os.Unsetenv("KAMAR_USER_CLAUDE_CONFIG_DIR")
			claude := filepath.Join(home, "claude")
			exetest.Write(t, claude, "#!/bin/sh\necho '{\"loggedIn\": false}'\nexit 1\n")
			for file, text := range map[string]string{
				config:                              "server: http://127.0.0.1:1\ntoken: t\nmachine: desk\nclaude_config: ~/.claude-work\n",
				filepath.Join(home, ".claude.json"): "{}",
				filepath.Join(home, ".claude-work", ".claude.json"): "{}",
			} {
				if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if c.pid != 0 {
				if err := (workerState{PID: c.pid, Locked: true}).save(); err != nil {
					t.Fatal(err)
				}
			}
			if out, err := executeUntil(t, "running here, as", "worker", "--claude", claude, "--author", "Ada <ada@example.com>"); err != nil {
				t.Fatalf("kamar worker = %v\n%s", err, out)
			}
			if got, want := proc.UserClaudeConfig(), filepath.Join(home, c.want); got != want {
				t.Errorf("the user's folder is %s, not %s", got, want)
			}
		})
	}
}
