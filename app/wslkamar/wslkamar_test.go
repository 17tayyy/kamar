package wslkamar

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// wsl runs a line as the app does in WSL, with home as the home folder and path as the PATH.
func wsl(t *testing.T, home, path, line string) (string, error) {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash here")
	}
	cmd := exec.Command(bash, "-c", line)
	cmd.Env = []string{"HOME=" + home, "PATH=" + path + ":/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// install puts in dir a kamar that says where it is and how it was run.
func install(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "kamar")
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho \"$0 $*\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTheAppFindsKamarWhereverItIs(t *testing.T) {
	home, elsewhere, onPath := t.TempDir(), filepath.Join(t.TempDir(), "my tools"), t.TempDir()
	if out, err := wsl(t, home, onPath, Installed); err == nil {
		t.Errorf("kamar is nowhere, and yet it is installed: %s", out)
	}
	says := func(want string) {
		t.Helper()
		if out, err := wsl(t, home, onPath, Installed); err != nil {
			t.Errorf("with %s, it is not installed: %v %s", want, err, out)
		}
		for line, args := range map[string]string{Worker: "worker", State: "worker state", Drain: "worker drain", Wait: "worker wait"} {
			if out, err := wsl(t, home, onPath, line); err != nil || out != want+" "+args {
				t.Errorf("%s = %q %v, want %s %s", line, out, err, want, args)
			}
		}
	}
	says(install(t, filepath.Join(home, ".local", "bin")))
	says(install(t, onPath))
	kamar := install(t, elsewhere)
	state := filepath.Join(home, ".local", "state", "kamar")
	if err := os.MkdirAll(state, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "program"), []byte(kamar+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	says(kamar)
}

// What keeps WSL on is not to stay there once the app ends, whose input it has.
func TestHoldRunsUntilItsInputEnds(t *testing.T) {
	p := exec.Command("bash", "-c", Hold)
	in, err := p.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Start(); err != nil {
		t.Skip("no bash here")
	}
	ended := make(chan error, 1)
	go func() { ended <- p.Wait() }()
	select {
	case err := <-ended:
		t.Fatalf("it ended at once: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	in.Close()
	select {
	case err := <-ended:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		_ = p.Process.Kill()
		t.Error("its input ended, and it goes on")
	}
}

func TestSignalReachesOnlyKamarWorker(t *testing.T) {
	if _, err := os.Stat("/proc/self/cmdline"); err != nil {
		t.Skip("no /proc here, which WSL has")
	}
	for _, c := range []struct {
		name string
		args []string
		dies bool
	}{
		{"kamar worker", []string{"-c", "sleep 30; :", "worker", "x"}, true},
		{"another program with the pid of one that ended", []string{"-c", "sleep 30; :"}, false},
	} {
		home := t.TempDir()
		p := exec.Command("sh", c.args...)
		if err := p.Start(); err != nil {
			t.Fatal(err)
		}
		ended := make(chan struct{})
		go func() { _ = p.Wait(); close(ended) }()
		state := filepath.Join(home, ".local", "state", "kamar")
		if err := os.MkdirAll(state, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(state, "worker.json"), fmt.Appendf(nil, `{"pid":%d,"tasks":[],"draining":false}`, p.Process.Pid), 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := wsl(t, home, "/usr/bin", Signal("15")); err != nil || out != "" {
			t.Errorf("%s: %q %v", c.name, out, err)
		}
		dies := false
		select {
		case <-ended:
			dies = true
		case <-time.After(300 * time.Millisecond):
		}
		if dies != c.dies {
			t.Errorf("%s: it ended = %v, want %v", c.name, dies, c.dies)
		}
		_ = p.Process.Kill()
		<-ended
	}
}
