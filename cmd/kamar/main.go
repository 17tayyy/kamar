// Command kamar runs coding agents on issues and keeps what they learn.
package main

import (
	"fmt"
	"io"
	"os"
)

var release = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, out, errOut io.Writer) int {
	switch {
	case len(args) == 1 && (args[0] == "version" || args[0] == "--version"):
		fmt.Fprintln(out, "kamar", release)
		return 0
	default:
		fmt.Fprintln(errOut, "usage: kamar version")
		return 2
	}
}
