//go:build unix

package main

import (
	"os"
	"syscall"
)

// runInPlace runs a program in this one's stead, with the same terminal and environment.
func runInPlace(path string, args []string) error {
	return syscall.Exec(path, append([]string{path}, args...), os.Environ())
}
