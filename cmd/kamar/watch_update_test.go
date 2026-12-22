//go:build unix

package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/upgrade"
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

// untried is an updater whose kamar installed another that has not started yet, and the paths of both.
func untried(t *testing.T) (up *upgrade.Updater, exe string) {
	t.Helper()
	data := t.TempDir()
	exe = filepath.Join(t.TempDir(), "kamar")
	for path, text := range map[string]string{exe: "new", exe + ".prev": "before",
		filepath.Join(data, "update.json"): `{"trying": {"version": "v1.1.0", "previous": "v1.0.0"}}`} {
		if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return &upgrade.Updater{Data: data, Exe: exe, Version: "v1.0.0", Say: func(line string) { t.Log(line) }}, exe
}

func TestToldToStopWhileItClosesPutsTheKamarBeforeBackAtOnce(t *testing.T) {
	up, exe := untried(t)
	next := newSuccession(up)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	var heard atomic.Int32
	next.stopWhenTold(func() {
		heard.Add(1)
		stop()
	})
	t.Cleanup(func() { signal.Reset(os.Interrupt, syscall.SIGTERM) })
	if next.told() {
		t.Fatal("told to stop before anyone said so")
	}
	// kamar serve is still closing all along: nothing here waits for run.
	stop()
	for i := range 2 {
		if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(10 * time.Second)
		// Each signal has to be heard before run lets go of them: one that came after would end the tests.
		for int(heard.Load()) <= i || !next.told() || inPlace(t, exe) != "before" {
			if time.Now().After(deadline) {
				t.Fatalf("after signal %d, %d heard, told %v and the program in place is the %q one", i+1, heard.Load(), next.told(), inPlace(t, exe))
			}
			time.Sleep(time.Millisecond)
		}
	}
	<-ctx.Done()
	if err := next.run(); err != nil {
		t.Errorf("run = %v; want kamar to end as told", err)
	}
}

func inPlace(t *testing.T, exe string) string {
	b, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Whatever kamar is doing when it is told to stop, closing to give way to a version just installed, starting its watcher
// or watching it, the next start must find a kamar that has served, and nothing left of the update.
func TestStoppedAsItUpdatesItselfKamarLeavesOneThatServedInPlace(t *testing.T) {
	if runtime.GOOS+"/"+runtime.GOARCH != upgrade.Platform {
		t.Skip("builds of main are for " + upgrade.Platform)
	}
	for name, c := range map[string]struct {
		group bool
		when  func(pid int)
	}{
		"told alone, as launchd does":                  {false, func(int) {}},
		"told with all its processes, as systemd does": {true, func(int) {}},
		"told a moment later":                          {true, func(int) { time.Sleep(20 * time.Millisecond) }},
		// The watcher does not take the signals yet: one ends it with the new version still set aside.
		"told as the watcher starts": {true, untilItWatches},
		"told as the new one starts": {true, func(pid int) {
			untilItWatches(pid)
			time.Sleep(200 * time.Millisecond)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			const sha = "bbbbbbb222222222222222222222222222222222"
			gh := buildOfMain(t, sha, "#!/bin/sh\nif [ \"$1\" = version ]; then echo kamar bbbbbbb; exit; fi\nexec sleep 60\n")
			home, data, bin := t.TempDir(), t.TempDir(), t.TempDir()
			exe := filepath.Join(bin, "kamar")
			self, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			copyProgram(t, self, exe)
			served, err := os.Stat(exe)
			if err != nil {
				t.Fatal(err)
			}
			settings := filepath.Join(home, ".config", "kamar")
			if err := os.MkdirAll(settings, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(settings, "kamar.yaml"), []byte("update: {on: true, api: \""+gh+"\"}\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			claude := filepath.Join(bin, "claude")
			if err := os.WriteFile(claude, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			// Only now: a program still open to write in one test cannot run once another has forked meanwhile.
			t.Parallel()
			cmd := exec.Command(exe, "serve", "--listen", "127.0.0.1:0", "--watch", "0", "--claude", claude, "--author", "Ada <ada@example.com>")
			cmd.Env = append(os.Environ(), "HOME="+home, "XDG_CONFIG_HOME="+filepath.Join(home, ".config"), "KAMAR_DATA="+data, "KAMAR_TEST_RELEASE=aaaaaaa")
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			out, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			cmd.Stderr = cmd.Stdout
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
			hung := time.AfterFunc(time.Minute, func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
			defer hung.Stop()
			to := cmd.Process.Pid
			if c.group {
				to = -to
			}
			ended := make(chan struct{})
			var said strings.Builder
			for lines := bufio.NewScanner(out); lines.Scan(); {
				fmt.Fprintln(&said, lines.Text())
				if strings.Contains(lines.Text(), "installed kamar bbbbbbb") {
					go func() {
						c.when(cmd.Process.Pid)
						for {
							_ = syscall.Kill(to, syscall.SIGTERM)
							select {
							case <-ended:
								return
							case <-time.After(5 * time.Millisecond):
							}
						}
					}()
				}
			}
			err = cmd.Wait()
			close(ended)
			t.Logf("kamar ended (%v) and said:\n%s", err, &said)
			if !strings.Contains(said.String(), "installed kamar bbbbbbb") {
				t.Fatal("it installed nothing")
			}
			if now, err := os.Stat(exe); err != nil || !os.SameFile(served, now) {
				t.Errorf("the next start would run the new version with nobody watching it (%v)", err)
			}
			// A watcher that ended before it took the signals leaves what was set aside for the next start to clear.
			next := &upgrade.Updater{Data: data, Exe: exe, Version: "aaaaaaa", Say: func(line string) { t.Log(line) }}
			if err := next.Started(); err != nil {
				t.Errorf("the next start: %v", err)
			}
			state, err := os.ReadFile(filepath.Join(data, "update.json"))
			if err != nil {
				t.Fatal(err)
			}
			for _, left := range []string{`"trying"`, `"failed"`, `"problem"`} {
				if strings.Contains(string(state), left) {
					t.Errorf("the next start leaves %s in update.json: %s", left, state)
				}
			}
			if _, err := os.Stat(exe + ".next"); !os.IsNotExist(err) {
				t.Errorf("the next start leaves the version set aside: %v", err)
			}
		})
	}
}

// untilItWatches waits for the kamar serve of pid to become the watcher of the version it installed, or to end.
func untilItWatches(pid int) {
	for {
		args, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
		if err != nil || len(args) == 0 || bytes.Contains(args, []byte("\x00watch-update\x00")) {
			return
		}
	}
}

// buildOfMain is the address of an API like GitHub's with one build of main, at sha, whose kamar is program.
func buildOfMain(t *testing.T, sha, program string) string {
	t.Helper()
	version := sha[:7]
	sum := sha256.Sum256([]byte(program))
	var build bytes.Buffer
	z := zip.NewWriter(&build)
	for name, text := range map[string]string{upgrade.ServerBinary(): program, "SHA256SUMS": hex.EncodeToString(sum[:]) + "  " + upgrade.ServerBinary() + "\n"} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, text)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	mux.HandleFunc("/repos/17tayyy/kamar/releases", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `[{"tag_name": "build-%s", "target_commitish": %q, "prerelease": true, "assets": [{"name": "kamar-%s.zip", "url": "%s/zip"}]}]`,
			version, sha, version, srv.URL)
	})
	mux.HandleFunc("/repos/17tayyy/kamar/compare/", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, `{"status": "ahead"}`) })
	mux.HandleFunc("/zip", func(w http.ResponseWriter, _ *http.Request) { w.Write(build.Bytes()) })
	return srv.URL
}
