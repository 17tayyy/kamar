package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/17tayyy/kamar/internal/notifier"
)

// serviceVars are the variables that say where kamar and Claude Code keep their things, which a service would not have
// as the shell of who joins this computer does.
var serviceVars = []string{"KAMAR_DATA", "WONG_BRAIN", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "CLAUDE_CONFIG_DIR"}

// serviceEnv is the environment kamar worker runs with as a service: the PATH of whoever sets it up, which has their
// claude, git and tools, with exe's folder first, and those of serviceVars that are set.
func serviceEnv(exe, home string) [][2]string {
	var dirs []string
	for _, d := range slices.Concat([]string{filepath.Dir(exe), filepath.Join(home, ".local", "bin")}, filepath.SplitList(os.Getenv("PATH")),
		[]string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin", "/usr/sbin", "/sbin"}) {
		if filepath.IsAbs(d) && !slices.Contains(dirs, d) && !strings.ContainsAny(d, "\n\r") {
			dirs = append(dirs, d)
		}
	}
	env := [][2]string{{"PATH", strings.Join(dirs, ":")}}
	for _, k := range serviceVars {
		if v := os.Getenv(k); v != "" && !strings.ContainsAny(v, "\n\r") {
			env = append(env, [2]string{k, v})
		}
	}
	return env
}

// startWorker leaves kamar worker running on this computer, as a service that starts with it, or says the command that
// starts it when there can be none.
func startWorker(ctx context.Context, out io.Writer) {
	exe := programOrName()
	byHand := shellWord(exe)
	if s, running := readWorkerState(); running && !serviceRuns(ctx, s.PID) {
		fmt.Fprintf(out, "kamar: kamar worker runs here already, on its own (process %d): stop it and start it again for it to use this connection, with\n  %s worker\n", s.PID, byHand)
		return
	}
	logged := workerLogSize()
	said, err := workerService(ctx, exe)
	if err != nil {
		fmt.Fprintf(out, "kamar: kamar worker is not running: it could not be made a service here (%v). Start it with\n  %s worker\n", err, byHand)
		return
	}
	if why := workerStopped(ctx, logged); why != "" {
		fmt.Fprintf(out, "kamar: kamar worker is a service of this computer now, but it does not stay running: %s\n"+
			"kamar: once that is fixed it starts on its own, within a minute. What it needs, and where its log is, says\n  %s doctor\n", why, byHand)
		return
	}
	fmt.Fprintln(out, "kamar:", said)
	if notifier.InWSL() {
		as := ""
		if wc, err := loadWorker(); err == nil {
			// With another name the app would add a second computer, and leave this one in the list, off.
			as = ", with the name " + wc.Machine
		}
		fmt.Fprintln(out, "kamar: this is WSL, which Windows turns off soon after its last window closes, and kamar worker with it: "+
			"to keep both on, choose Use this computer for work in Settings, Computers of kamar's app for Windows"+as)
	}
}

// programOrName is where this kamar is or, when that cannot be known, its name.
func programOrName() string {
	exe, err := programPath()
	if err != nil {
		return "kamar"
	}
	return exe
}

// shellWord is exe as a person writes it in a shell.
func shellWord(exe string) string {
	if strings.ContainsAny(exe, " '\"$\\") {
		return shellQuote(exe)
	}
	return exe
}

// serviceOS is the system whose services run kamar worker: this computer's, but in the tests.
var serviceOS = runtime.GOOS

// workerService leaves kamar worker running as a service of this computer, of its user's systemd on Linux and WSL.
func workerService(ctx context.Context, exe string) (string, error) {
	switch serviceOS {
	case "linux":
		return systemdService(ctx, exe)
	case "darwin":
		return launchdService(ctx)
	}
	return "", errors.New("kamar makes a service of it on Linux and macOS")
}

// stopServiceWorker stops the kamar worker that the service of this computer runs, before this computer joins again: the
// server drops its connection then, and only until then takes from it that its tasks are cut, to go on here. startWorker
// starts it again, and back does when this computer does not get to join; systemd starts it by itself, a while later.
func stopServiceWorker(ctx context.Context) (back func() error) {
	none := func() error { return nil }
	s, running := readWorkerState()
	if running && !serviceRuns(ctx, s.PID) {
		return none
	}
	if serviceOS == "darwin" {
		if back, stopped := stopLaunchAgent(ctx); stopped {
			return back
		}
	}
	if !running || endWorker(s.PID) != nil {
		return none
	}
	for end := time.Now().Add(40 * time.Second); time.Now().Before(end) && ctx.Err() == nil; time.Sleep(100 * time.Millisecond) {
		if now, running := readWorkerState(); !running || now.PID != s.PID {
			break
		}
	}
	return none
}

