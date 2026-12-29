//go:build !darwin

package main

import (
	"context"
	"errors"
	"runtime"
)

// keepWorkerRunning is for macOS: elsewhere the desktop app or a service of the system's keeps kamar worker running.
func keepWorkerRunning(context.Context) (string, error) { return "", nil }

// workerService leaves kamar worker running as a service of this computer, of its user's systemd on Linux and WSL.
func workerService(ctx context.Context, exe string) (string, error) {
	if runtime.GOOS != "linux" {
		return "", errors.New("kamar makes a service of it on Linux and macOS")
	}
	return systemdService(ctx, exe)
}
