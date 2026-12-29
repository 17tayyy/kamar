package main

import (
	"os"
	"path/filepath"
	"strings"
)

// programFile is where kamar writes where it is on this computer, for its plugin for Claude Code and its desktop app to
// run it: plugin/hooks/kamar.sh reads it.
func programFile() (string, error) {
	dir, err := brainStateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "program"), nil
}

// rememberProgram writes where this kamar is in programFile. One that a task runs is not the user's, and says nothing.
func rememberProgram() error {
	if forTask() {
		return nil
	}
	exe, err := programPath()
	if err != nil {
		return err
	}
	path, err := programFile()
	if err != nil {
		return err
	}
	if old, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(old)) == exe {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".new"
	if err := os.WriteFile(tmp, []byte(exe+"\n"), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// programPath is where this kamar is, through any link.
func programPath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}
