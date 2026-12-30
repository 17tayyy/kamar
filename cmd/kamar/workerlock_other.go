//go:build !unix

package main

import "errors"

func lockWorker() (func(), bool, error) {
	return nil, false, errors.New("kamar worker keeps to one at once only on Linux and macOS")
}

func workerLocked() bool { return false }
