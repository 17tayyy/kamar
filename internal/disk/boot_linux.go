package disk

import (
	"os"
	"strings"
)

// bootOf tells this computer, since it started, from any other: also from a copy of it.
func bootOf() string {
	id, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(id))
}
