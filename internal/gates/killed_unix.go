//go:build unix

package gates

import (
	"os/exec"
	"syscall"
)

// signaled says the process, or the shell that ran it, ended by a signal: the kernel's SIGKILL when it goes over a
// memory limit, or systemd's SIGTERM to what is left of its scope then.
func signaled(exit *exec.ExitError) bool {
	ws, ok := exit.Sys().(syscall.WaitStatus)
	if !ok {
		return false
	}
	return ws.Signaled() || (ws.Exited() && ws.ExitStatus() > 128)
}
