//go:build linux || darwin

package disk

import (
	"os"
	"strconv"
	"syscall"
)

func of(dir string) (Space, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return Space{}, &os.PathError{Op: "statfs", Path: dir, Err: err}
	}
	block := int64(st.Bsize)
	// Bavail, unlike Bfree, leaves out the blocks kept for root.
	return Space{Total: int64(st.Blocks) * block, Free: int64(st.Bavail) * block}, nil
}

// idOf tells the disk dir is on by the computer, since it started, and the device; empty when it cannot.
func idOf(dir string) string {
	var in syscall.Stat_t
	boot := bootOf()
	if boot == "" || syscall.Stat(dir, &in) != nil {
		return ""
	}
	return digest(boot, strconv.FormatUint(uint64(in.Dev), 10))
}

// Same says whether two folders are on the same disk.
func Same(a, b string) (bool, error) {
	var in [2]syscall.Stat_t
	for i, dir := range []string{a, b} {
		if err := syscall.Stat(dir, &in[i]); err != nil {
			return false, &os.PathError{Op: "stat", Path: dir, Err: err}
		}
	}
	return in[0].Dev == in[1].Dev, nil
}
