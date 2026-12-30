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

// ClaudeConfigIn is the folder of the configuration and login a Claude Code started with env runs with:
// CLAUDE_CONFIG_DIR's, or Claude Code's own ~/.claude without it.
func ClaudeConfigIn(env []string) string {
	dir := ""
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "CLAUDE_CONFIG_DIR="); ok {
			dir = v
		}
	}
	return configFolder(dir)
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

// userClaudeEnv keeps the CLAUDE_CONFIG_DIR kamar started with, as its tasks may run with another account, also for the
// kamar that takes over from this one as it updates itself.
const userClaudeEnv = "KAMAR_USER_CLAUDE_CONFIG_DIR"

// KeepUserClaudeConfig keeps which folder of Claude Code's configuration is the user's own, as kamar starts and before it
// moves its tasks to any other: the one it starts with, unless the kamar it takes over from said it already.
func KeepUserClaudeConfig() error { return TellUserClaudeConfig(os.Getenv("CLAUDE_CONFIG_DIR")) }

// TellUserClaudeConfig has dir be the user's own folder, for this kamar and those it starts, unless the one before said
// which it is.
func TellUserClaudeConfig(dir string) error {
	if _, told := os.LookupEnv(userClaudeEnv); told {
		return nil
	}
	return os.Setenv(userClaudeEnv, dir)
}

// UseClaudeConfig has every Claude Code kamar starts from now on run with the configuration and login in dir, and keeps
// which folder is the user's own.
func UseClaudeConfig(dir string) error {
	if err := KeepUserClaudeConfig(); err != nil {
		return err
	}
	if OwnClaudeConfig(dir) {
		return os.Unsetenv("CLAUDE_CONFIG_DIR")
	}
	return os.Setenv("CLAUDE_CONFIG_DIR", dir)
}

// TookOverClaudeConfig is KeepUserClaudeConfig for a kamar that was just updated, told the folders its settings name for
// its tasks. One from before userClaudeEnv leaves the next only the folder its tasks had moved to, as if it were the
// user's: theirs is then ~/.claude, when Claude Code has been used there. A kamar that starts anew must not guess so: the
// folder it starts with is the user's, though its tasks have the same.
func TookOverClaudeConfig(named ...string) error {
	started := os.Getenv("CLAUDE_CONFIG_DIR")
	if _, told := os.LookupEnv(userClaudeEnv); told || started == "" {
		return KeepUserClaudeConfig()
	}
	if _, err := os.Stat(ClaudeJSON(configFolder(""))); err != nil {
		return KeepUserClaudeConfig()
	}
	for _, dir := range named {
		if dir != "" && filepath.Clean(dir) == filepath.Clean(started) {
			return os.Setenv(userClaudeEnv, "")
		}
	}
	return KeepUserClaudeConfig()
}

// UserClaudeConfig is the folder of Claude Code's configuration the user's own sessions have on this computer, whatever
// account kamar's tasks run with: the one kamar started with, or ~/.claude.
func UserClaudeConfig() string {
	dir, moved := os.LookupEnv(userClaudeEnv)
	if !moved {
		dir = os.Getenv("CLAUDE_CONFIG_DIR")
	}
	return configFolder(dir)
}

// TasksClaudeConfig is the folder of Claude Code's configuration kamar's tasks run with now.
func TasksClaudeConfig() string { return configFolder(os.Getenv("CLAUDE_CONFIG_DIR")) }

func configFolder(dir string) string {
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".claude")
	}
	return filepath.Clean(dir)
}

// ClaudeJSON is the file where a Claude Code with its configuration in dir keeps, among others, its MCP servers.
func ClaudeJSON(dir string) string {
	if OwnClaudeConfig(dir) {
		return filepath.Join(filepath.Dir(filepath.Clean(dir)), ".claude.json")
	}
	return filepath.Join(dir, ".claude.json")
}

// shared is what a session loads of the user from the folder of Claude Code's configuration.
var shared = []string{"settings.json", "CLAUDE.md", "rules", "agents", "commands", "output-styles", "skills", "plugins"}

// SharesClaudeConfig says whether a run with its configuration in dir loads of the user what one in own does: it is the
// same folder, or links to what own has.
func SharesClaudeConfig(dir, own string) bool {
	if filepath.Clean(dir) == filepath.Clean(own) {
		return true
	}
	for _, name := range shared {
		want, err := filepath.EvalSymlinks(filepath.Join(own, name))
		if err != nil {
			continue
		}
		if got, err := filepath.EvalSymlinks(filepath.Join(dir, name)); err != nil || got != want {
			return false
		}
	}
	return true
}

// OwnClaudeConfig says whether dir is the folder Claude Code uses when nobody names another.
func OwnClaudeConfig(dir string) bool {
	home, err := os.UserHomeDir()
	return err == nil && filepath.Clean(dir) == filepath.Join(home, ".claude")
}
