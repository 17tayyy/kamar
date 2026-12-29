package main

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
)

// keepWorkerRunning has macOS run kamar worker at login and keep it running, as the desktop app does on Windows: Remote
// Control lives in it. Elsewhere the desktop app or a service of the system's does.
func keepWorkerRunning(ctx context.Context) (string, error) {
	if serviceOS != "darwin" {
		return "", nil
	}
	return launchdService(ctx)
}

// launchTarget is where launchd runs the launch agent of the user's, and the file that says it.
func launchTarget() (domain, path string, err error) {
	home, err := os.UserHomeDir()
	return "gui/" + strconv.Itoa(os.Getuid()), filepath.Join(home, "Library", "LaunchAgents", launchLabel+".plist"), err
}

// launchdService writes the launch agent of kamar worker and has macOS run it now and at each login.
func launchdService(ctx context.Context) (string, error) {
	exe, err := programPath()
	if err != nil {
		return "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	domain, path, err := launchTarget()
	if err != nil {
		return "", err
	}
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
	if err := launchAgain(ctx, domain, path); err != nil {
		return "", err
	}
	return "kamar worker runs now and at each login, kept by macOS (" + path + "; its log in " + log + ")", nil
}

// stopLaunchAgent has launchd stop the kamar worker it runs and start it no more, and gives what has it run it again. A
// signal is not enough: launchd starts at once one that ran for longer than its ThrottleInterval. It does nothing, and
// says so, when launchd has none or there is no file to bring it back from.
func stopLaunchAgent(ctx context.Context) (back func() error, stopped bool) {
	domain, path, err := launchTarget()
	if err != nil {
		return nil, false
	}
	if _, err := os.Stat(path); err != nil {
		return nil, false
	}
	if _, err := output(ctx, "launchctl", "print", domain+"/"+launchLabel); err != nil {
		return nil, false
	}
	_ = launchOut(ctx, domain+"/"+launchLabel)
	return func() error { return launchAgain(context.WithoutCancel(ctx), domain, path) }, true
}
