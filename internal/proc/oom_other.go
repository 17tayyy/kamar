//go:build !linux

package proc

import "os/exec"

func adjustOOM(int) {}

func scoreFirst(*exec.Cmd) {}
