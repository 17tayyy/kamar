//go:build unix

package main

import (
	"os"
	"syscall"
)

// execArgs runs the kamar at exe in this one's stead, with args, the first of which is its name, and this one's
// environment.
func execArgs(exe string, args []string) error {
	return syscall.Exec(exe, args, os.Environ())
}
