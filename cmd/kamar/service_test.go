package main

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/api"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/store"
)

// joinWorld is a computer that joins a kamar server, with a systemd of its own that notes what it is asked and reads
// the units of its home folder.
type joinWorld struct {
	t         *testing.T
	home, bin string
	server    string
}

func newJoinWorld(t *testing.T) *joinWorld {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the service of this test is systemd's")
	}
	w := &joinWorld{t: t, bin: t.TempDir()}
	w.home = filepath.Dir(filepath.Dir(filepath.Dir(workerHome(t))))
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("KAMAR_DATA", filepath.Join(w.home, "data"))
	t.Setenv("KAMAR_ACCESS_ID", "")
	t.Setenv("PATH", w.bin)
	end := endWorker
	t.Cleanup(func() { endWorker = end })
	endWorker = func(pid int) error {
		if pid == os.Getpid() {
			return errors.New("the test stands for this kamar worker")
		}
		return end(pid)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/join/code/config" {
			http.NotFound(rw, r)
			return
		}
		json.NewEncoder(rw).Encode(map[string]string{"machine": "laptop", "token": "kamar_t"})
	}))
	t.Cleanup(srv.Close)
	w.server = srv.URL
	return w
}

func (w *joinWorld) unit() string {
	return filepath.Join(w.home, ".config", "systemd", "user", unitName)
}

func (w *joinWorld) command(name, body string) {
	w.t.Helper()
	if err := os.WriteFile(filepath.Join(w.bin, name), []byte("#!/bin/sh\necho \""+name+" $*\" >>'"+filepath.Join(w.home, "asked")+"'\n"+body+"\n"), 0o755); err != nil {
		w.t.Fatal(err)
	}
}

// systemd puts the double of systemctl, which finds kamar worker's unit at fragment, says its process is main and, to
// start it, has main say that it runs.
func (w *joinWorld) systemd(fragment, main string) {
	w.starts(fragment, main, `printf '{"pid":`+main+`}' >"$HOME/.local/state/kamar/worker.json"`)
}

// starts is systemd with what the double does to start kamar worker.
func (w *joinWorld) starts(fragment, main, start string) {
	w.command("systemctl", `case "$*" in *show-environment*) echo "HOME=$HOME" ;; *FragmentPath*) echo '`+fragment+`' ;; *MainPID*) echo '`+main+`' ;; *" restart "*) `+start+` ;; esac`)
	w.command("loginctl", "")
}

func (w *joinWorld) join() string {
	w.t.Helper()
	out, err := execute(w.t, "worker", "join", w.server, "code")
	if err != nil {
		w.t.Fatalf("joining: %v\n%s", err, out)
	}
	if _, got := workerYAML(w.t); got["machine"] != "laptop" {
		w.t.Errorf("worker.yaml = %v", got)
	}
	return out
}

func (w *joinWorld) asked() string {
	b, _ := os.ReadFile(filepath.Join(w.home, "asked"))
	return string(b)
}

func TestJoiningLeavesKamarWorkerRunningAsAService(t *testing.T) {
	w := newJoinWorld(t)
	w.systemd(w.unit(), fmt.Sprint(os.Getpid()))
	out := w.join()
	if !strings.Contains(out, "kamar worker runs now and each time this computer starts") || strings.Contains(out, "enable-linger") {
		t.Errorf("joining says %q", out)
	}
	exe, _ := programPath()
	unit, err := os.ReadFile(w.unit())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ExecStart=" + unitQuote(exe) + " worker\n", w.bin, `"KAMAR_DATA=` + filepath.Join(w.home, "data") + `"`, "Restart=always", "WantedBy=default.target"} {
		if !strings.Contains(string(unit), want) {
			t.Errorf("the unit lacks %q:\n%s", want, unit)
		}
	}
	for _, secret := range []string{"kamar_t", "ACCESS"} {
		if strings.Contains(string(unit), secret) {
			t.Errorf("the unit, which others can read, has %q", secret)
		}
	}
	asked := w.asked()
	last := -1
	for _, want := range []string{"systemctl --user daemon-reload", "systemctl --user enable " + unitName, "systemctl --user restart " + unitName, "loginctl enable-linger"} {
		at := strings.Index(asked, want)
		if at <= last {
			t.Errorf("it did not ask for %q in its turn:\n%s", want, asked)
		}
		last = at
	}

	t.Run("a computer whose systemd stops with the session", func(t *testing.T) {
		w.command("loginctl", "exit 1")
		if out := w.join(); !strings.Contains(out, "sudo loginctl enable-linger") {
			t.Errorf("joining says %q", out)
		}
	})
	t.Run("a unit the user wrote stays", func(t *testing.T) {
		mine := "[Service]\nExecStart=/opt/kamar/kamar worker\nNice=10\n"
		if err := os.WriteFile(w.unit(), []byte(mine), 0o644); err != nil {
			t.Fatal(err)
		}
		w.join()
		if got, _ := os.ReadFile(w.unit()); string(got) != mine {
			t.Errorf("the unit is now %s", got)
		}
	})
}

