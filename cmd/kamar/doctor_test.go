package main

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/api"
)

// doctorWorld is a computer where every check of kamar doctor passes: programs that answer as the real ones do on
// a PATH of their own, a git identity, a GitHub token GitHub takes, and empty folders for kamar's config and data.
type doctorWorld struct {
	bin, config, data string
	d                 doctor
}

func newDoctorWorld(t *testing.T) *doctorWorld {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	w := &doctorWorld{bin: t.TempDir(), config: t.TempDir(), data: filepath.Join(t.TempDir(), "kamar")}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", w.config)
	t.Setenv("KAMAR_DATA", w.data)
	t.Setenv("PATH", w.bin)
	gitconfig := filepath.Join(home, ".gitconfig")
	t.Setenv("GIT_CONFIG_GLOBAL", gitconfig)
	if err := os.WriteFile(gitconfig, []byte("[user]\n\tname = Ada\n\temail = ada@example.com\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.program(t, "git", `exec "`+git+`" "$@"`)
	w.program(t, "claude", `case "$1" in
--version) echo "2.1.0 (Claude Code)" ;;
auth) echo '{"loggedIn": true, "authMethod": "claude.ai", "subscriptionType": "max"}' ;;
-p) printf '%s\n' '{"type":"result","subtype":"success","result":"Current session: 5% used\nCurrent week (all models): 9% used"}' ;;
esac`)
	w.program(t, "gh", "exit 0")
	w.program(t, "systemctl", "exit 0")
	w.program(t, "launchctl", "exit 0")
	api := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user" || r.Header.Get("Authorization") != "Bearer good-token" {
			rw.WriteHeader(http.StatusUnauthorized)
			return
		}
		rw.Write([]byte(`{"login":"ada"}`))
	}))
	t.Cleanup(api.Close)
	w.token(t, "good-token", 0o600)
	w.d = doctor{Listen: "127.0.0.1:0", OS: "linux", GitHubAPI: api.URL, Data: w.data}
	return w
}

func (w *doctorWorld) program(t *testing.T, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(w.bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func (w *doctorWorld) token(t *testing.T, token string, perm os.FileMode) {
	t.Helper()
	path := filepath.Join(w.config, "kamar", "github-token")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(token+"\n"), perm); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, perm); err != nil {
		t.Fatal(err)
	}
}