// endWorker asks the kamar worker of pid to stop, as its service manager does.
var endWorker = func(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Signal(syscall.SIGTERM)
}

// workerUpWait is how long a kamar worker that just started has to say that it runs.
var workerUpWait = 10 * time.Second

func workerLogSize() int64 {
	if path, err := workerLogFile(); err == nil {
		if st, err := os.Stat(path); err == nil {
			return st.Size()
		}
	}
	return 0
}

// workerStopped waits for the kamar worker a service just started to run, and says why it does not, as on a new
// computer where git does not know who commits: by its log, past the first logged bytes. It returns "" when it runs.
func workerStopped(ctx context.Context, logged int64) string {
	path, err := workerLogFile()
	if err != nil {
		return err.Error()
	}
	for end := time.Now().Add(workerUpWait); time.Now().Before(end) && ctx.Err() == nil; time.Sleep(100 * time.Millisecond) {
		if _, running := readWorkerState(); running {
			return ""
		}
		log, _ := os.ReadFile(path)
		if int64(len(log)) >= logged {
			log = log[logged:]
		}
		for line := range strings.Lines(string(log)) {
			if _, stops, ok := strings.Cut(line, " kamar worker stops, pid "); ok {
				if _, why, ok := strings.Cut(strings.TrimSpace(stops), ": "); ok {
					return why
				}
			}
		}
	}
	return "it has not said that it runs, in " + workerUpWait.String()
}

// unitName is the systemd user service that runs kamar worker.
const unitName = "kamar-worker.service"

// unitMark starts the unit kamar writes: one without it is the user's own, which kamar leaves as it is.
const unitMark = "# kamar worker join wrote this file, and writes it again when this computer joins again."

// workerUnit is the systemd unit that runs the kamar worker of exe. SIGTERM goes to kamar worker alone, which leaves
// its tasks cut to go on with them once it is back.
func workerUnit(exe string, env [][2]string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `%s
[Unit]
Description=kamar worker, which runs on this computer the tasks kamar's server has for it

[Service]
ExecStart=%s worker
`, unitMark, unitQuote(strings.ReplaceAll(exe, "$", "$$")))
	for _, kv := range env {
		fmt.Fprintf(&b, "Environment=%s\n", unitQuote(kv[0]+"="+kv[1]))
	}
	b.WriteString(`KillMode=mixed
Restart=always
RestartSec=30

[Install]
WantedBy=default.target
`)
	return b.String()
}