func TestJoiningInWSLSaysThatWindowsTurnsItOff(t *testing.T) {
	ui, err := os.ReadFile(filepath.Join("..", "..", "ui", "src", "strings", "connections.ts"))
	if err != nil {
		t.Fatal(err)
	}
	button := regexp.MustCompile(`"where\.thisOn": "([^"]+)"`).FindSubmatch(ui)
	if button == nil {
		t.Fatal("the interface has no button to use this computer")
	}
	w := newJoinWorld(t)
	w.systemd(w.unit(), fmt.Sprint(os.Getpid()))
	t.Setenv("WSL_DISTRO_NAME", "Ubuntu")
	if out := w.join(); !strings.Contains(out, "kamar worker runs now") || !strings.Contains(out, "Windows turns off soon after its last window closes") {
		t.Errorf("joining says %q", out)
	} else if !strings.Contains(out, "choose "+string(button[1])+" in Settings, Computers of kamar's app for Windows, with the name laptop\n") {
		t.Errorf("the app's button is %q, and joining says %q", button[1], out)
	}
}

// The server drops the connection of the kamar worker that runs as this computer joins again: that its tasks are cut, to
// go on here, it has to say before.
func TestJoiningAgainStopsTheKamarWorkerOfTheServiceBeforeItsConnectionGoes(t *testing.T) {
	w := newJoinWorld(t)
	old := exec.Command("/bin/sleep", "60")
	if err := old.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { _ = old.Wait(); close(ended) }()
	t.Cleanup(func() { _ = old.Process.Kill() })
	w.starts(w.unit(), fmt.Sprint(old.Process.Pid), fmt.Sprintf(`printf '{"pid":%d}' >"$HOME/.local/state/kamar/worker.json"`, os.Getpid()))
	if err := (workerState{PID: old.Process.Pid, Tasks: []string{"a"}}).save(); err != nil {
		t.Fatal(err)
	}
	joins := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		select {
		case <-ended:
		default:
			t.Error("it runs still as the server drops its connection")
		}
		json.NewEncoder(rw).Encode(map[string]string{"machine": "laptop", "token": "kamar_t"})
	}))
	defer joins.Close()
	w.server = joins.URL
	if out := w.join(); !strings.Contains(out, "kamar worker runs now") {
		t.Errorf("joining says %q", out)
	}
}

