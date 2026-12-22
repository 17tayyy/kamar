//go:build !unix

package main

import "errors"

func execArgs(string, []string) error {
	return errors.New("kamar updates itself only on Linux and macOS")
}
