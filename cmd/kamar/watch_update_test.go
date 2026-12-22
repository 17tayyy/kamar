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
)

// firstStart has this kamar watch the first start of the program newKamar puts at its path, with the one before kept
// next to it, and returns what they said and update.json at the end.
func firstStart(t *testing.T, newKamar func(path string), args ...string) (said, state string) {
	t.Helper()
	data, bin := t.TempDir(), t.TempDir()
	exe := filepath.Join(bin, "kamar")
	newKamar(exe)
	if err := os.WriteFile(exe+".prev", []byte("#!/bin/sh\necho \"the kamar before runs: $*\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	trying := fmt.Sprintf(`{"trying": {"version": %q, "previous": "v1.0.0"}}`, release)
	if err := os.WriteFile(filepath.Join(data, "update.json"), []byte(trying), 0o600); err != nil {
		t.Fatal(err)
	}
	// A database that cannot open, so that a kamar serve that starts here ends before it serves.
	if err := os.Mkdir(filepath.Join(data, "kamar.db"), 0o755); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), self, append([]string{"watch-update", exe, "--"}, args...)...)
	cmd.Env = append(os.Environ(), "HOME="+t.TempDir(), "KAMAR_DATA="+data)
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("watch-update: %v\n%s", err, out)
	}
	st, err := os.ReadFile(filepath.Join(data, "update.json"))
	if err != nil {
		t.Fatal(err)
	}
	return string(out), string(st)
}

func TestTheKamarBeforeServesWhenTheNewOneDiesAsItStarts(t *testing.T) {
	crash := func(path string) {
		if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	said, state := firstStart(t, crash, "serve", "--agents", "2")
	if !strings.Contains(said, "the kamar before runs: serve --agents 2") || !strings.Contains(state, "exit status 3") {
		t.Errorf("it said:\n%s\nupdate.json: %s", said, state)
	}
}

// A new version that notices by itself that it cannot serve leaves the kamar before to its watcher.
func TestAWatchedServeThatFailsLeavesTheKamarBeforeToItsWatcher(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	said, state := firstStart(t, func(path string) { copyProgram(t, self, path) }, "serve", "--listen", "")
	if !strings.Contains(said, "stopped before it ever served") || !strings.Contains(said, "the kamar before runs: serve --listen ") ||
		!strings.Contains(state, `"failed"`) {
		t.Errorf("it said:\n%s\nupdate.json: %s", said, state)
	}
}

func copyProgram(t *testing.T, from, to string) {
	t.Helper()
	in, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}