// launchd makes w a Mac whose launchd keeps a kamar worker running, starting it again as soon as it ends, as it does with
// one that ran for more than its ThrottleInterval, until it is booted out. It gives what says whether one runs.
func (w *joinWorld) launchd() (runs func() bool) {
	w.t.Helper()
	was, pause := serviceOS, launchPause
	w.t.Cleanup(func() { serviceOS, launchPause = was, pause })
	serviceOS, launchPause = "darwin", 5*time.Millisecond
	_, plist, err := launchTarget()
	if err != nil {
		w.t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(plist), 0o755); err != nil {
		w.t.Fatal(err)
	}
	loaded, pid := filepath.Join(w.home, "loaded"), filepath.Join(w.home, "pid")
	for _, file := range []string{plist, loaded} {
		if err := os.WriteFile(file, nil, 0o644); err != nil {
			w.t.Fatal(err)
		}
	}
	w.command("launchctl", `p=$(/bin/cat '`+pid+`' 2>/dev/null)
case $1 in
list) echo "\"PID\" = $p;" ;;
print) [ -e '`+loaded+`' ] || kill -0 "$p" 2>/dev/null ;;
bootout) /bin/rm '`+loaded+`' && kill "$p" ;;
bootstrap) [ ! -e '`+loaded+`' ] && : >'`+loaded+`' ;;
esac`)
	runs = func() bool { _, running := readWorkerState(); return running }
	quit, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		for {
			select {
			case <-quit:
				return
			case <-time.After(time.Millisecond):
			}
			if _, err := os.Stat(loaded); err != nil {
				continue
			}
			worker := exec.Command("/bin/sleep", "60")
			if err := worker.Start(); err != nil {
				w.t.Error(err)
				return
			}
			if err := errors.Join(os.WriteFile(pid, fmt.Append(nil, worker.Process.Pid), 0o600), (workerState{PID: worker.Process.Pid}).save()); err != nil {
				w.t.Error(err)
			}
			_ = worker.Wait()
		}
	}()
	w.t.Cleanup(func() {
		close(quit)
		for {
			if s, running := readWorkerState(); running && s.PID != os.Getpid() {
				_ = endWorker(s.PID)
			}
			select {
			case <-ended:
				return
			case <-time.After(5 * time.Millisecond):
			}
		}
	})
	w.running(runs)
	return runs
}

func (w *joinWorld) running(runs func() bool) {
	w.t.Helper()
	for end := time.Now().Add(5 * time.Second); !runs(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			w.t.Fatal("launchd runs no kamar worker")
		}
	}
}

// launchd starts at once a kamar worker that ends, still with the connection of before: it would take again the task just
// cut, and lose it as the server drops that connection.
func TestJoiningAMacAgainKeepsItsKamarWorkerStoppedUntilItHasTheNewConnection(t *testing.T) {
	// serves answers the ask to join, once launchd had the time to start kamar worker again.
	serves := func(t *testing.T, w *joinWorld, answer http.HandlerFunc) (runs func() bool) {
		runs = w.launchd()
		joins := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			for end := time.Now().Add(200 * time.Millisecond); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
				if runs() {
					t.Error("one runs as the server drops the connection of before")
					break
				}
			}
			answer(rw, r)
		}))
		t.Cleanup(joins.Close)
		w.server = joins.URL
		return runs
	}
	gives := func(rw http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(rw).Encode(map[string]string{"machine": "laptop", "token": "kamar_t"})
	}
	refuses := func(rw http.ResponseWriter, _ *http.Request) {
		http.Error(rw, `{"error":"the code is of no use any more"}`, http.StatusNotFound)
	}
	t.Run("it joins", func(t *testing.T) {
		w := newJoinWorld(t)
		runs := serves(t, w, gives)
		if out := w.join(); !strings.Contains(out, "kamar worker runs now and at each login, kept by macOS") || !runs() {
			t.Errorf("joining says %q, and one runs: %v", out, runs())
		}
	})
	t.Run("the server does not take the code", func(t *testing.T) {
		w := newJoinWorld(t)
		runs := serves(t, w, refuses)
		if out, err := execute(t, "worker", "join", w.server, "code"); err == nil || strings.Contains(err.Error(), "does not start again") {
			t.Errorf("joining = %v %s", err, out)
		}
		w.running(runs)
	})
	t.Run("nor does launchd take it back", func(t *testing.T) {
		w := newJoinWorld(t)
		serves(t, w, func(rw http.ResponseWriter, r *http.Request) {
			w.command("launchctl", `case $1 in bootstrap) echo "Bootstrap failed: 5: Input/output error" >&2 ;; esac; exit 5`)
			refuses(rw, r)
		})
		if _, err := execute(t, "worker", "join", w.server, "code"); err == nil || !strings.Contains(err.Error(), "does not start again: launchctl bootstrap: Bootstrap failed: 5") {
			t.Errorf("joining = %v", err)
		}
	})
	t.Run("interrupted", func(t *testing.T) {
		w := newJoinWorld(t)
		ctx, interrupt := context.WithCancel(t.Context())
		runs := serves(t, w, func(_ http.ResponseWriter, r *http.Request) { interrupt(); <-r.Context().Done() })
		if _, err := executeCtx(t, ctx, "worker", "join", w.server, "code"); !errors.Is(err, context.Canceled) {
			t.Errorf("joining = %v", err)
		}
		w.running(runs)
	})
}

