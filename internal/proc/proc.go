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

// AgentEnv is CleanEnv for an agent that may not be Claude Code, with CLAUDE_CONFIG_DIR: never what an account that is no
// subscription signs in with, which only Claude Code gets.
func AgentEnv() []string {
	env := CleanEnv()
	if v := os.Getenv("CLAUDE_CONFIG_DIR"); v != "" {
		env = append(env, "CLAUDE_CONFIG_DIR="+v)
	}
	return env
}

// ClaudeEnv is AgentEnv for a Claude Code kamar starts, so that it runs with the configuration and login kamar runs
// with, and the variables of its account when it is no subscription; gates and setups never get them.
func ClaudeEnv() []string { return append(AgentEnv(), accountEnv(ownClaudeDir())...) }

// ownClaudeDir is the folder of the configuration and login kamar runs with, empty when there is no home folder.
func ownClaudeDir() string {
	if v := os.Getenv("CLAUDE_CONFIG_DIR"); v != "" {
		return filepath.Clean(v)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude")
}

// ClaudeFolder is the folder of the configuration and login a Claude Code started with env runs with, as Fold gives
// it: CLAUDE_CONFIG_DIR's, or Claude Code's own ~/.claude without it.
func ClaudeFolder(env []string) string {
	dir := ""
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "CLAUDE_CONFIG_DIR="); ok {
			dir = v
		}
	}
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".claude")
	}
	return Fold(filepath.Clean(dir))
}

// Fold is dir as ~/… when it is in the home folder, as kamar names the folders of Claude Code's configuration.
func Fold(dir string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return dir
	}
	if rel, err := filepath.Rel(home, dir); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
		return "~/" + filepath.ToSlash(rel)
	}
	return dir
}

// ClaudeEnvIn is ClaudeEnv with the configuration and login in dir instead of those kamar runs with, when dir is set.
func ClaudeEnvIn(dir string) []string {
	if dir == "" {
		return ClaudeEnv()
	}
	return append(WithClaudeConfig(CleanEnv(), dir), accountEnv(dir)...)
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
