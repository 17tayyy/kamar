//go:build unix && !linux

package main

import "syscall"

// groupAttr starts a program in a process group of its own, which interruptGroup and killGroup then reach whole.
func groupAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setpgid: true} }
