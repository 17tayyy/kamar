//go:build !windows

package main

import "errors"

// Elsewhere than on Windows the app does not run kamar worker yet.

type worker struct{}

func (w *worker) start()                {}
func (w *worker) stop()                 {}
func (w *worker) state() (bool, string) { return false, "running tasks here is for Windows" }
func workerReady() string               { return "running tasks here is for Windows" }
func writeWorkerConfig(string, string, string, int, string, string) error {
	return errors.New("running tasks here is for Windows")
}
func installKamar(string, string, string, string) error {
	return errors.New("running tasks here is for Windows")
}
func openStrange(string) error { return errors.New("opening Strange in a terminal is for Windows") }
