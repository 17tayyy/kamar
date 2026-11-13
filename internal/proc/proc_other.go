//go:build !unix

package proc

import "os/exec"

func OwnGroup(*exec.Cmd) {}

func Terminate(cmd *exec.Cmd) { _ = cmd.Process.Kill() }

func Kill(cmd *exec.Cmd) { _ = cmd.Process.Kill() }
