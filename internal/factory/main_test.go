package factory

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/17tayyy/kamar/internal/exetest"
)

// TestMain runs the tests with a home folder of their own: each round looks for its session in the folders of Claude
// Code there, and those of whoever runs the tests are none of theirs.
//
// They have a docker of their own too, with no project: each round and each review asks Docker for what it left running,
// and that of the computer has the projects of its user and takes longer to answer than the rest of a small test.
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
	bin := filepath.Join(home, "bin")
	if err := errors.Join(os.Mkdir(bin, 0o755), exetest.File(filepath.Join(bin, "docker"),
		"#!/bin/sh\ncase \"$1 $2\" in \"compose ls\") echo '[]' ;; \"volume ls\"|\"network ls\") ;; *) exit 1 ;; esac\n")); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}