// found is the checked of the check named name, which the test fails without.
func found(t *testing.T, fs []checked, name string) checked {
	t.Helper()
	for _, f := range fs {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("no check of %s in %+v", name, fs)
	return checked{}
}

func TestDoctorPassesWhereKamarHasAllItNeeds(t *testing.T) {
	w := newDoctorWorld(t)
	fs := w.d.check(context.Background())
	for _, f := range fs {
		if f.Status != checkOK {
			t.Errorf("%s: %s %s", f.Name, f.Status, f.Detail)
		}
	}
	var out bytes.Buffer
	if failed := printChecks(&out, fs); failed != 0 || !strings.Contains(out.String(), "kamar has all it needs here.") {
		t.Errorf("printed:\n%s", out.String())
	}
}

// TestDoctorFindsEachFailure breaks one thing at a time on a computer where every check passes, and checks that the
// check of that thing, and only it, finds it and says how to fix it.
func TestDoctorFindsEachFailure(t *testing.T) {
	for _, c := range []struct {
		name, check, status, detail, fix string
		breakIt                          func(t *testing.T, w *doctorWorld)
	}{
		{"no claude", "Claude Code", checkFail, "cannot find claude", "install.sh",
			func(t *testing.T, w *doctorWorld) { os.Remove(filepath.Join(w.bin, "claude")) }},
		{"a claude that does not run", "Claude Code", checkFail, "does not run", "install it again",
			func(t *testing.T, w *doctorWorld) { w.program(t, "claude", "echo broken >&2; exit 2") }},
		{"claude signed out", "Claude Code's sign-in", checkFail, "not signed in", "/login",
			func(t *testing.T, w *doctorWorld) {
				w.program(t, "claude", `case "$1" in --version) echo "2.1.0 (Claude Code)" ;; *) echo '{"loggedIn": false}'; exit 1 ;; esac`)
			}},
		{"a claude -p that does not read the subscription", "Claude Code's plan", checkFail, "does not read the max subscription", "API key",
			func(t *testing.T, w *doctorWorld) {
				w.program(t, "claude", `case "$1" in --version) echo "3.0.0 (Claude Code)" ;;
auth) echo '{"loggedIn": true, "subscriptionType": "max"}' ;;
-p) printf '%s\n' '{"type":"result","subtype":"success","result":"Estimated cost:        $0.0000\nTotal duration (API):  0s\nTotal duration (wall): 0s\nTotal code changes:    0 lines added, 0 lines removed\nUsage:                 0 input, 0 output, 0 cache read, 0 cache write"}' ;; esac`)
			}},
		{"a claude -p that says something else", "Claude Code's plan", checkWarn, "nothing kamar can read", "claude -p /usage",
			func(t *testing.T, w *doctorWorld) {
				w.program(t, "claude", `case "$1" in --version) echo "3.0.0 (Claude Code)" ;;
auth) echo '{"loggedIn": true, "subscriptionType": "max"}' ;;
-p) printf '%s\n' '{"type":"result","subtype":"success","result":"Your plan is fine."}' ;; esac`)
			}},
		{"signed out, with an account paid by use", "Claude Code's sign-in", checkWarn, "paid by use", "Settings › Computers",
			func(t *testing.T, w *doctorWorld) {
				w.program(t, "claude", `case "$1" in --version) echo "2.1.0 (Claude Code)" ;; *) echo '{"loggedIn": false}'; exit 1 ;; esac`)
				os.WriteFile(filepath.Join(w.config, "kamar", "kamar.yaml"), []byte("claude_accounts: [{folder: ~/.claude-api, kind: api_key}]\n"), 0o600)
			}},
		{"claude signed out on a computer of a kamar server", "Claude Code's sign-in", checkWarn, "only with an account paid by use", "Settings › Computers",
			func(t *testing.T, w *doctorWorld) {
				w.program(t, "claude", `case "$1" in --version) echo "2.1.0 (Claude Code)" ;; *) echo '{"loggedIn": false}'; exit 1 ;; esac`)
				os.WriteFile(filepath.Join(w.config, "kamar", "worker.yaml"), []byte("server: https://kamar.example.com\nmachine: desk\ntoken: x\n"), 0o600)
			}},
		{"a claude too old to say", "Claude Code's sign-in", checkWarn, "could not tell", "claude update",
			func(t *testing.T, w *doctorWorld) {
				w.program(t, "claude", `case "$1" in --version) echo "1.0.0 (Claude Code)" ;; *) echo "unknown command auth" >&2; exit 1 ;; esac`)
			}},
		{"no git", "git", checkFail, "cannot find git", "package manager",
			func(t *testing.T, w *doctorWorld) { os.Remove(filepath.Join(w.bin, "git")) }},
		{"a git that does not run", "git", checkFail, "does not run", "install git again",
			func(t *testing.T, w *doctorWorld) { w.program(t, "git", "echo broken >&2; exit 2") }},
		{"no git identity", "who commits", checkFail, "no user.name or user.email", "git config --global user.name",
			func(t *testing.T, w *doctorWorld) { os.WriteFile(os.Getenv("GIT_CONFIG_GLOBAL"), nil, 0o644) }},
		{"a token others can read", "GitHub", checkFail, "can be read by others", "chmod 600",
			func(t *testing.T, w *doctorWorld) { w.token(t, "good-token", 0o644) }},
		{"a token GitHub refuses", "GitHub", checkFail, "does not take the token", "make a new one",
			func(t *testing.T, w *doctorWorld) { w.token(t, "expired-token", 0o600) }},
		{"no GitHub", "GitHub", checkWarn, "not connected", "fine-grained token",
			func(t *testing.T, w *doctorWorld) { os.Remove(filepath.Join(w.config, "kamar", "github-token")) }},
		{"gh signed out", "gh", checkWarn, "not signed in", "gh auth login",
			func(t *testing.T, w *doctorWorld) { w.program(t, "gh", "exit 1") }},
		{"no systemd", "service manager", checkWarn, "no systemd", "loginctl enable-linger",
			func(t *testing.T, w *doctorWorld) { os.Remove(filepath.Join(w.bin, "systemctl")) }},
		{"systemd without a user manager", "service manager", checkWarn, "no systemd", "login session",
			func(t *testing.T, w *doctorWorld) {
				w.program(t, "systemctl", "echo 'Failed to connect to bus' >&2; exit 1")
			}},
		{"no launchctl", "service manager", checkWarn, "no launchctl", "by hand",
			func(t *testing.T, w *doctorWorld) { w.d.OS = "darwin"; os.Remove(filepath.Join(w.bin, "launchctl")) }},
		{"a data folder that is a file", "data folder", checkFail, "is a file", "KAMAR_DATA",
			func(t *testing.T, w *doctorWorld) { os.WriteFile(w.data, nil, 0o644) }},
		{"a data folder kamar cannot write", "data folder", checkFail, "cannot write in", "KAMAR_DATA",
			func(t *testing.T, w *doctorWorld) {
				if os.Getuid() == 0 {
					t.Skip("root writes anywhere")
				}
				os.MkdirAll(w.data, 0o500)
				os.Chmod(w.data, 0o500)
				t.Cleanup(func() { os.Chmod(w.data, 0o700) })
			}},
		{"a data folder kamar cannot make", "data folder", checkFail, "cannot make", "KAMAR_DATA",
			func(t *testing.T, w *doctorWorld) {
				if os.Getuid() == 0 {
					t.Skip("root writes anywhere")
				}
				parent := filepath.Dir(w.data)
				os.Chmod(parent, 0o500)
				t.Cleanup(func() { os.Chmod(parent, 0o700) })
			}},
		{"a data folder kamar cannot look into", "data folder", checkFail, "permission denied", "KAMAR_DATA",
			func(t *testing.T, w *doctorWorld) {
				if os.Getuid() == 0 {
					t.Skip("root looks anywhere")
				}
				parent := filepath.Dir(w.data)
				os.Chmod(parent, 0o000)
				t.Cleanup(func() { os.Chmod(parent, 0o700) })
			}},
		{"a kamar.yaml kamar cannot read", "kamar.yaml", checkFail, "kamar.yaml", "move",
			func(t *testing.T, w *doctorWorld) {
				os.WriteFile(filepath.Join(w.config, "kamar", "kamar.yaml"), []byte("repos: [{source: x, nonsense: 1}]\n"), 0o600)
			}},
		{"a port another program holds", "port", checkFail, "is taken by another program", "--listen",
			func(t *testing.T, w *doctorWorld) {
				ln, err := net.Listen("tcp", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { ln.Close() })
				w.d.Listen = ln.Addr().String()
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newDoctorWorld(t)
			c.breakIt(t, w)
			fs := w.d.check(context.Background())
			f := found(t, fs, c.check)
			if f.Status != c.status || !strings.Contains(f.Detail, c.detail) || !strings.Contains(f.Fix, c.fix) {
				t.Errorf("%s = %s %q, fix %q; want %s with %q and %q", c.check, f.Status, f.Detail, f.Fix, c.status, c.detail, c.fix)
			}
			for _, other := range fs {
				if other.Name != c.check && other.Status != checkOK {
					t.Errorf("%s also found %s: %s", other.Name, other.Status, other.Detail)
				}
			}
		})
	}
}

// TestDoctorChecksTheAccountsTheTasksRunWith has the session of an account be over: doctor finds it when kamar's tasks
// run with that account, and says which it is, and not when they run with another.
func TestDoctorChecksTheAccountsTheTasksRunWith(t *testing.T) {
	const worker = "server: https://kamar.example.com\nmachine: desk\ntoken: x\n"
	const paid = "claude_accounts: [{folder: ~/.claude-api, kind: api_key}]\n"
	for name, c := range map[string]struct {
		kamar, worker, settings string
		// over are the folders whose session is over, out those nobody is signed in to, and noPlan those signed in to an
		// account with no plan, and broken those Claude Code says nothing of.
		over, out, noPlan, broken []string
		// noKey leaves kamar's vault without the key of the account paid by use.
		noKey bool
		// unnamed are those with a plan Claude Code does not name.
		unnamed []string
		// want is what the checks of the accounts say, in order: how each went, and the folder it names.
		want []string
	}{
		"nothing configured":                                    {over: []string{".claude-kamar"}, want: []string{"ok ~/.claude", "ok ~/.claude"}},
		"nothing configured, its session over":                  {over: []string{".claude"}, want: []string{"ok ~/.claude", "FAIL ~/.claude"}},
		"kamar.yaml's, its session over":                        {kamar: "claude_config: ~/.claude-kamar\n", over: []string{".claude-kamar"}, want: []string{"ok ~/.claude-kamar", "FAIL ~/.claude-kamar"}},
		"kamar.yaml's, another's session over":                  {kamar: "claude_config: ~/.claude-kamar\n", over: []string{".claude"}, want: []string{"ok ~/.claude-kamar", "ok ~/.claude-kamar"}},
		"kamar.yaml's, signed out":                              {kamar: "claude_config: ~/.claude-kamar\n", out: []string{".claude-kamar"}, want: []string{"FAIL ~/.claude-kamar"}},
		"kamar.yaml's, which is not there":                      {kamar: "claude_config: ~/.claude-gone\n", want: []string{"warn ~/.claude-gone", "ok ~/.claude", "ok ~/.claude"}},
		"kamar.yaml's, paid by use":                             {kamar: paid + "claude_config: ~/.claude-api\n", over: []string{".claude"}, want: []string{"ok ~/.claude-api"}},
		"kamar.yaml's, paid by use, written in full":            {kamar: paid + "claude_config: $HOME/.claude-api/\n", want: []string{"ok ~/.claude-api"}},
		"kamar.yaml's, paid by use, with no key":                {kamar: paid + "claude_config: ~/.claude-api\n", noKey: true, want: []string{"FAIL ~/.claude-api"}},
		"auto, with no subscription and no key":                 {kamar: paid + "claude_config: auto\n", out: []string{".claude", ".claude-kamar"}, noKey: true, want: []string{"FAIL ~/.claude-api"}},
		"worker.yaml's, its session over":                       {worker: worker + "claude_config: ~/.claude-kamar\n", over: []string{".claude-kamar"}, want: []string{"ok ~/.claude-kamar", "FAIL ~/.claude-kamar"}},
		"worker.yaml's, another's session over":                 {worker: worker + "claude_config: ~/.claude-kamar\n", over: []string{".claude"}, want: []string{"ok ~/.claude-kamar", "ok ~/.claude-kamar"}},
		"worker.yaml's, which is not there":                     {worker: worker + "claude_config: ~/.claude-gone\n", want: []string{"FAIL ~/.claude-gone"}},
		"worker.yaml's, auto, which is no folder":               {worker: worker + "claude_config: auto\n", want: []string{"FAIL worker.yaml"}},
		"the one Settings name for the computer":                {worker: worker, settings: `{"tasks":"~/.claude-kamar"}`, over: []string{".claude-kamar"}, want: []string{"ok ~/.claude-kamar", "FAIL ~/.claude-kamar"}},
		"the one paid by use Settings name for the computer":    {worker: worker, settings: `{"tasks":"~/.claude-kamar","tasks_paid":true}`, out: []string{".claude", ".claude-kamar"}, want: []string{"ok ~/.claude-kamar"}},
		"auto, with one over and one with no plan":              {kamar: "claude_config: auto\n", over: []string{".claude"}, noPlan: []string{".claude-kamar"}, want: []string{"ok ~/.claude", "FAIL ~/.claude"}},
		"auto, with a plan not named and one with no plan":      {kamar: paid + "claude_config: auto\n", unnamed: []string{".claude"}, noPlan: []string{".claude-kamar"}, want: []string{"ok ~/.claude", "ok ~/.claude"}},
		"auto, with no plan at all":                             {kamar: paid + "claude_config: auto\n", noPlan: []string{".claude"}, out: []string{".claude-kamar"}, want: []string{"ok ~/.claude", "ok ~/.claude"}},
		"auto, with no plan, and its own signed out":            {kamar: paid + "claude_config: auto\n", noPlan: []string{".claude-kamar"}, out: []string{".claude"}, want: []string{"ok ~/.claude-kamar", "ok ~/.claude-kamar"}},
		"auto, with one that does not say and one with no plan": {kamar: paid + "claude_config: auto\n", broken: []string{".claude"}, noPlan: []string{".claude-kamar"}, want: []string{"warn ~/.claude", "ok ~/.claude-kamar", "ok ~/.claude-kamar"}},
		"auto, with one that does not say":                      {kamar: paid + "claude_config: auto\n", broken: []string{".claude"}, out: []string{".claude-kamar"}, want: []string{"warn ~/.claude"}},
		"auto, with one session over":                           {kamar: "claude_config: auto\n", over: []string{".claude"}, want: []string{"ok ~/.claude", "warn ~/.claude", "ok ~/.claude-kamar", "ok ~/.claude-kamar"}},
		"auto, with both over":                                  {kamar: "claude_config: auto\n", over: []string{".claude", ".claude-kamar"}, want: []string{"ok ~/.claude", "FAIL ~/.claude", "ok ~/.claude-kamar", "FAIL ~/.claude-kamar"}},
		"auto, with one signed out":                             {kamar: "claude_config: auto\n", out: []string{".claude"}, want: []string{"ok ~/.claude-kamar", "ok ~/.claude-kamar"}},
		"auto, with no subscription":                            {kamar: paid + "claude_config: auto\n", out: []string{".claude", ".claude-kamar"}, want: []string{"ok kamar.yaml"}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newDoctorWorld(t)
			t.Setenv("CLAUDE_CONFIG_DIR", "")
			w.program(t, "claude", `at="${CLAUDE_CONFIG_DIR:-$HOME/.claude}"
case "$1" in
--version) echo "2.1.0 (Claude Code)" ;;
auth) if [ -f "$at/broken" ]; then exit 1; fi
if [ -f "$at/out" ]; then echo '{"loggedIn": false}'; exit 1; fi
if [ -f "$at/noplan" ] || [ -f "$at/unnamed" ]; then echo '{"loggedIn": true, "authMethod": "console"}'; exit 0; fi; echo '{"loggedIn": true, "subscriptionType": "max"}' ;;
-p) if [ -f "$at/over" ] || [ -f "$at/noplan" ]; then printf '%s\n' '{"type":"result","subtype":"success","result":"Estimated cost:        $0.0000\nTotal duration (API):  0s"}'
else printf '%s\n' '{"type":"result","subtype":"success","result":"Current session: 5% used\nCurrent week (all models): 9% used"}'; fi ;;
esac`)
			write := func(path, text string) {
				t.Helper()
				if text == "" {
					return
				}
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			home := os.Getenv("HOME")
			for _, folder := range []string{".claude", ".claude-kamar"} {
				write(filepath.Join(home, folder, ".claude.json"), "{}")
			}
			for _, folder := range c.over {
				write(filepath.Join(home, folder, "over"), "x")
			}
			for _, folder := range c.out {
				write(filepath.Join(home, folder, "out"), "x")
			}
			for _, folder := range c.noPlan {
				write(filepath.Join(home, folder, "noplan"), "x")
			}
			for _, folder := range c.unnamed {
				write(filepath.Join(home, folder, "unnamed"), "x")
			}
			for _, folder := range c.broken {
				write(filepath.Join(home, folder, "broken"), "x")
			}
			write(filepath.Join(w.config, "kamar", "kamar.yaml"), strings.ReplaceAll(c.kamar, "$HOME", home))
			write(filepath.Join(w.config, "kamar", "worker.yaml"), c.worker)
			if strings.Contains(c.kamar, paid) && !c.noKey {
				k, err := open()
				if err != nil {
					t.Fatal(err)
				}
				if err := k.vault().Set("claude-account:~/.claude-api", account.AnthropicKey, "sk-test-1"); err != nil {
					t.Fatal(err)
				}
				k.Close()
			}
			write(filepath.Join(w.data, "chat-folder.json"), c.settings)

			var got []checked
			for _, f := range w.d.check(context.Background()) {
				if strings.HasPrefix(f.Name, "Claude Code's ") {
					got = append(got, f)
				}
			}
			if len(got) != len(c.want) {
				t.Fatalf("doctor says %+v; want %q", got, c.want)
			}
			for i, want := range c.want {
				status, folder, _ := strings.Cut(want, " ")
				if words := strings.FieldsFunc(got[i].Detail, func(r rune) bool { return strings.ContainsRune(" ,:;", r) }); got[i].Status != status || !slices.Contains(words, folder) {
					t.Errorf("%s = %s %q; want %s", got[i].Name, got[i].Status, got[i].Detail, want)
				}
				if status == checkFail && folder == "~/.claude-kamar" && !strings.Contains(got[i].Fix, "run CLAUDE_CONFIG_DIR=~/.claude-kamar claude") {
					t.Errorf("the fix signs in to another account: %q", got[i].Fix)
				}
			}
		})
	}
}

// TestDoctorTakesThePortOfAKamarServeThatRuns checks that a kamar serve already on the port, as one that runs as a
// service, is no failure: doctor knows it by how kamar's API answers, and only another program fails the check.
func TestDoctorTakesThePortOfAKamarServeThatRuns(t *testing.T) {
	w := newDoctorWorld(t)
	srv := httptest.NewServer((&api.Server{}).Handler())
	defer srv.Close()
	w.d.Listen = srv.Listener.Addr().String()
	if f := found(t, w.d.check(context.Background()), "port"); f.Status != checkOK || !strings.Contains(f.Detail, "kamar serve runs at") {
		t.Errorf("a kamar serve on the port = %s %q", f.Status, f.Detail)
	}
	other := httptest.NewServer(http.NotFoundHandler())
	defer other.Close()
	w.d.Listen = other.Listener.Addr().String()
	if f := found(t, w.d.check(context.Background()), "port"); f.Status != checkFail {
		t.Errorf("another web server on the port = %s %q", f.Status, f.Detail)
	}
}

func TestDoctorSaysWhatToFixAndFailsTheCommand(t *testing.T) {
	w := newDoctorWorld(t)
	os.Remove(filepath.Join(w.bin, "claude"))
	os.Remove(filepath.Join(w.bin, "systemctl"))
	// The command asks GitHub itself: with no token, it asks nothing.
	os.Remove(filepath.Join(w.config, "kamar", "github-token"))
	out, err := execute(t, "doctor", "--listen", "127.0.0.1:0")
	if err != errQuiet {
		t.Errorf("doctor with a failure = %v", err)
	}
	for _, want := range []string{"FAIL  Claude Code: kamar cannot find claude", "      fix: install it with curl", "ok    git: ",
		"\n1 thing to fix before kamar can run here.\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor's output lacks %q:\n%s", want, out)
		}
	}
	// With the claude back, only what kamar works without is left.
	w.program(t, "claude", `case "$1" in --version) echo "2.1.0 (Claude Code)" ;; auth) echo '{"loggedIn": true}' ;; esac`)
	out, err = execute(t, "doctor", "--listen", "127.0.0.1:0")
	if err != nil || !strings.Contains(out, "kamar can run here; 2 warnings are things it works without.") {
		t.Errorf("doctor with a warning = %v\n%s", err, out)
	}
}
