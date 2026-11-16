//go:build !windows

package main

import "errors"

// Elsewhere than on Windows the app does not install or update itself yet: it runs from where it is.

func ensureInstalled() (bool, error) { return false, nil }
func uninstall() error               { return errors.New("uninstalling is for Windows") }
func autostartSet() bool             { return false }
func setAutostart(bool) error        { return errors.New("starting with the system is for Windows") }
func applyUpdate(path string, background bool) error {
	return errors.New("updating itself is for Windows")
}
