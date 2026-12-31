//go:build unix

package config

import (
	"os"
	"path/filepath"
	"syscall"
)

// Lock waits for the file at path to be free of any other kamar on this computer, and holds it until it is let go.
func Lock(path string) (func(), error) { return lock(path, syscall.LOCK_EX) }

// Share is Lock for those who may hold the file at once, which keeps it from Lock and TryLock alone.
func Share(path string) (func(), error) { return lock(path, syscall.LOCK_SH) }

// TryLock is Lock that fails when somebody holds the file, this kamar too. A kamar that ends, however it does, holds
// none.
func TryLock(path string) (func(), error) { return lock(path, syscall.LOCK_EX|syscall.LOCK_NB) }

func lock(path string, how int) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), how); err != nil {
		f.Close()
		return nil, &os.PathError{Op: "lock", Path: path, Err: err}
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, nil
}
