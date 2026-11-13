//go:build !unix

package proc

import "os/exec"

func OwnGroup(*exec.Cmd) {}

func Terminate(cmd *exec.Cmd) { _ = cmd.Process.Kill() }

func Kill(cmd *exec.Cmd) { _ = cmd.Process.Kill() }

// Alive reports whether a process with pid may run on this machine; without a way to ask, any pid may.
func Alive(pid int) bool { return pid > 0 }
