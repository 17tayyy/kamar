package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/17tayyy/kamar/app/keeper"
	"github.com/17tayyy/kamar/app/notice"
	"github.com/17tayyy/kamar/app/workerfile"
	"github.com/17tayyy/kamar/app/wslkamar"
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
	if err := wslCommand(wslkamar.Installed).Run(); err != nil {
		return "kamar is not installed in WSL"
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
	if wslCommand(wslkamar.Installed).Run() == nil {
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

// readWorkerYAML prints kamar worker's settings in WSL, or nothing when it has none.
const readWorkerYAML = `f="${XDG_CONFIG_HOME:-$HOME/.config}/kamar/worker.yaml"; [ ! -e "$f" ] || cat "$f"`

// joinedAs is the name WSL joined server with, or nothing when it did not, or cannot be asked.
func joinedAs(server string) string {
	cmd := wslCommand(readWorkerYAML)
	cmd.Stderr = io.Discard
	out, err := within(cmd, 10*time.Second)
	if err != nil {
		return ""
	}
	return workerfile.Machine(out, server)
}

// writeWorkerConfig writes kamar worker's settings in WSL, readable only by the user: the server, this computer's
// name, token and tasks at once, and the Access service token, keeping what else worker.yaml had, such as memory, and
// with keepSlots its tasks at once.
func writeWorkerConfig(server, token, machine string, slots int, keepSlots bool, accessID, accessSecret string) error {
	old, err := wslCommand(readWorkerYAML).Output()
	if err != nil {
		return fmt.Errorf("reading kamar worker's settings in WSL: %v", err)
	}
	data, err := workerfile.Merge(old, workerfile.Connection{Server: server, Machine: machine, Token: token, Slots: slots, KeepSlots: keepSlots,
		AccessID: accessID, AccessSecret: accessSecret})
	if err != nil {
		return fmt.Errorf("kamar worker's settings in WSL, worker.yaml: %v", err)
	}
	cmd := wslCommand(`umask 077; mkdir -p "${XDG_CONFIG_HOME:-$HOME/.config}/kamar" && cat > "${XDG_CONFIG_HOME:-$HOME/.config}/kamar/worker.yaml"`)
	cmd.Stdin = bytes.NewReader(data)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("writing kamar worker's settings in WSL: %v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// wsl runs kamar worker in WSL, for the keeper, and hands show the notifications the worker gives the app.
type wsl struct{ show func(notice.Notice) }

func newKeeper(show func(notice.Notice)) *keeper.Keeper {
	return &keeper.Keeper{Host: wsl{show}, Log: log.Printf}
}

func workerLog() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "Kamar", "worker.log")
}

func (wsl) Ready() string { return workerReady() }

func (h wsl) Start() (keeper.Process, error) {
	_ = os.MkdirAll(filepath.Dir(workerLog()), 0o700)
	out, err := os.OpenFile(workerLog(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	cmd := wslCommand(wslkamar.Worker)
	lines := &notice.Writer{W: out, Show: h.show}
	cmd.Stdout, cmd.Stderr = lines, out
	if err := cmd.Start(); err != nil {
		out.Close()
		return nil, err
	}
	return wslProcess{cmd, out}, nil
}

// Follow runs kamar worker wait, whose wsl.exe keeps WSL on.
func (wsl) Follow() (keeper.Process, error) { return whileTheAppRuns(wslkamar.Wait) }

func (wsl) Hold() (keeper.Process, error) { return whileTheAppRuns(wslkamar.Hold) }

// whileTheAppRuns starts a line that ends too when its input does, as when the app ends.
func whileTheAppRuns(line string) (keeper.Process, error) {
	cmd := wslCommand(line)
	if _, err := cmd.StdinPipe(); err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return wslProcess{cmd: cmd}, nil
}

func (wsl) State() (keeper.Report, error) {
	return report(wslkamar.State)
}
func (wsl) Drain() (keeper.Report, error) {
	return report(wslkamar.Drain)
}

// Terminate stops kamar worker in WSL: with SIGINT, signal 2, when cancel says the user cancels its tasks, as Ctrl-C
// does, or else with SIGTERM, signal 15, for them to go on once it is back.
func (wsl) Terminate(cancel bool) error {
	sig := "15"
	if cancel {
		sig = "2"
	}
	_, err := within(wslCommand(wslkamar.Signal(sig)), 10*time.Second)
	return err
}

// runKamar runs a line of kamar's in WSL and returns what it says.
func runKamar(line string) (string, error) {
	out, err := within(wslCommand(line), 40*time.Second)
	return strings.TrimSpace(string(out)), err
}

// report runs a kamar worker command that prints its report, as the last line of what it says.
func report(line string) (keeper.Report, error) {
	var r keeper.Report
	out, err := within(wslCommand(line), 20*time.Second)
	said := strings.TrimSpace(string(out))
	if err != nil {
		return r, fmt.Errorf("%v %s", err, said)
	}
	last := said[strings.LastIndexByte(said, '\n')+1:]
	if err := json.Unmarshal([]byte(last), &r); err != nil {
		return r, fmt.Errorf("kamar worker said %q", said)
	}
	return r, nil
}

// tooLong is why a command that took longer than it may was killed.
type tooLong time.Duration

func (t tooLong) Error() string { return fmt.Sprintf("it took longer than %s", time.Duration(t)) }
func (tooLong) Timeout() bool   { return true }

// within runs cmd, and kills it when it takes longer than limit.
func within(cmd *exec.Cmd, limit time.Duration) ([]byte, error) {
	var out bytes.Buffer
	cmd.Stdout = &out
	if cmd.Stderr == nil {
		cmd.Stderr = &out
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return out.Bytes(), err
	case <-time.After(limit):
		_ = cmd.Process.Kill()
		return out.Bytes(), tooLong(limit)
	}
}

type wslProcess struct {
	cmd *exec.Cmd
	out *os.File
}

func (p wslProcess) Wait() error {
	err := p.cmd.Wait()
	if p.out != nil {
		p.out.Close()
	}
	return err
}

func (p wslProcess) Kill() error { return p.cmd.Process.Kill() }
