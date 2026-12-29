package disk

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

func of(dir string) (Space, error) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return Space{}, err
	}
	// The first is the room for whoever asks, within their quota; the third, all that is free.
	var free, total, all uint64
	if err := windows.GetDiskFreeSpaceEx(p, &free, &total, &all); err != nil {
		return Space{}, &os.PathError{Op: "GetDiskFreeSpaceEx", Path: dir, Err: err}
	}
	return Space{Total: int64(total), Free: int64(free)}, nil
}

// volumeOf is where the volume dir is on is mounted.
func volumeOf(dir string) (string, error) {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	p, err := windows.UTF16PtrFromString(real)
	if err != nil {
		return "", err
	}
	volume := make([]uint16, windows.MAX_LONG_PATH)
	if err := windows.GetVolumePathName(p, &volume[0], uint32(len(volume))); err != nil {
		return "", &os.PathError{Op: "GetVolumePathName", Path: dir, Err: err}
	}
	return windows.UTF16ToString(volume), nil
}

// idOf tells the disk dir is on by the computer's name and the volume; empty when it cannot.
func idOf(dir string) string {
	name, err := os.Hostname()
	if err != nil {
		return ""
	}
	volume, err := volumeOf(dir)
	if err != nil {
		return ""
	}
	return digest(name, strings.ToLower(volume))
}

// Same says whether two folders are on the same disk.
func Same(a, b string) (bool, error) {
	var in [2]string
	for i, dir := range []string{a, b} {
		volume, err := volumeOf(dir)
		if err != nil {
			return false, err
		}
		in[i] = volume
	}
	return strings.EqualFold(in[0], in[1]), nil
}
