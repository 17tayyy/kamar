//go:build linux

package main

import "syscall"

// groupAttr starts a program in a process group of its own, which interruptGroup and killGroup then reach whole, the
// sessions it spawned included; and it gets Ctrl-C if kamar dies first, as when the desktop app restarts it.
func groupAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGINT}
}