// Joining leaves the kamar worker of a terminal running, and says how to have it use the new connection: the service has
// to stay, to run once that one ends.
func TestJoiningAMacAgainLeavesItsServiceWhileAnotherKamarWorkerRuns(t *testing.T) {
	w := newJoinWorld(t)
	w.launchd()
	w.command("launchctl", `[ "$1" != list ] || echo '"LastExitStatus" = 256;'`)
	if out := w.join(); !strings.Contains(out, "kamar worker runs here already, on its own") {
		t.Errorf("joining says %q", out)
	}
	if asked := w.asked(); strings.Contains(asked, "bootout") {
		t.Errorf("launchd was asked:\n%s", asked)
	}
}

// Who interrupts the join as the plugin installs does not get a service they did not have, and hears what is left.
func TestJoiningInterruptedAsThePluginInstallsStopsThere(t *testing.T) {
	interrupted := func(t *testing.T, w *joinWorld, at string) {
		t.Helper()
		markets, left := "[]", filepath.Join(w.home, "left")
		if at != "marketplace add" {
			markets = `[{"name":"kamar"}]`
		}
		// What Claude Code runs may outlive it, with its output open.
		w.command("claude", `case "$*" in *list*) echo '`+markets+`' ;; "plugin `+at+`"*) /bin/sleep 60 & echo $! >'`+left+`'; wait ;; esac`)
		t.Cleanup(func() {
			var pid int
			if b, err := os.ReadFile(left); err != nil {
				t.Error(err)
			} else if _, err := fmt.Sscan(string(b), &pid); err != nil {
				t.Error(err)
			} else {
				_ = endWorker(pid)
			}
		})
		joined := make(chan struct{})
		go func() {
			for {
				if b, _ := os.ReadFile(left); len(b) > 0 {
					break
				}
				select {
				case <-joined:
					return
				case <-time.After(5 * time.Millisecond):
				}
			}
			// As Ctrl-C does, once joining listens to it.
			if p, err := os.FindProcess(os.Getpid()); err != nil || p.Signal(os.Interrupt) != nil {
				t.Error("it could not be interrupted")
			}
		}()
		start := time.Now()
		out, err := execute(t, "worker", "join", w.server, "code")
		close(joined)
		if err == nil || err.Error() != "interrupted, with this computer already joined" || time.Since(start) > 30*time.Second {
			t.Errorf("after %v, joining = %v", time.Since(start), err)
		}
		exe, _ := programPath()
		for _, want := range []string{"\n  " + exe + " plugin install\n", "\n  " + exe + " worker\n"} {
			if !strings.Contains(out, want) {
				t.Errorf("joining does not say %q:\n%s", want, out)
			}
		}
		for _, not := range []string{"adding kamar's plugin", "plugin is in Claude Code", "runs now"} {
			if strings.Contains(out, not) {
				t.Errorf("joining says %q:\n%s", not, out)
			}
		}
		if _, got := workerYAML(t); got["machine"] != "laptop" {
			t.Errorf("worker.yaml = %v", got)
		}
	}
	for _, at := range []string{"marketplace add", "marketplace update", "install", "update"} {
		t.Run("a first time, at "+at, func(t *testing.T) {
			w := newJoinWorld(t)
			w.systemd(w.unit(), fmt.Sprint(os.Getpid()))
			interrupted(t, w, at)
			if _, err := os.Stat(w.unit()); err == nil || strings.Contains(w.asked(), "enable") {
				t.Errorf("it made a service:\n%s", w.asked())
			}
		})
	}
	t.Run("again, on a Mac", func(t *testing.T) {
		w := newJoinWorld(t)
		runs := w.launchd()
		interrupted(t, w, "marketplace add")
		w.running(runs)
	})
}

