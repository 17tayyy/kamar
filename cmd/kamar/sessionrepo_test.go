package main

import (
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
