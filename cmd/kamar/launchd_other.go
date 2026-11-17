//go:build !darwin

package main

// keepWorkerRunning is for macOS: elsewhere the desktop app or a service of the system's keeps kamar worker running.
func keepWorkerRunning() (string, error) { return "", nil }
