//go:build !windows

package main

import "os"

func languages() []string { return []string{os.Getenv("LANG")} }