// On a new computer git may not know who commits, and kamar worker stops as it starts: joining says so, and not that it
// runs.
func TestJoiningSaysWhyKamarWorkerDoesNotStayRunning(t *testing.T) {
	was := workerUpWait
	defer func() { workerUpWait = was }()
	w := newJoinWorld(t)
	log := filepath.Join(w.home, ".local", "state", "kamar", "worker.log")
	if err := os.MkdirAll(filepath.Dir(log), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(log, []byte("2026-01-01 00:00:00 kamar worker stops, pid 3: of before\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.starts(w.unit(), "0", `echo '2026-01-02 00:00:00 kamar worker stops, pid 7: git has no user.name: set it' >>'`+log+`'`)
	if out := w.join(); !strings.Contains(out, "does not stay running: git has no user.name: set it\n") || !strings.Contains(out, " doctor\n") || strings.Contains(out, "runs now") {
		t.Errorf("joining says %q", out)
	}
	workerUpWait = 300 * time.Millisecond
	w.starts(w.unit(), "0", ":")
	if out := w.join(); !strings.Contains(out, "it has not said that it runs") || strings.Contains(out, "of before") {
		t.Errorf("joining says %q", out)
	}
}

// Where no service can be, or another kamar worker runs, joining says the command that starts it, by its whole path.
func TestJoiningSaysHowToStartKamarWorker(t *testing.T) {
	exe, _ := programPath()
	for name, c := range map[string]struct {
		set  func(w *joinWorld)
		want string
	}{
		"no systemd": {func(*joinWorld) {}, "systemd does not run for your user"},
		"systemd does not answer": {func(w *joinWorld) {
			w.command("systemctl", "echo 'Failed to connect to bus: No medium found' >&2; exit 1")
		}, "Failed to connect to bus: No medium found"},
		"systemd reads other folders, where another service has the name": {func(w *joinWorld) {
			other := filepath.Join(w.bin, unitName)
			if err := os.WriteFile(other, nil, 0o644); err != nil {
				w.t.Fatal(err)
			}
			w.systemd(other, "0")
		}, "systemd does not read "},
		"systemd is of another home folder": {func(w *joinWorld) {
			w.command("systemctl", "echo HOME=/home/another")
		}, "systemd reads its services in /home/another/.config, not in "},
		"one runs already": {func(w *joinWorld) {
			w.systemd(w.unit(), "0")
			if err := (workerState{PID: os.Getpid()}).save(); err != nil {
				w.t.Fatal(err)
			}
		}, "kamar worker runs here already"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newJoinWorld(t)
			c.set(w)
			out := w.join()
			if !strings.Contains(out, c.want) || !strings.Contains(out, "\n  "+exe+" worker\n") {
				t.Errorf("joining says %q, want %q and the command", out, c.want)
			}
			asked := w.asked()
			if name == "systemd is of another home folder" && strings.Contains(asked, "daemon-reload") {
				t.Errorf("it had the systemd of another home folder read its units again:\n%s", asked)
			}
			if strings.Contains(asked, "enable") || strings.Contains(asked, "restart") {
				t.Errorf("it touched a service that is not its own:\n%s", asked)
			}
			if _, err := os.Stat(w.unit()); err == nil {
				t.Error("it left a unit nothing runs")
			}
		})
	}
}

func TestTheUnitTakesAnyFolder(t *testing.T) {
	for _, c := range [][2]string{
		{"/opt/kamar/kamar", `ExecStart="/opt/kamar/kamar" worker`},
		{`/home/u/my "tools"/100%/$x/kamar`, `ExecStart="/home/u/my \"tools\"/100%%/$$x/kamar" worker`},
	} {
		if unit := workerUnit(c[0], nil); !strings.Contains(unit, c[1]+"\n") {
			t.Errorf("the unit of %s lacks %s:\n%s", c[0], c[1], unit)
		}
	}
	analyze, err := exec.LookPath("systemd-analyze")
	if err != nil {
		t.Skip("no systemd-analyze here")
	}
	dir := filepath.Join(t.TempDir(), "my tools 100%")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "kamar")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), unitName)
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv("PATH", "/mnt/c/Program Files/Git:"+os.Getenv("PATH"))
	if err := os.WriteFile(path, []byte(workerUnit(exe, serviceEnv(exe, "/home/u"))), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(analyze, "--user", "verify", path).CombinedOutput(); err != nil || strings.Contains(string(out), unitName) {
		t.Errorf("systemd does not take the unit: %v %s", err, out)
	}
}

