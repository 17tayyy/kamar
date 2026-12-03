package proc

import (
	"os"
	"slices"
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
