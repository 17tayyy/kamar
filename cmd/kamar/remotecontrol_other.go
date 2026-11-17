//go:build !unix

package main

import (
	"os"
	"syscall"
)

func groupAttr() *syscall.SysProcAttr { return nil }

func interruptGroup(pid int) {
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
}

func killGroup(pid int) { interruptGroup(pid) }

func alive(pid int) bool { return false }
