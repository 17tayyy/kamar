//go:build unix

package main

import "syscall"

func interruptGroup(pid int) { _ = syscall.Kill(-pid, syscall.SIGINT) }

func killGroup(pid int) { _ = syscall.Kill(-pid, syscall.SIGKILL) }

// alive says whether a process runs.
func alive(pid int) bool { return pid > 0 && syscall.Kill(pid, 0) == nil }
