package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// The app can have this computer run tasks for kamar: it keeps kamar worker running in WSL, where the user's Claude,
// git and repositories are, hidden, starting it again if it stops, for as long as the user wants it.

const noWindow = 0x08000000

// wslCommand runs a shell line in the user's default WSL distribution, as a login shell so that the PATH is theirs.
func wslCommand(line string) *exec.Cmd {
	cmd := exec.Command("wsl.exe", "-e", "bash", "-lc", line)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: noWindow}
	return cmd
}

// workerReady says why kamar worker cannot run in WSL, or nothing when it can.
func workerReady() string {
	if err := wslCommand("true").Run(); err != nil {
		return "WSL is not available on this computer"
	}
	if err := wslCommand(`test -x "$HOME/.local/bin/kamar"`).Run(); err != nil {
		return "kamar is not installed in WSL, at ~/.local/bin/kamar"
	}
	return ""
}

// writeWorkerConfig writes kamar worker's settings in WSL, readable only by the user: the server, this computer's
// name, token and tasks at once, and the Access service token.
func writeWorkerConfig(server, token, machine string, slots int, accessID, accessSecret string) error {
	var b bytes.Buffer
	fmt.Fprintf(&b, "server: %s\nmachine: %s\nslots: %d\ntoken: %s\n", strconv.Quote(server), strconv.Quote(machine), slots, strconv.Quote(token))
	if accessID != "" {
		fmt.Fprintf(&b, "access_id: %s\naccess_secret: %s\n", strconv.Quote(accessID), strconv.Quote(accessSecret))
	}
	cmd := wslCommand(`umask 077; mkdir -p "${XDG_CONFIG_HOME:-$HOME/.config}/kamar" && cat > "${XDG_CONFIG_HOME:-$HOME/.config}/kamar/worker.yaml"`)
	cmd.Stdin = &b
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("writing kamar worker's settings in WSL: %v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// worker is kamar worker as the app runs it.
type worker struct {
	mu      sync.Mutex
	want    bool
	cmd     *exec.Cmd
	since   time.Time
	problem string
}

func workerLog() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "Kamar", "worker.log")
}

// start runs kamar worker until stop, starting it again a while after it stops.
func (w *worker) start() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.want = true
	if w.cmd == nil {
		w.launch()
	}
}

// launch starts kamar worker once; the lock is held.
func (w *worker) launch() {
	if why := workerReady(); why != "" {
		w.problem = why
		go w.retry(time.Minute)
		return
	}
	_ = os.MkdirAll(filepath.Dir(workerLog()), 0o700)
	log, err := os.OpenFile(workerLog(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		w.problem = err.Error()
		return
	}
	cmd := wslCommand(`exec "$HOME/.local/bin/kamar" worker`)
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		log.Close()
		w.problem = err.Error()
		go w.retry(time.Minute)
		return
	}
	w.cmd, w.since, w.problem = cmd, time.Now(), ""
	go func() {
		err := cmd.Wait()
		log.Close()
		w.mu.Lock()
		w.cmd = nil
		ran := time.Since(w.since)
		if w.want && err != nil {
			w.problem = "kamar worker stopped: " + err.Error()
		}
		w.mu.Unlock()
		wait := 5 * time.Second
		if ran < 30*time.Second {
			wait = time.Minute
		}
		w.retry(wait)
	}()
}

func (w *worker) retry(after time.Duration) {
	time.Sleep(after)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.want && w.cmd == nil {
		w.launch()
	}
}

// stop stops kamar worker, and keeps it stopped.
func (w *worker) stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.want = false
	if w.cmd != nil && w.cmd.Process != nil {
		_ = w.cmd.Process.Kill()
	}
	_ = wslCommand(`pkill -f "$HOME/.local/bin/kamar worker"`).Run()
}

// state is what the page shows of kamar worker here.
func (w *worker) state() (running bool, problem string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.cmd != nil, w.problem
}
