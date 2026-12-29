//go:build darwin

package main

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
)

// workerService leaves kamar worker running as a service of this computer.
func workerService(ctx context.Context, _ string) (string, error) { return keepWorkerRunning(ctx) }

// keepWorkerRunning has macOS run kamar worker at login and keep it running, through a launch agent of the user's,
// as the desktop app does on Windows: Remote Control lives in it.
func keepWorkerRunning(ctx context.Context) (string, error) {
	exe, err := programPath()
	if err != nil {
		return "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	path := filepath.Join(home, "Library", "LaunchAgents", launchLabel+".plist")
	errs := filepath.Join(home, "Library", "Logs", "kamar-worker.log")
	log, err := workerLogFile()
	if err != nil {
		return "", err
	}
	plist := launchAgent(exe, append(serviceEnv(exe, home), [2]string{"HOME", home}), errs)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(plist), 0o644); err != nil {
		return "", err
	}
	domain := "gui/" + strconv.Itoa(os.Getuid())
	if err := launchAgain(ctx, domain, path); err != nil {
		return "", err
	}
	return "kamar worker runs now and at each login, kept by macOS (" + path + "; its log in " + log + ")", nil
}
