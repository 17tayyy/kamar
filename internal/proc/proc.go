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