// unitQuote writes s as one word of a systemd unit.
func unitQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%").Replace(s) + `"`
}

// systemdService writes the unit of kamar worker and has the user's systemd run it now and each time the computer
// starts.
func systemdService(ctx context.Context, exe string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	env, err := systemctl(ctx, "show-environment")
	if err != nil {
		return "", fmt.Errorf("systemd does not run for your user: %w", err)
	}
	dir := cmp.Or(os.Getenv("XDG_CONFIG_HOME"), filepath.Join(home, ".config"))
	path := filepath.Join(dir, "systemd", "user", unitName)
	// With another home folder than the user's, as in a trial of kamar, their systemd is not to be touched at all.
	if at := systemdConfig(env); at != "" && filepath.Clean(at) != filepath.Clean(dir) && !sameFile(at, dir) {
		return "", fmt.Errorf("systemd reads its services in %s, not in %s", at, dir)
	}
	old, err := os.ReadFile(path)
	ours := err != nil || strings.HasPrefix(string(old), unitMark)
	if ours {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(path, []byte(workerUnit(exe, serviceEnv(exe, home))), 0o644); err != nil {
			return "", err
		}
	}
	if _, err := systemctl(ctx, "daemon-reload"); err != nil {
		return "", err
	}
	// systemd reads the units of the folders it started with: another kamar-worker.service than this one is not to be
	// touched.
	if at, err := systemctl(ctx, "show", "--property=FragmentPath", "--value", unitName); err != nil {
		return "", err
	} else if !sameFile(at, path) {
		if ours {
			_ = os.Remove(path)
		}
		return "", fmt.Errorf("systemd does not read %s", path)
	}
	if _, err := systemctl(ctx, "enable", unitName); err != nil {
		return "", err
	}
	// restart also starts it, and has one that ran take the new connection.
	if _, err := systemctl(ctx, "restart", unitName); err != nil {
		return "", err
	}
	said := "kamar worker runs now and each time this computer starts, kept by systemd (" + path + ")"
	if log, err := workerLogFile(); err == nil {
		said += "; its log is " + log
	}
	if _, err := output(ctx, "loginctl", "enable-linger"); err != nil {
		said += "\nkamar: it stops when you log out, and starts when you log in; for it to run always:\n  sudo loginctl enable-linger " + userName()
	}
	return said, nil
}

// systemdConfig is the configuration folder of the user's systemd, by the environment it says it has, or "" when it
// does not say.
func systemdConfig(env string) string {
	vars := map[string]string{}
	for line := range strings.Lines(env) {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			vars[k] = v
		}
	}
	if vars["XDG_CONFIG_HOME"] != "" || vars["HOME"] == "" {
		return vars["XDG_CONFIG_HOME"]
	}
	return filepath.Join(vars["HOME"], ".config")
}

// systemctl asks the user's systemd, also from a shell that does not say where it listens, as one of su.
func systemctl(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "systemctl", append([]string{"--user"}, args...)...)
	if os.Getenv("XDG_RUNTIME_DIR") == "" {
		cmd.Env = append(os.Environ(), fmt.Sprintf("XDG_RUNTIME_DIR=/run/user/%d", os.Getuid()))
	}
	out, err := cmd.Output()
	if failed := (*exec.ExitError)(nil); errors.As(err, &failed) && len(failed.Stderr) > 0 {
		said, _, _ := strings.Cut(strings.TrimSpace(string(failed.Stderr)), "\n")
		err = errors.New(said)
	}
	return strings.TrimSpace(string(out)), err
}

func sameFile(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

const launchLabel = "dev.kamar.worker"

// launchAgent is the launch agent with which macOS runs the kamar worker of exe at login and keeps it running. kamar
// worker keeps its own log; what macOS keeps, in errs, is only what it could not say there.
func launchAgent(exe string, env [][2]string, errs string) string {
	var vars strings.Builder
	for _, kv := range env {
		fmt.Fprintf(&vars, "<key>%s</key><string>%s</string>", xmlEscape(kv[0]), xmlEscape(kv[1]))
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>%s</string>
  <key>ProgramArguments</key><array><string>%s</string><string>worker</string></array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>ThrottleInterval</key><integer>30</integer>
  <key>EnvironmentVariables</key><dict>%s</dict>
  <key>StandardOutPath</key><string>/dev/null</string>
  <key>StandardErrorPath</key><string>%s</string>
</dict>
</plist>
`, launchLabel, xmlEscape(exe), vars.String(), xmlEscape(errs))
}

// launchWait is how long launchd has to end the kamar worker of before, which it kills 20s after it asks it to stop, and
// launchPause how long to wait to look again.
var launchWait, launchPause = 40 * time.Second, 500 * time.Millisecond

// launchOut has launchd run service no more, and waits for it to end: bootout may return while kamar worker still stops.
func launchOut(ctx context.Context, service string) error {
	_, _ = output(ctx, "launchctl", "bootout", service)
	for end := time.Now().Add(launchWait); ; {
		_, gone := output(ctx, "launchctl", "print", service)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if gone != nil {
			return nil
		}
		if time.Now().After(end) {
			return errors.New("launchd has not ended the kamar worker of before, in " + launchWait.String())
		}
		time.Sleep(launchPause)
	}
}

// launchAgain has launchd run the launch agent of path in domain, in place of the one that ran. For a while after that
// one ended, bootstrap may fail.
func launchAgain(ctx context.Context, domain, path string) error {
	if err := launchOut(ctx, domain+"/"+launchLabel); err != nil {
		return err
	}
	for tries := 1; ; tries++ {
		out, err := exec.CommandContext(ctx, "launchctl", "bootstrap", domain, path).CombinedOutput()
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if tries == 10 {
			return fmt.Errorf("launchctl bootstrap: %s", cmp.Or(strings.TrimSpace(string(out)), err.Error()))
		}
		time.Sleep(launchPause)
	}
}

func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

// serviceRuns says whether pid is the kamar worker that the service of this computer runs.
func serviceRuns(ctx context.Context, pid int) bool {
	switch serviceOS {
	case "linux":
		main, err := systemctl(ctx, "show", "--property=MainPID", "--value", unitName)
		return err == nil && main == fmt.Sprint(pid)
	case "darwin":
		said, err := output(ctx, "launchctl", "list", launchLabel)
		return err == nil && strings.Contains(said, fmt.Sprintf(`"PID" = %d;`, pid))
	}
	return false
}
