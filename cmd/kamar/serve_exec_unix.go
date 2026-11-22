//go:build unix

package main

import (
	"os"
	"syscall"
)

// execSelf runs the kamar at exe in this one's stead, with the same arguments and environment.
func execSelf(exe string) error {
	return syscall.Exec(exe, os.Args, os.Environ())
}
