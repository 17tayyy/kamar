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

	"github.com/17tayyy/kamar/internal/remote"
)

func TestTurningRemoteControlOnTrustsTheFolderAndKeepsTheRest(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"theme":"dark","projects":{"/x":{"allowedTools":["Bash"]}}}`), 0o600)
	if err := trustFolder(home); err != nil {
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
