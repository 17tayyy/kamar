//go:build unix

package proc

import (
	"os/exec"
	"syscall"
)

// OwnGroup starts the process in a group of its own, so stopping it also stops what it started, such as a command
// the agent runs.
func OwnGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func Terminate(cmd *exec.Cmd) { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }

func Kill(cmd *exec.Cmd) { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