func TestTheLaunchAgentIsAPropertyList(t *testing.T) {
	said := launchAgent("/Users/u/R&D <tools>/kamar", [][2]string{{"PATH", "/a:/b&c"}, {"HOME", "/Users/u"}}, "/Users/u/Library/Logs/kamar-worker.log")
	var texts []string
	d := xml.NewDecoder(strings.NewReader(said))
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("%v in\n%s", err, said)
		}
		if text, ok := tok.(xml.CharData); ok && strings.TrimSpace(string(text)) != "" {
			texts = append(texts, string(text))
		}
	}
	all := strings.Join(texts, "|")
	for _, want := range []string{"ProgramArguments|/Users/u/R&D <tools>/kamar|worker|", "EnvironmentVariables|PATH|/a:/b&c|HOME|/Users/u|"} {
		if !strings.Contains(all, want) {
			t.Errorf("the launch agent lacks %q: %s", want, all)
		}
	}
}

// A computer with an empty home folder runs the command kamar's app gives, with kamar in a folder of its own choice:
// the worker is a service, and the plugin's hooks reach kamar's server with the kamar that came.
func TestAComputerJoinsFromAnEmptyHome(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the service of this test is systemd's")
	}
	for _, name := range []string{"curl", "git"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip("no " + name + " here")
		}
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	conf, err := config.Open(filepath.Join(t.TempDir(), "kamar.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := conf.Update(func(c *config.Config) error {
		c.Repos = []config.Repo{{Source: "https://github.com/acme/api.git", Gates: []string{"go test ./..."}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer((&api.Server{Store: st, Data: t.TempDir(), Config: conf, Tools: &mcp.Server{Store: st, Config: conf}}).Handler())
	defer srv.Close()
	_, token, err := st.AddDevice("phone")
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest("POST", srv.URL+"/api/machines/join", strings.NewReader(`{"name":"laptop"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var given struct{ Command string }
	if err := json.NewDecoder(res.Body).Decode(&given); err != nil || given.Command == "" {
		t.Fatalf("the command = %d %v", res.StatusCode, err)
	}

	w := &joinWorld{t: t, home: t.TempDir(), bin: t.TempDir()}
	w.systemd(w.unit(), fmt.Sprint(os.Getpid()))
	dir := filepath.Join(t.TempDir(), "my tools")
	run := func(stdin, line string, args ...string) string {
		t.Helper()
		cmd := exec.Command("sh", append([]string{"-c", line, "sh"}, args...)...)
		cmd.Env = []string{"HOME=" + w.home, "PATH=" + w.bin + ":/usr/local/bin:/usr/bin:/bin", "KAMAR_INSTALL_DIR=" + dir}
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", line, err, out)
		}
		return string(out)
	}
	said := run("", given.Command)
	t.Logf("$ %s\n%s", given.Command, said)
	exe := filepath.Join(dir, "kamar")
	for _, want := range []string{`this computer is "laptop"`, "kamar worker runs now and each time this computer starts"} {
		if !strings.Contains(said, want) {
			t.Errorf("joining does not say %q:\n%s", want, said)
		}
	}
	if unit, err := os.ReadFile(w.unit()); err != nil || !strings.Contains(string(unit), "ExecStart="+unitQuote(exe)+" worker\n") {
		t.Errorf("the unit = %v\n%s", err, unit)
	}
	if _, err := os.Stat(filepath.Join(w.home, ".local", "bin")); err == nil {
		t.Error("something went in ~/.local/bin")
	}

	repo := t.TempDir()
	run("", `git init -q "$1" && git -C "$1" remote add origin https://github.com/acme/api.git`, repo)
	root := filepath.Join(w.home, ".local", "share", "kamar", "claude-plugin", "kamar")
	data, err := os.ReadFile(filepath.Join(root, "hooks", "hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	var hooks struct {
		Hooks map[string][]struct{ Hooks []struct{ Command string } }
	}
	if err := json.Unmarshal(data, &hooks); err != nil {
		t.Fatal(err)
	}
	in, _ := json.Marshal(map[string]string{"hook_event_name": "SessionStart", "session_id": "s1", "cwd": repo, "source": "startup"})
	envFile := filepath.Join(t.TempDir(), "hook-0.sh")
	start := run(string(in), "export CLAUDE_ENV_FILE='"+envFile+"'; CLAUDE_PLUGIN_ROOT='"+root+"'; "+hooks.Hooks["SessionStart"][0].Hooks[0].Command)
	t.Logf("the session hears: %s", start)
	if !strings.Contains(start, "go test ./...") {
		t.Errorf("the hook of the plugin did not reach kamar's server: %q", start)
	}
	// The plugin's skills and kamar's MCP server have the session run kamar by its name alone, such as kamar watch.
	if found := run("", `. "$1" && . "$1" && command -v kamar && echo "$PATH"`, envFile); found != exe+"\n"+w.bin+":/usr/local/bin:/usr/bin:/bin:"+dir+"\n" {
		t.Errorf("a command of the session finds kamar and has the PATH\n%s", found)
	}
}

// launchd may still be stopping the kamar worker of before when bootout returns, and takes no other until it has ended.
func TestJoiningAMacAgainWaitsForTheKamarWorkerOfBefore(t *testing.T) {
	wait, pause := launchWait, launchPause
	defer func() { launchWait, launchPause = wait, pause }()
	launchPause = time.Millisecond
	for name, c := range map[string]struct {
		// stops is how many times launchd still finds it, and fails how many times bootstrap fails then.
		stops, fails int
		wait         time.Duration
		want         string
	}{
		"none ran":                        {wait: time.Minute},
		"it stops a while later":          {stops: 3, wait: time.Minute},
		"launchd does not take it yet":    {stops: 2, fails: 2, wait: time.Minute},
		"it does not stop":                {stops: 1 << 30, wait: 50 * time.Millisecond, want: "launchd has not ended the kamar worker of before, in 50ms"},
		"launchd does not take the agent": {fails: 1 << 30, wait: time.Minute, want: "launchctl bootstrap: Bootstrap failed: 5: Input/output error"},
	} {
		t.Run(name, func(t *testing.T) {
			launchWait = c.wait
			w := newJoinWorld(t)
			// Each of the two counts down what is left of its file, and fails or not by it.
			left := func(what string, n int) string {
				file := filepath.Join(w.home, what)
				if err := os.WriteFile(file, []byte(fmt.Sprintln(n)), 0o600); err != nil {
					t.Fatal(err)
				}
				return `read n <'` + file + `'; [ "$n" -gt 0 ] && echo $((n-1)) >'` + file + `'`
			}
			w.command("launchctl", `case $1 in
bootout) echo "Boot-out failed: 36: Operation now in progress" >&2; exit 36 ;;
print) `+left("stops", c.stops)+` ;;
bootstrap)
  read n <'`+filepath.Join(w.home, "stops")+`'
  if [ "$n" -gt 0 ] || { `+left("fails", c.fails)+`; }; then echo "Bootstrap failed: 5: Input/output error" >&2; exit 5; fi ;;
esac`)
			err := launchAgain(t.Context(), "gui/501", "/Users/ada/Library/LaunchAgents/dev.kamar.worker.plist")
			if (err == nil) != (c.want == "") || err != nil && err.Error() != c.want {
				t.Errorf("launchAgain = %v, want %q", err, c.want)
			}
			asked := w.asked()
			if c.stops > 0 && strings.Count(asked, "launchctl bootstrap") > c.fails+1 {
				t.Errorf("it asked for the new one before the old one ended:\n%s", asked)
			}
			if !strings.HasPrefix(asked, "launchctl bootout gui/501/dev.kamar.worker\n") || err == nil && !strings.HasSuffix(asked, "launchctl bootstrap gui/501 /Users/ada/Library/LaunchAgents/dev.kamar.worker.plist\n") {
				t.Errorf("launchd was asked:\n%s", asked)
			}
		})
	}
}
