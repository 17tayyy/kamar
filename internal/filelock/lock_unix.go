//go:build unix

// Package filelock keeps two kamars on one computer, such as the server and a command, from writing a file at once.
package filelock

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// Share waits for a lock of the file or folder at path that others may share, and gives what lets it go.
func Share(path string) (func(), error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_SH); err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

// Unshared runs do with the file or folder at path locked for it alone, and says whether it did: not while somebody
// else has a lock of it. Where path takes no lock, nobody has one.
func Unshared(path string, do func()) bool {
	f, err := os.Open(path)
	if err != nil {
		do()
		return true
	}
	defer f.Close()
	if errors.Is(syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB), syscall.EWOULDBLOCK) {
		return false
	}
	do()
	return true
}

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
