package main

import (
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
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

// systemd puts the double of systemctl, which finds kamar worker's unit at fragment and says its process is main.
func (w *joinWorld) systemd(fragment, main string) {
	w.command("systemctl", `case "$*" in *FragmentPath*) echo '`+fragment+`' ;; *MainPID*) echo '`+main+`' ;; esac`)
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
	w.systemd(w.unit(), "0")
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
			if asked := w.asked(); strings.Contains(asked, "enable") || strings.Contains(asked, "restart") {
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
