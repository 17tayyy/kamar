package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/17tayyy/kamar/internal/secretproxy"
)

// pairingServer approves every pairing at once with token.
func pairingServer(t *testing.T, token string) string {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/pair", func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"id": "p1", "code": "ABCD"})
	})
	mux.HandleFunc("GET /api/pair/p1", func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"state": "approved", "token": token})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL
}

func workerYAML(t *testing.T) (string, map[string]any) {
	t.Helper()
	path, err := workerFile()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("worker.yaml is %v, not 0600", info.Mode().Perm())
	}
	var got map[string]any
	if err := yaml.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	return string(data), got
}

func workerHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("KAMAR_ACCESS_SECRET", "")
	// As the user runs kamar, also when these tests are the checks of a task of kamar's.
	for _, k := range []string{"KAMAR_EVIDENCE", "KAMAR_WORKTREE", "KAMAR_TASK"} {
		t.Setenv(k, "")
	}
	for _, kv := range os.Environ() {
		if k, v, _ := strings.Cut(kv, "="); strings.HasPrefix(v, secretproxy.MarkerPrefix) {
			t.Setenv(k, "")
		}
	}
	return filepath.Join(home, ".config", "kamar", "worker.yaml")
}

func TestConnectingAgainKeepsWhatWorkerYAMLHad(t *testing.T) {
	path := workerHome(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	old := "server: https://old.example.com\nmachine: old\nslots: 1\n# the WSL has 20G\nmemory: 10G\ntoken: old-token\n" +
		"access_id: old-id\naccess_secret: old-secret\nremote_control: /home/user/code\nsomething_new: kept\n"
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	server := pairingServer(t, "new-token")
	if out, err := execute(t, "worker", "connect", server, "--name", "workstation", "--slots", "2"); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	raw, got := workerYAML(t)
	want := map[string]any{
		"server": server, "machine": "workstation", "slots": 2, "token": "new-token",
		"memory": "10G", "remote_control": "/home/user/code", "something_new": "kept",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v\n%s", k, got[k], v, raw)
		}
	}
	for _, k := range []string{"access_id", "access_secret"} {
		if _, ok := got[k]; ok {
			t.Errorf("%s stayed from the old connection, though this one has no Access token\n%s", k, raw)
		}
	}
	wc, err := loadWorker()
	if err != nil {
		t.Fatal(err)
	}
	if wc.Memory != "10G" || wc.RemoteControl != "/home/user/code" || wc.Token != "new-token" {
		t.Errorf("kamar worker reads %+v", wc)
	}
}

func TestConnectingAgainWithAccessSetsTheNewToken(t *testing.T) {
	path := workerHome(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("server: x\nmachine: m\nslots: 1\ntoken: t\nmemory: 10G\naccess_id: old-id\naccess_secret: old-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KAMAR_ACCESS_SECRET", "new-secret")
	if out, err := execute(t, "worker", "connect", pairingServer(t, "new-token"), "--name", "m", "--access-id", "new-id"); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	raw, got := workerYAML(t)
	if got["access_id"] != "new-id" || got["access_secret"] != "new-secret" || got["memory"] != "10G" || got["token"] != "new-token" {
		t.Errorf("worker.yaml is\n%s", raw)
	}
}

func TestConnectingWithoutWorkerYAMLCreatesIt(t *testing.T) {
	workerHome(t)
	server := pairingServer(t, "tok")
	if out, err := execute(t, "worker", "connect", server, "--name", "laptop"); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	raw, got := workerYAML(t)
	want := map[string]any{"server": server, "machine": "laptop", "slots": 3, "token": "tok"}
	if len(got) != len(want) {
		t.Errorf("worker.yaml has other keys than %v\n%s", want, raw)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v\n%s", k, got[k], v, raw)
		}
	}
}

func TestConnectingOverABrokenWorkerYAMLLeavesItAndSpendsNothing(t *testing.T) {
	for _, broken := range []string{"memory: [10G\n", "- memory\n"} {
		for _, args := range [][]string{{"worker", "connect", "", "--name", "m"}, {"worker", "join", "", "code"}} {
			path := workerHome(t)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(broken), 0o600); err != nil {
				t.Fatal(err)
			}
			asked := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				asked++
				http.Error(w, "no", http.StatusTeapot)
			}))
			args[2] = srv.URL
			if _, err := execute(t, args...); err == nil || !strings.Contains(err.Error(), "worker.yaml") {
				t.Errorf("%v over %q: %v", args[:2], broken, err)
			}
			srv.Close()
			if asked != 0 {
				t.Errorf("%v over %q asked the server %d times before it knew it could not save", args[:2], broken, asked)
			}
			if data, _ := os.ReadFile(path); string(data) != broken {
				t.Errorf("worker.yaml became %q", data)
			}
		}
	}
}
