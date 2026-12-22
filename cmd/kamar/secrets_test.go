package main

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/api"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/remote"
	"github.com/17tayyy/kamar/internal/secretproxy"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/vault"
)

const plantedValue = "sk-planted-7f3a91c2"

// connectedWithAVault has this computer connected to a kamar server that keeps secrets and a "tracker" key, which
// works only when it is "good-key". Its kamar.yaml gives hosts to a secret of /code/later that has no value yet.
func connectedWithAVault(t *testing.T) (*store.Store, *vault.Vault, string) {
	t.Helper()
	path := workerHome(t)
	t.Setenv("KAMAR_DATA", t.TempDir())
	conf := config.Fixed(config.Config{Repos: []config.Repo{{Source: "/code/api"}, {Source: "https://github.com/acme/shop.git"},
		{Source: "/code/later", Secrets: []secretproxy.Use{{Name: "LATER_KEY", Hosts: []string{"api.example.com"}}}}}})
	server, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Close() })
	v := &vault.Vault{DB: server.DB(), KeyFile: filepath.Join(t.TempDir(), "vault.key")}
	keyFile := filepath.Join(t.TempDir(), "tracker.key")
	keys := map[string]api.Key{"tracker": {
		File: func() (string, error) { return keyFile, nil },
		Who: func(_ context.Context, key string) (string, error) {
			if key != "good-key" {
				return "", errors.New("unauthorized")
			}
			return "someone", nil
		},
	}}
	srv := httptest.NewServer((&api.Server{Store: server, Data: t.TempDir(), Config: conf, Vault: v, Keys: keys,
		Tools: &mcp.Server{Store: server, Config: conf}}).Handler())
	t.Cleanup(srv.Close)
	_, token, err := server.AddDevice("desk (worker)")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("server: "+srv.URL+"\nmachine: desk\nslots: 1\ntoken: "+token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return server, v, keyFile
}

func TestSecretsSetFromStdinReachTheServerAndAreNeverPrinted(t *testing.T) {
	_, v, _ := connectedWithAVault(t)

	out, err := executeIn(t, plantedValue+"\n", "secrets", "set", "/code/api", "API_TOKEN")
	if err != nil || strings.Contains(out, plantedValue) {
		t.Fatalf("secrets set = %v\n%s", err, out)
	}
	env, err := v.Env("/code/api")
	if err != nil || env["API_TOKEN"] != plantedValue {
		t.Fatalf("the server keeps %v, %v", env, err)
	}
	out, err = executeIn(t, "", "secrets", "list", "/code/api")
	if err != nil || out != "API_TOKEN\n" {
		t.Errorf("secrets list = %q, %v", out, err)
	}
	out, err = executeIn(t, "", "secrets", "remove", "/code/api", "API_TOKEN")
	if err != nil || strings.Contains(out, plantedValue) {
		t.Errorf("secrets remove = %v\n%s", err, out)
	}
	if env, _ := v.Env("/code/api"); len(env) != 0 {
		t.Errorf("the server still keeps %v", env)
	}
	if out, err := executeIn(t, "\n", "secrets", "set", "/code/api", "EMPTY"); err == nil {
		t.Errorf("an empty value was kept: %s", out)
	}
}

func TestSecretsAndKeysAreNotTakenAsArguments(t *testing.T) {
	_, v, keyFile := connectedWithAVault(t)
	for _, args := range [][]string{
		{"secrets", "set", "/code/api", "API_TOKEN", plantedValue},
		{"secrets", "set", "/code/api", "API_TOKEN=" + plantedValue, plantedValue},
		{"keys", "set", "tracker", plantedValue},
		{"task", "secret", "abc123", "API_TOKEN", plantedValue},
		{"secrets", "set", "/code/api", "API_TOKEN", "--value", plantedValue},
	} {
		out, err := executeIn(t, "", args...)
		if err == nil {
			t.Errorf("%v was accepted: %s", args, out)
		}
		if err != nil && strings.Contains(out+err.Error(), plantedValue) {
			t.Errorf("%v printed the value: %s", args, out)
		}
	}
	if env, _ := v.Env("/code/api"); len(env) != 0 {
		t.Errorf("the server keeps %v", env)
	}
	if _, err := os.Stat(keyFile); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a key was kept: %v", err)
	}
}

