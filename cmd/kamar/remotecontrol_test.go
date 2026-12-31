package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/exetest"
	"github.com/17tayyy/kamar/internal/remote"
)

func TestTurningRemoteControlOnTrustsTheFolderAndKeepsTheRest(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"theme":"dark","projects":{"/x":{"allowedTools":["Bash"]}}}`), 0o600)
	if err := trustFolder(home, ""); err != nil {
		t.Fatal(err)
	}
	var conf map[string]any
	data, _ := os.ReadFile(filepath.Join(home, ".claude.json"))
	json.Unmarshal(data, &conf)
	projects := conf["projects"].(map[string]any)
	if conf["theme"] != "dark" || projects["/x"] == nil || projects[home].(map[string]any)["hasTrustDialogAccepted"] != true {
		t.Errorf("~/.claude.json = %s", data)
	}
	if got := expandHome("~/code"); got != filepath.Join(home, "code") {
		t.Errorf("~/code = %s", got)
	}
}

func TestClaudeConfigInWorkerYamlIsTheClaudeCodeKamarStartsAndTrustsFoldersIn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	agents := filepath.Join(home, ".claude-agents")
	os.Mkdir(agents, 0o700)
	var wc workerConfig
	if err := yaml.Unmarshal([]byte("server: https://kamar.example.com\nremote_control: "+home+"\nclaude_config: ~/.claude-agents\n"), &wc); err != nil {
		t.Fatal(err)
	}
	data, _ := yaml.Marshal(wc)
	if !strings.Contains(string(data), "claude_config: ~/.claude-agents") {
		t.Errorf("turning Remote Control on or off rewrites worker.yaml as:\n%s", data)
	}
	if _, err := useClaudeConfig("~/missing"); err == nil {
		t.Error("a claude_config that is not a folder was taken")
	}
	dir, err := useClaudeConfig(wc.ClaudeConfig)
	if err != nil || dir != agents || os.Getenv("CLAUDE_CONFIG_DIR") != agents {
		t.Fatalf("useClaudeConfig = %q, %v; CLAUDE_CONFIG_DIR = %q", dir, err, os.Getenv("CLAUDE_CONFIG_DIR"))
	}
	if err := trustFolder(home, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude.json")); err == nil {
		t.Error("the folder was trusted in ~/.claude.json, which the agents' Claude Code does not read")
	}
	var conf map[string]any
	raw, _ := os.ReadFile(filepath.Join(agents, ".claude.json"))
	json.Unmarshal(raw, &conf)
	projects, _ := conf["projects"].(map[string]any)
	if trusted, _ := projects[home].(map[string]any); trusted["hasTrustDialogAccepted"] != true {
		t.Errorf("%s/.claude.json = %s", agents, raw)
	}
}

func TestASessionInTheHomeFolderFindsKamarsRepositoriesTwoLevelsDown(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		remote := r.URL.Query().Get("remote")
		repo := ""
		if strings.Contains(remote, "acme/") {
			repo = strings.TrimSuffix(remote[strings.Index(remote, "acme/"):], ".git")
		}
		json.NewEncoder(w).Encode(map[string]any{"version": "v1", "repo": repo, "gates": []string{}})
	}))
	defer srv.Close()
	home := t.TempDir()
	for dir, origin := range map[string]string{
		"api":            "https://github.com/acme/api.git",
		"Work/web":       "git@github.com:acme/web.git",
		"hobby":          "https://github.com/me/hobby.git",
		".hidden/x":      "https://github.com/acme/hidden.git",
		"a/b/too-deep":   "https://github.com/acme/deep.git",
		"node_modules/y": "https://github.com/acme/dep.git",
	} {
		path := filepath.Join(home, dir)
		os.MkdirAll(path, 0o755)
		for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", origin}} {
			if out, err := exec.Command("git", append([]string{"-C", path}, args...)...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v %s", args, err, out)
			}
		}
	}
	got := reposIn(context.Background(), remote.Client{Server: srv.URL}, home)
	var names []string
	for _, r := range got {
		names = append(names, r.Folder+"="+r.Info.Repo)
	}
	if strings.Join(names, " ") != "Work/web=acme/web api=acme/api" {
		t.Errorf("kamar's repositories under the home folder = %v", names)
	}
}

func TestARemoteControlAnEarlierWorkerLeftIsStoppedFirst(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	leftover := exec.Command("sh", "-c", `trap "exit 0" INT; while :; do sleep 0.1; done`, "remote-control")
	leftover.SysProcAttr = groupAttr()
	if err := leftover.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- leftover.Wait() }()
	// Until the child has exec'd sh, its cmdline is the test's, and stopLeftover would take it for another process.
	cmdline := fmt.Sprintf("/proc/%d/cmdline", leftover.Process.Pid)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if raw, err := os.ReadFile(cmdline); err != nil || strings.Contains(string(raw), "remote-control") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the leftover Remote Control did not start")
		}
	}
	path, err := remoteControlPIDFile()
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(path), 0o700)
	os.WriteFile(path, []byte(strconv.Itoa(leftover.Process.Pid)), 0o600)
	stopLeftover()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		leftover.Process.Kill()
		t.Fatal("the leftover Remote Control still runs")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("its pid file stays: %v", err)
	}
	stopLeftover()
}

func TestRemoteControlRunsWithItsOwnAccount(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude-tasks"))
	if state, err := brainStateDir(); err != nil {
		t.Fatal(err)
	} else if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	chats := filepath.Join(home, ".claude-chats")
	os.Mkdir(chats, 0o700)
	bin := filepath.Join(home, "bin")
	os.Mkdir(bin, 0o700)
	exetest.Write(t, filepath.Join(bin, "claude"), "#!/bin/sh\necho \"${CLAUDE_CONFIG_DIR-none}\" > \"$(dirname \"$0\")/ran.tmp\"; mv \"$(dirname \"$0\")/ran.tmp\" \"$(dirname \"$0\")/ran\"\n")
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	for config, want := range map[string]string{chats: chats, filepath.Join(home, ".claude"): "none", "": filepath.Join(home, ".claude-tasks")} {
		os.Remove(filepath.Join(bin, "ran"))
		rc := &remoteControl{say: func(line string) { t.Log(line) }}
		rc.start(home, config)
		var got []byte
		for end := time.Now().Add(10 * time.Second); len(got) == 0 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			got, _ = os.ReadFile(filepath.Join(bin, "ran"))
		}
		rc.stop()
		if strings.TrimSpace(string(got)) != want {
			t.Errorf("with the account in %q Remote Control ran in %q, not %q", config, got, want)
		}
	}
	// Claude Code's own folder keeps its trusted folders beside it, any other inside.
	for _, path := range []string{filepath.Join(chats, ".claude.json"), filepath.Join(home, ".claude.json")} {
		if raw, err := os.ReadFile(path); err != nil || !strings.Contains(string(raw), home) {
			t.Errorf("%s = %s, %v", path, raw, err)
		}
	}
}

func TestRemoteControlStartsOnceSettingsSaidItsAccount(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	if state, err := brainStateDir(); err != nil {
		t.Fatal(err)
	} else if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	path, err := workerFile()
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(path), 0o700)
	os.WriteFile(path, []byte("server: https://kamar.example.com\ntoken: t\nremote_control: "+home+"\n"), 0o600)
	chats := filepath.Join(home, ".claude-chats")
	os.Mkdir(chats, 0o700)
	bin := filepath.Join(home, "bin")
	os.Mkdir(bin, 0o700)
	exetest.Write(t, filepath.Join(bin, "claude"), "#!/bin/sh\necho \"${CLAUDE_CONFIG_DIR-none}\" >> \"$(dirname \"$0\")/ran\"\nexec sleep 60\n")
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	accounts := &account.Keeper{Tell: func(context.Context, account.Report) error { return nil }, Say: func(line string) { t.Log(line) }}
	rc := &remoteControl{say: func(line string) { t.Log(line) }, account: accounts.Dir, heard: accounts.Heard()}
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		rc.run(ctx)
	}()
	ran := func() string {
		raw, _ := os.ReadFile(filepath.Join(bin, "ran"))
		return strings.TrimSpace(string(raw))
	}
	time.Sleep(300 * time.Millisecond)
	if got := ran(); got != "" {
		t.Errorf("before Settings said its account it ran with %q", got)
	}
	accounts.Settle(&chats)
	accounts.Settle(&chats)
	for end := time.Now().Add(10 * time.Second); ran() == "" && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
	}
	cancel()
	<-ended
	if got := ran(); got != chats {
		t.Errorf("it ran with %q, not once with %q", got, chats)
	}
}

func TestRemoteControlNeverRunsWithAnotherAccountWhileItsOwnIsMissing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	tasks := filepath.Join(home, ".claude-tasks")
	os.Mkdir(tasks, 0o700)
	t.Setenv("CLAUDE_CONFIG_DIR", tasks)
	if state, err := brainStateDir(); err != nil {
		t.Fatal(err)
	} else if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	path, err := workerFile()
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(path), 0o700)
	os.WriteFile(path, []byte("server: https://kamar.example.com\ntoken: t\nremote_control: "+home+"\n"), 0o600)
	bin := filepath.Join(home, "bin")
	os.Mkdir(bin, 0o700)
	exetest.Write(t, filepath.Join(bin, "claude"), "#!/bin/sh\nexec sleep 60\n")
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	missing := "~/missing"
	accounts := &account.Keeper{}
	accounts.Settle(&missing)

	for _, running := range []bool{false, true} {
		said := make(chan string, 10)
		rc := &remoteControl{say: func(line string) { t.Log(line); said <- line }, account: accounts.Dir, heard: accounts.Heard()}
		var exited chan struct{}
		if running {
			// It ran with the account of the tasks until Settings named the one that is not there.
			t.Cleanup(rc.stop)
			rc.start(home, "")
			if line := <-said; !strings.HasPrefix(line, "Remote Control runs in ") {
				t.Fatalf("it did not start: %s", line)
			}
			exited = rc.exited
		}
		ctx, cancel := context.WithCancel(t.Context())
		ended := make(chan struct{})
		go func() {
			defer close(ended)
			rc.run(ctx)
		}()
		select {
		case line := <-said:
			if !strings.HasPrefix(line, "Remote Control does not run: ") || !strings.Contains(line, "missing is not a folder") {
				t.Errorf("running before: %v; with its account missing it said %q", running, line)
			}
		case <-time.After(10 * time.Second):
			t.Errorf("running before: %v; with its account missing it said nothing", running)
		}
		if running {
			select {
			case <-exited:
			case <-time.After(10 * time.Second):
				t.Error("it still runs with the account of the tasks")
			}
		}
		cancel()
		<-ended
		for len(said) > 0 {
			if line := <-said; strings.HasPrefix(line, "Remote Control runs in ") {
				t.Errorf("running before: %v; it started with another account: %s", running, line)
			}
		}
	}
}

// A worker.yaml with every setting kamar ever wrote there starts, that of the account the conversations had among them,
// which is Remote Control's.
func TestAWorkerYamlOfBeforeStillStarts(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	os.Mkdir(filepath.Join(cfg, "kamar"), 0o700)
	of := "server: https://kamar.example.com\nmachine: desk\nslots: 2\nmemory: 10G\ntoken: t\naccess_id: i\naccess_secret: s\n" +
		"remote_control: /home/me\nclaude_config: ~/.claude-agents\nchat_claude_config: ~/.claude-chats\n"
	if err := os.WriteFile(filepath.Join(cfg, "kamar", "worker.yaml"), []byte(of), 0o600); err != nil {
		t.Fatal(err)
	}
	wc, err := loadWorker()
	if err != nil || wc.Slots != 2 || wc.ClaudeConfig != "~/.claude-agents" || wc.ChatClaudeConfig != "~/.claude-chats" || wc.RemoteControl != "/home/me" {
		t.Errorf("it reads %+v, %v", wc, err)
	}
}
