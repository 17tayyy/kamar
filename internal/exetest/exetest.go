// Package exetest writes the programs that tests run, such as a scripted claude.
package exetest

import (
	"os"
	"syscall"
	"testing"
)

// Write writes at path a program that can run at once.
func Write[T string | []byte](t testing.TB, path string, program T) {
	t.Helper()
	if err := File(path, program); err != nil {
		t.Fatal(err)
	}
}

// File is Write where there is no test, as in TestMain. No process starts while the file is open: one that another test
// starts then would hold it open for writing for a moment, and running it fails with "text file busy".
func File[T string | []byte](path string, program T) error {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	return os.WriteFile(path, []byte(program), 0o755)
}
