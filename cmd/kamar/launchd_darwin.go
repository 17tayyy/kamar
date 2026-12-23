//go:build darwin

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// workerService leaves kamar worker running as a service of this computer.
func workerService(_ context.Context, _ string) (string, error) { return keepWorkerRunning() }

// keepWorkerRunning has macOS run kamar worker at login and keep it running, through a launch agent of the user's,
// as the desktop app does on Windows: Remote Control lives in it.
func keepWorkerRunning() (string, error) {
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
	_ = exec.Command("launchctl", "bootout", domain+"/"+launchLabel).Run()
	if out, err := exec.Command("launchctl", "bootstrap", domain, path).CombinedOutput(); err != nil {
		return "", fmt.Errorf("launchctl bootstrap: %s", strings.TrimSpace(string(out)))
	}
	return "kamar worker runs now and at each login, kept by macOS (" + path + "; its log in " + log + ")", nil
}
