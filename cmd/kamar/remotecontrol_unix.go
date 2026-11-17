//go:build unix

package main

import "syscall"

// groupAttr starts a program in a process group of its own, which interruptGroup and killGroup then reach whole, the
// sessions it spawned included.
func groupAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setpgid: true} }

func interruptGroup(pid int) { _ = syscall.Kill(-pid, syscall.SIGINT) }

func killGroup(pid int) { _ = syscall.Kill(-pid, syscall.SIGKILL) }
