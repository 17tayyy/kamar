package proc

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCleanEnvKeepsOnlyWhatAgentsNeed(t *testing.T) {
	t.Setenv("HOME", "/home/someone")
	t.Setenv("PATH", "/usr/bin")
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("CLAUDE_CONFIG_DIR", "/home/someone/.claude-agents")
	env := CleanEnv()
	for _, want := range []string{"HOME=/home/someone", "PATH=/usr/bin"} {
		if !slices.Contains(env, want) {
			t.Errorf("CleanEnv() = %q, want %q in it", env, want)
		}
	}
	if slices.Contains(env, "CLAUDECODE=1") || slices.Contains(env, "CLAUDE_CONFIG_DIR=/home/someone/.claude-agents") {
		t.Errorf("CleanEnv() = %q, carries CLAUDECODE or CLAUDE_CONFIG_DIR", env)
	}
	claude := ClaudeEnv()
	if !slices.Contains(claude, "HOME=/home/someone") || !slices.Contains(claude, "CLAUDE_CONFIG_DIR=/home/someone/.claude-agents") ||
		slices.Contains(claude, "CLAUDECODE=1") {
		t.Errorf("ClaudeEnv() = %q", claude)
	}
}

func TestAlive(t *testing.T) {
	if !Alive(os.Getpid()) {
		t.Error("this process is not alive")
	}
	if Alive(0) || Alive(-1) {
		t.Error("no process has pid 0 or -1")
	}
}

func TestWithoutClaudeAccountKeepsAllButWhatChangesClaudeCodesAccount(t *testing.T) {
	env := []string{"ANTHROPIC_API_KEY=a", "ANTHROPIC_BASE_URL=b", "CLAUDE_CODE_USE_BEDROCK=1", "CLAUDE_CODE_USE_VERTEX=1",
		"CLAUDE_CODE_OAUTH_TOKEN=t", "CLAUDE_CONFIG_DIR=/x", "AWS_BEARER_TOKEN_BEDROCK=b", "CLOUD_ML_REGION=r", "VERTEX_REGION_CLAUDE_4_0_OPUS=r",
		"TRIAL_ANTHROPIC_API_KEY=k", "AWS_ACCESS_KEY_ID=i", "CLAUDE=1", "PATH=/usr/bin", "BROKEN"}
	want := []string{"TRIAL_ANTHROPIC_API_KEY=k", "AWS_ACCESS_KEY_ID=i", "CLAUDE=1", "PATH=/usr/bin", "BROKEN"}
	if got := WithoutClaudeAccount(env); !slices.Equal(got, want) {
		t.Errorf("WithoutClaudeAccount() = %q, want %q", got, want)
	}
}

func TestClaudeEnvNeverCarriesKamarsOwnAccountVariables(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "sk")
	t.Setenv("CLAUDE_CODE_USE_BEDROCK", "1")
	for _, kv := range ClaudeEnv() {
		if name, _, _ := strings.Cut(kv, "="); ClaudeAccountVar(name) && name != "CLAUDE_CONFIG_DIR" {
			t.Errorf("ClaudeEnv() carries %s", kv)
		}
	}
}

func TestAnotherAccountsFolderIsTheUsersOnlyWithAllASessionLoadsOfTheirs(t *testing.T) {
	names := []string{"settings.json", "CLAUDE.md", "rules", "agents", "commands", "output-styles", "skills", "plugins"}
	for _, missing := range append([]string{""}, names...) {
		own, dir := t.TempDir(), t.TempDir()
		for _, name := range names {
			if err := os.WriteFile(filepath.Join(own, name), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if name == missing {
				continue
			}
			if err := os.Symlink(filepath.Join(own, name), filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
		}
		if got := SharesClaudeConfig(dir, own); got != (missing == "") {
			t.Errorf("without a link to %q the folder has what the user's sessions load: %v", missing, got)
		}
	}
}
