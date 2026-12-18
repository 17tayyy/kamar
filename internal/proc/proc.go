// Package proc starts the processes kamar runs for its agents and gates, and stops them with all they started.
package proc

import (
	"os"
	"path/filepath"
	"strings"
)

// CleanEnv is the little of kamar's environment a process it starts for an agent gets, so the variables of the
// session that started kamar, such as Claude Code's own, never reach it.
func CleanEnv() []string {
	var env []string
	for _, k := range []string{"HOME", "PATH", "LANG", "TMPDIR", "USER"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// ClaudeEnv is CleanEnv for a Claude Code kamar starts, with CLAUDE_CONFIG_DIR, so that it runs with the configuration
// and login kamar runs with; gates and setups never get it. When the user can choose the account the agents run with,
// its variables go here, after what WithoutClaudeAccount takes from a run's environment.
func ClaudeEnv() []string {
	env := CleanEnv()
	if v := os.Getenv("CLAUDE_CONFIG_DIR"); v != "" {
		env = append(env, "CLAUDE_CONFIG_DIR="+v)
	}
	return env
}

// ClaudeEnvIn is ClaudeEnv with the configuration and login in dir instead of those kamar runs with, when dir is set.
func ClaudeEnvIn(dir string) []string {
	if dir == "" {
		return ClaudeEnv()
	}
	return WithClaudeConfig(CleanEnv(), dir)
}

// WithClaudeConfig is env for a Claude Code that uses the configuration and login in dir. Claude Code's own folder,
// ~/.claude, goes without the variable: with it, Claude Code would look for ~/.claude.json inside the folder.
func WithClaudeConfig(env []string, dir string) []string {
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if !strings.HasPrefix(kv, "CLAUDE_CONFIG_DIR=") {
			out = append(out, kv)
		}
	}
	if OwnClaudeConfig(dir) {
		return out
	}
	return append(out, "CLAUDE_CONFIG_DIR="+dir)
}

// OwnClaudeConfig says whether dir is the folder Claude Code uses when nobody names another.
func OwnClaudeConfig(dir string) bool {
	home, err := os.UserHomeDir()
	return err == nil && filepath.Clean(dir) == filepath.Join(home, ".claude")
}
