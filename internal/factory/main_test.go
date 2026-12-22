package factory

import (
	"fmt"
	"os"
	"testing"
)

// TestMain runs the tests with a home folder of their own: each round looks for its session in the folders of Claude
// Code there, and those of whoever runs the tests are none of theirs.
//
// The tests that run a task for many rounds are parallel: each has its own repository, data and agent, and one after
// another they take most of the ten minutes go test gives a package. Those that set the environment, look at the turn to
// try a change, at the clock or at processes are not.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "factory-home-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv("HOME", home)
	os.Unsetenv("CLAUDE_CONFIG_DIR")
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}
