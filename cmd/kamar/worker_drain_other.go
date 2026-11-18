//go:build !unix

package main

import "errors"

func drainSignal() <-chan struct{} { return nil }

func askToDrain(int) error {
	return errors.New("kamar worker stops once its tasks end only on Linux and macOS")
}
