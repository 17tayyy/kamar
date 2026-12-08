// Package proc starts the processes kamar runs for its agents and gates, and stops them with all they started.
package proc

import "os"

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
