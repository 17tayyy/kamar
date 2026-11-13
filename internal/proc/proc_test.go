package proc

import (
	"slices"
	"testing"
)

func TestCleanEnvKeepsOnlyWhatAgentsNeed(t *testing.T) {
	t.Setenv("HOME", "/home/someone")
	t.Setenv("PATH", "/usr/bin")
	t.Setenv("CLAUDECODE", "1")
	env := CleanEnv()
	for _, want := range []string{"HOME=/home/someone", "PATH=/usr/bin"} {
		if !slices.Contains(env, want) {
			t.Errorf("CleanEnv() = %q, want %q in it", env, want)
		}
	}
	if slices.Contains(env, "CLAUDECODE=1") {
		t.Errorf("CleanEnv() = %q, carries CLAUDECODE", env)
	}
}
