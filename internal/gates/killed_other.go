//go:build !unix

package gates

import "os/exec"

func signaled(*exec.ExitError) bool { return false }
