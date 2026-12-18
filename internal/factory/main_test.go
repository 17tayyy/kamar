package factory

import (
	"fmt"
	"os"
	"testing"
)

// TestMain runs the tests with a home folder of their own: each round looks for its session in the folders of Claude
// Code there, and those of whoever runs the tests are none of theirs.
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
