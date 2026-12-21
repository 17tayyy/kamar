//go:build unix

// Package filelock keeps two kamars on one computer, such as the server and a command, from writing a file at once.
package filelock

import (
	"os"
	"path/filepath"
	"syscall"
)

// Lock waits for the lock of the file at path, which it makes, and gives what lets it go.
func Lock(path string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, nil
}
