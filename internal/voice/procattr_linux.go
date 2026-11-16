package voice

import "syscall"

// procAttr puts the transcriber in a process group of its own, to stop it whole, and stops it with kamar if kamar
// dies without stopping it.
func procAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGTERM}
}
