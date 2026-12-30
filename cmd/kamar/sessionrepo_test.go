package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/remote"
)

func TestASessionGetsItsRepositorysSecretsInItsShellOnly(t *testing.T) {
	run := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", run)
	envFile := filepath.Join(t.TempDir(), "hook-1.sh")
	t.Setenv("CLAUDE_ENV_FILE", envFile)
	if err := giveSecrets("abc-123", map[string]string{"STRIPE_KEY": "sk_'test", "DSN": "x"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(run, "kamar", "secrets-abc-123.sh")
	data, _ := os.ReadFile(path)
	if string(data) != "export DSN='x'\nexport STRIPE_KEY='sk_'\\''test'\n" {
		t.Errorf("the secrets file = %q", data)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Errorf("others can read the secrets: %v", st.Mode())
	}
	if line, _ := os.ReadFile(envFile); string(line) != "[ -r '"+path+"' ] && . '"+path+"'\n" {
		t.Errorf("Claude Code's env file = %q", line)
	}
	dropSecrets("abc-123")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the secrets outlive the session: %v", err)
	}

	info := remote.SessionRepo{Repo: "acme/api", Setup: "uv sync", Gates: []string{"test= go test ./...", "npm run lint"},
		Secrets: map[string]string{"STRIPE_KEY": "sk_test_123"}}
	said := describeRepo(info, true)
	for _, want := range []string{"acme/api, one of kamar's", "`uv sync`", "- test: `go test ./...`", "- `npm run lint`", "by name: STRIPE_KEY", "never to paste it"} {
		if !strings.Contains(said, want) {
			t.Errorf("the session hears %q, without %q", said, want)
		}
	}
	if strings.Contains(said, "sk_test") {
		t.Errorf("a secret's value reached the session: %s", said)
	}
	if said := describeRepo(info, false); !strings.Contains(said, "could not get") {
		t.Errorf("secrets that did not reach the session: %s", said)
	}
}

func TestOnlyClaudeCodeSessionsGetKamarOnTheirPATH(t *testing.T) {
	workerHome(t)
	exe, err := programPath()
	if err != nil {
		t.Fatal(err)
	}
	for agent, want := range map[string]string{"claude": filepath.Dir(exe), "codex": ""} {
		envFile := filepath.Join(t.TempDir(), "hook-0.sh")
		t.Setenv("CLAUDE_ENV_FILE", envFile)
		cmd := newRootCmd()
		cmd.SetArgs([]string{"hook", "session-start", "--agent", agent, "--brain", t.TempDir()})
		cmd.SetIn(strings.NewReader(`{"hook_event_name":"SessionStart","session_id":"s1","cwd":"/"}`))
		cmd.SetOut(io.Discard)
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		if line, _ := os.ReadFile(envFile); want == "" && len(line) > 0 || !strings.Contains(string(line), want) {
			t.Errorf("a session of %s has %q in its environment", agent, line)
		}
	}
}

func TestASessionAboveTheRepositoriesHearsOfEachAndToWorkInAWorktree(t *testing.T) {
	said := describeRepos("/code", []folderRepo{
		{Folder: "api", Info: remote.SessionRepo{Repo: "acme/api", Setup: "uv sync", Gates: []string{"test= pytest"},
			Secrets: map[string]string{"STRIPE_KEY": "sk_live_1"}}},
		{Folder: "kamar", Info: remote.SessionRepo{Repo: "me/kamar", Gates: []string{"go test ./..."}}},
	})
	exe, err := programPath()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`eval "$('` + exe + `' secrets env <folder>)"`, "- api: acme/api", "- kamar: me/kamar", "worktree add .claude/worktrees/", "api: a new worktree is readied with `uv sync`",
		"  - test: `pytest`", "  - `go test ./...`", "(api: STRIPE_KEY)", `secrets env <folder>`} {
		if !strings.Contains(said, want) {
			t.Errorf("the session hears %q, without %q", said, want)
		}
	}
	if strings.Contains(said, "sk_live") {
		t.Errorf("a secret's value reached the session: %s", said)
	}
	if describeRepos("/code", nil) != "" {
		t.Error("a folder without kamar's repositories says something")
	}
}
