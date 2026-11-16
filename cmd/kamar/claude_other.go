//go:build !unix

package main

import (
	"os"
	"os/exec"
)

// runInPlace runs a program with this one's terminal and environment, and waits for it.
func runInPlace(path string, args []string) error {
	cmd := exec.Command(path, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}
