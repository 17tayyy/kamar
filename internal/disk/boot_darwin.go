package disk

import "syscall"

// bootOf tells this computer, since it started, from any other.
func bootOf() string {
	id, err := syscall.Sysctl("kern.bootsessionuuid")
	if err != nil {
		return ""
	}
	return id
}