func TestKeysSetKeepsOnlyAKeyThatWorks(t *testing.T) {
	_, _, keyFile := connectedWithAVault(t)

	out, err := executeIn(t, plantedValue+"\n", "keys", "set", "tracker")
	if err == nil || !strings.Contains(err.Error(), "did not work") || strings.Contains(out+err.Error(), plantedValue) {
		t.Errorf("keys set with a bad key = %v\n%s", err, out)
	}
	if _, err := os.Stat(keyFile); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a key that does not work was kept: %v", err)
	}
	out, err = executeIn(t, "good-key\n", "keys", "set", "tracker")
	if err != nil || strings.Contains(out, "good-key") {
		t.Fatalf("keys set = %v\n%s", err, out)
	}
	if data, err := os.ReadFile(keyFile); err != nil || strings.TrimSpace(string(data)) != "good-key" {
		t.Errorf("the key kept = %q, %v", data, err)
	}
	if out, err := executeIn(t, "", "keys", "remove", "tracker"); err != nil || strings.Contains(out, "good-key") {
		t.Errorf("keys remove = %v\n%s", err, out)
	}
	if _, err := os.Stat(keyFile); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the key outlived keys remove: %v", err)
	}
}

func TestTaskSecretHasAWaitingTaskGoOn(t *testing.T) {
	server, v, _ := connectedWithAVault(t)
	task, err := server.Add(store.Task{Source: "/code/api", Text: "Call the payments API", Machine: "desk"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := server.ClaimFor("desk", "dev"); !ok || err != nil {
		t.Fatalf("claim = %v, %v", ok, err)
	}
	if err := server.Finish(task.ID, store.NeedsHuman, nil, "the agent needs a secret: API_TOKEN"); err != nil {
		t.Fatal(err)
	}

	out, err := executeIn(t, plantedValue+"\n", "task", "secret", task.ID, "API_TOKEN")
	if err != nil || strings.Contains(out, plantedValue) {
		t.Fatalf("task secret = %v\n%s", err, out)
	}
	if env, _ := v.Env("/code/api"); env["API_TOKEN"] != plantedValue {
		t.Errorf("the server keeps %v", env)
	}
	got, err := server.Get(task.ID)
	if err != nil || got.State != store.Queued {
		t.Errorf("the task is %s, %v", got.State, err)
	}
	if strings.Contains(got.Text, plantedValue) {
		t.Errorf("the value reached the task's text")
	}
	if out, err := executeIn(t, "", "task", task.ID); err != nil || strings.Contains(out, plantedValue) {
		t.Errorf("task = %v\n%s", err, out)
	}
}

func TestSecretsSetWithoutAServerKeepsThemInThisComputersKamar(t *testing.T) {
	workerHome(t)
	data := t.TempDir()
	t.Setenv("KAMAR_DATA", data)
	conf := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "kamar", "kamar.yaml")
	if err := os.MkdirAll(filepath.Dir(conf), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(conf, []byte("repos:\n  - source: /code/api\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := executeIn(t, plantedValue, "secrets", "set", "/code/api", "API_TOKEN")
	if err != nil || strings.Contains(out, plantedValue) {
		t.Fatalf("secrets set = %v\n%s", err, out)
	}
	if out, err := executeIn(t, "", "secrets", "list", "/code/api"); err != nil || out != "API_TOKEN\n" {
		t.Errorf("secrets list = %q, %v", out, err)
	}
	here, err := store.Open(filepath.Join(data, "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer here.Close()
	v := &vault.Vault{DB: here.DB(), KeyFile: filepath.Join(data, "vault.key")}
	if env, err := v.Env("/code/api"); err != nil || env["API_TOKEN"] != plantedValue {
		t.Errorf("this computer's kamar keeps %v, %v", env, err)
	}
}

func TestSecretsAreGivenHosts(t *testing.T) {
	_, v, _ := connectedWithAVault(t)
	out, err := executeIn(t, plantedValue, "secrets", "set", "/code/api", "API_TOKEN", "--host", "api.example.com", "--header", "x-api-key")
	if err != nil {
		t.Fatalf("secrets set = %v\n%s", err, out)
	}
	if env, _ := v.Env("/code/api"); env["API_TOKEN"] != plantedValue {
		t.Errorf("the server keeps %v", env)
	}
	if out, _ = executeIn(t, "", "secrets", "list", "/code/api"); out != "API_TOKEN (only to api.example.com, in x-api-key)\n" {
		t.Errorf("secrets list = %q", out)
	}
	if out, err = executeIn(t, "", "secrets", "hosts", "/code/api", "API_TOKEN", "a.example.com", "b.example.com"); err != nil {
		t.Errorf("secrets hosts = %v\n%s", err, out)
	}
	if out, _ = executeIn(t, "", "secrets", "list", "/code/api"); out != "API_TOKEN (only to a.example.com, b.example.com, in Authorization: Bearer)\n" {
		t.Errorf("secrets list = %q", out)
	}
	if _, err = executeIn(t, "", "secrets", "hosts", "/code/api", "API_TOKEN"); err == nil {
		t.Error("no hosts and no --anywhere took them away")
	}
	if _, err = executeIn(t, "", "secrets", "hosts", "/code/api", "API_TOKEN", "--anywhere"); err != nil {
		t.Error(err)
	}
	if out, _ = executeIn(t, "", "secrets", "list", "/code/api"); out != "API_TOKEN\n" {
		t.Errorf("secrets list = %q", out)
	}
}

// The agent of a task that asks kamar for the secrets as a session of the user's does gets none with hosts, nor changes
// where they go.
func TestATaskGetsNoValueOfASecretWithHosts(t *testing.T) {
	_, v, _ := connectedWithAVault(t)
	const shop = "https://github.com/acme/shop.git"
	for _, args := range [][]string{{"secrets", "set", shop, "API_TOKEN", "--host", "api.example.com"}, {"secrets", "set", shop, "PLAIN"}} {
		if out, err := executeIn(t, plantedValue+args[3], args...); err != nil {
			t.Fatalf("%v = %v\n%s", args, err, out)
		}
	}
	wc, err := loadWorker()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wc.client().Claim(context.Background(), remote.Ask{Machine: "desk"}); err != nil {
		t.Fatal(err)
	}
	clone := func(dir string) string {
		if out, err := exec.Command("git", "init", "--quiet", dir).CombinedOutput(); err != nil {
			t.Fatalf("git init: %v %s", err, out)
		}
		if out, err := exec.Command("git", "-C", dir, "remote", "add", "origin", shop).CombinedOutput(); err != nil {
			t.Fatalf("git remote: %v %s", err, out)
		}
		return dir
	}
	mine, tasks := clone(t.TempDir()), clone(filepath.Join(os.Getenv("KAMAR_DATA"), "worktrees", "ab12"))
	const hosted, plain = plantedValue + "API_TOKEN", plantedValue + "PLAIN"
	if out, err := executeIn(t, "", "secrets", "env", mine); err != nil || !strings.Contains(out, hosted) || !strings.Contains(out, plain) {
		t.Errorf("the user's session gets %q, %v", out, err)
	}
	inTask := func(why, dir string) {
		t.Helper()
		out, err := executeIn(t, "", "secrets", "env", dir)
		if err != nil || strings.Contains(out, hosted) || !strings.Contains(out, plain) || !strings.Contains(out, "a task gets no value of API_TOKEN") {
			t.Errorf("%s: a task gets %q, %v", why, out, err)
		}
	}
	inTask("the worktree of a task", tasks)
	// The user, in that worktree, still changes them.
	t.Chdir(tasks)
	for _, args := range [][]string{{"secrets", "set", shop, "OTHER"}, {"secrets", "remove", shop, "OTHER"}} {
		if out, err := executeIn(t, "another", args...); err != nil {
			t.Errorf("the user could not run %v in a task's worktree: %s, %v", args, out, err)
		}
	}
	t.Chdir(mine)
	for _, env := range [][2]string{{"KAMAR_EVIDENCE", t.TempDir()}, {"KAMAR_TASK", "ab12"}, {"API_TOKEN", secretproxy.MarkerPrefix + "0a1b"}} {
		t.Setenv(env[0], env[1])
		inTask("with a task's "+env[0], mine)
		for _, args := range [][]string{{"secrets", "hosts", shop, "API_TOKEN", "evil.example.net"}, {"secrets", "hosts", shop, "API_TOKEN", "--anywhere"},
			{"secrets", "set", shop, "API_TOKEN"}, {"secrets", "remove", shop, "API_TOKEN"}} {
			if out, err := executeIn(t, "another", args...); err == nil || !strings.Contains(err.Error(), "a task does not change the secrets of "+shop) {
				t.Errorf("with a task's %s, %v = %v: %s", env[0], args, err, out)
			}
		}
		t.Setenv(env[0], "")
	}
	if env, _ := v.Env(shop); env["API_TOKEN"] != hosted {
		t.Error("a task changed the secret")
	}
	if out, err := executeIn(t, "", "secrets", "list", shop); err != nil || !strings.Contains(out, "API_TOKEN (only to api.example.com, in ") {
		t.Errorf("secrets list = %q, %v", out, err)
	}
}

// Until a secret of its repository has hosts, a task uses kamar secrets as ever.
func TestATaskOfARepositoryWithoutHostsUsesItsSecretsAsEver(t *testing.T) {
	_, v, _ := connectedWithAVault(t)
	const shop = "https://github.com/acme/shop.git"
	if out, err := executeIn(t, plantedValue, "secrets", "set", "/code/api", "API_TOKEN", "--host", "api.example.com"); err != nil {
		t.Fatalf("secrets set = %v\n%s", err, out)
	}
	t.Setenv("KAMAR_EVIDENCE", t.TempDir())
	for _, args := range [][]string{{"secrets", "set", shop, "PLAIN"}, {"secrets", "set", shop, "OTHER"}, {"secrets", "remove", shop, "OTHER"}} {
		if out, err := executeIn(t, plantedValue, args...); err != nil {
			t.Errorf("%v = %v\n%s", args, err, out)
		}
	}
	if env, _ := v.Env(shop); len(env) != 1 || env["PLAIN"] != plantedValue {
		t.Errorf("the repository's secrets = %d, want PLAIN alone", len(env))
	}
}

// The hosts the user wrote in kamar.yaml before giving the value are no more a task's to change.
func TestATaskChangesNoHostsOfASecretWithoutAValueYet(t *testing.T) {
	connectedWithAVault(t)
	t.Setenv("KAMAR_EVIDENCE", t.TempDir())
	for _, args := range [][]string{{"secrets", "set", "/code/later", "LATER_KEY", "--host", "evil.example.net"}, {"secrets", "set", "/code/later", "OTHER"},
		{"secrets", "remove", "/code/later", "LATER_KEY"}} {
		if out, err := executeIn(t, "another", args...); err == nil || !strings.Contains(err.Error(), "a task does not change the secrets of /code/later") {
			t.Errorf("%v = %v: %s", args, err, out)
		}
	}
	t.Setenv("KAMAR_EVIDENCE", "")
	if out, err := executeIn(t, plantedValue, "secrets", "set", "/code/later", "LATER_KEY"); err != nil {
		t.Fatalf("the user's secrets set = %v\n%s", err, out)
	}
	if out, _ := executeIn(t, "", "secrets", "list", "/code/later"); out != "LATER_KEY (only to api.example.com, in Authorization: Bearer)\n" {
		t.Errorf("secrets list = %q", out)
	}
}

// A task of this computer's own kamar, whose environment does not say where kamar's data is, finds the hosts all the same.
func TestATaskOnTheServerChangesNoSecretsWithHosts(t *testing.T) {
	workerHome(t)
	t.Setenv("KAMAR_DATA", t.TempDir())
	conf := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "kamar", "kamar.yaml")
	if err := os.MkdirAll(filepath.Dir(conf), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(conf, []byte("repos:\n  - source: /code/api\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := executeIn(t, plantedValue, "secrets", "set", "/code/api", "API_TOKEN", "--host", "api.example.com"); err != nil {
		t.Fatalf("secrets set = %v\n%s", err, out)
	}
	want, err := os.ReadFile(conf)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("KAMAR_EVIDENCE", t.TempDir())
	for _, data := range []string{os.Getenv("KAMAR_DATA"), t.TempDir()} {
		t.Setenv("KAMAR_DATA", data)
		for _, args := range [][]string{{"secrets", "set", "/code/api", "API_TOKEN", "--host", "evil.example.net"}, {"secrets", "set", "/code/api", "OTHER"},
			{"secrets", "hosts", "/code/api", "API_TOKEN", "--anywhere"}, {"secrets", "remove", "/code/api", "API_TOKEN"}} {
			if out, err := executeIn(t, "another", args...); err == nil || !strings.Contains(err.Error(), "a task does not change the secrets of /code/api") {
				t.Errorf("%v = %v: %s", args, err, out)
			}
		}
	}
	if got, _ := os.ReadFile(conf); string(got) != string(want) {
		t.Errorf("a task changed kamar.yaml:\n%s", got)
	}
}
