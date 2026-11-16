package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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
	if err := wslCommand(`command -v claude >/dev/null`).Run(); err != nil {
		return "Claude Code is not installed in WSL: install it there and sign in with claude"
	}
	return ""
}

// installScript downloads the server's kamar into WSL, checked against the sum the server gives, reading curl's
// settings, which hold the tokens, from its input rather than from its arguments, which others on the machine see.
const installScript = `set -e
[ "$(uname -m)" = x86_64 ] || { echo "WSL here runs on $(uname -m): install kamar there yourself"; exit 1; }
mkdir -p "$HOME/.local/bin"
tmp="$HOME/.local/bin/.kamar.new"
head=$(mktemp)
trap 'rm -f "$head" "$tmp"' EXIT
curl -fsSL -K - -D "$head" -o "$tmp" "$1"
want=$(grep -i '^x-kamar-sha256:' "$head" | tr -d '\r' | awk '{print $2}')
got=$(sha256sum "$tmp" | awk '{print $1}')
[ -n "$want" ] && [ "$want" = "$got" ] || { echo "the kamar downloaded is not the one the server meant to send"; exit 1; }
chmod 755 "$tmp"
mv "$tmp" "$HOME/.local/bin/kamar"`

// installKamar puts the server's kamar in WSL when it is not there, so that a new computer needs nothing by hand
// but Claude Code.
func installKamar(server, token, accessID, accessSecret string) error {
	if wslCommand(`test -x "$HOME/.local/bin/kamar"`).Run() == nil {
		return nil
	}
	var conf bytes.Buffer
	fmt.Fprintf(&conf, "header = %s\n", strconv.Quote("Authorization: Bearer "+token))
	if accessID != "" {
		fmt.Fprintf(&conf, "header = %s\nheader = %s\n", strconv.Quote("CF-Access-Client-Id: "+accessID), strconv.Quote("CF-Access-Client-Secret: "+accessSecret))
	}
	cmd := exec.Command("wsl.exe", "-e", "bash", "-c", installScript, "kamar-install", strings.TrimSuffix(server, "/")+"/api/worker/kamar")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: noWindow}
	cmd.Stdin = &conf
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("installing kamar in WSL: %v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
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
	_ = wslCommand(`pkill -f "$HOME/.local/bin/kamar worker"; pkill -f "kamar/[w]hisper.py"`).Run()
}

// state is what the page shows of kamar worker here.
func (w *worker) state() (running bool, problem string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.cmd != nil, w.problem
}

const newConsole = 0x00000010

// projectName is a name of kamar's projects that a shell line can carry as it is.
var projectName = regexp.MustCompile(`^[\p{L}\p{N} ._-]{0,80}$`)

// openStrange opens a terminal on this computer with Claude Code in WSL as Strange, kamar claude, about one project
// when project is set. The terminal stays open when kamar claude fails, for the user to read why.
func openStrange(project string) error {
	if !projectName.MatchString(project) {
		return fmt.Errorf("%q is not a project of kamar's", project)
	}
	line := `"$HOME/.local/bin/kamar" claude`
	if project != "" {
		line += " --project '" + project + "'"
	}
	line += ` || { echo; read -r -p "Press Enter to close. "; }`
	cmd := exec.Command("wsl.exe", "-e", "bash", "-lc", line)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: newConsole}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
