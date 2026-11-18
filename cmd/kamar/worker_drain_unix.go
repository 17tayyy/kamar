//go:build unix

package main

import (
	"os"
	"os/signal"
	"syscall"
)

// drainSignal closes once kamar worker drain asks this process, with SIGUSR1, to stop once its tasks end.
func drainSignal() <-chan struct{} {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGUSR1)
	drain := make(chan struct{})
	go func() {
		<-sig
		close(drain)
	}()
	return drain
}

func askToDrain(pid int) error {
	err := syscall.Kill(pid, syscall.SIGUSR1)
	if err == syscall.ESRCH {
		return os.ErrProcessDone
	}
	return err
}
