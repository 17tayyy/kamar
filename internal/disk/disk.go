// Package disk looks at the room left on the disk kamar's data folder is on, says when it is little, and makes some by
// cleaning Go's build cache.
package disk

import (
	"fmt"
	"os"
	"strings"

	"github.com/17tayyy/kamar/internal/proc"
)

// Space is a disk's size and the room left on it for whoever runs kamar, in bytes: what a system keeps for root or
// over the user's quota is not in Free.
type Space struct {
	Total int64 `json:"total"`
	Free  int64 `json:"free"`
}

const gb = 1 << 30

// Every limit of room kamar goes by is here. Each is an amount or a share of the disk, whichever is less, so that it
// asks too much neither of a small disk nor of a huge one.
const (
	// Under these a disk has little room: Settings show it and kamar cleans Go's build cache.
	lowBytes   = 20 * gb
	lowPercent = 15
)

func (s Space) under(bytes, percent int64) bool { return s.Free < min(bytes, s.Total/100*percent) }

// Low says whether the disk has little room left.
func (s Space) Low() bool { return s.under(lowBytes, lowPercent) }

// Valid says whether s can be what a disk has.
func (s Space) Valid() bool { return s.Total > 0 && s.Free >= 0 && s.Free <= s.Total }

// Differs says whether now shows otherwise than was, which the apps show in whole GB: once it has little room, or once
// it moved by a GB, or 5% of a small disk, since the room left goes up and down around any figure all the time.
func Differs(was, now Space) bool {
	if was.Total/gb != now.Total/gb || now.Low() && !was.Low() {
		return true
	}
	moved := max(now.Free-was.Free, was.Free-now.Free)
	return moved >= min(gb, now.Total/20) && (now.Free/gb != was.Free/gb || now.Low() != was.Low())
}

// FileEnv names a file that stands for the disk, for trying kamar with another room than the computer's: its size and
// the room left, such as 147G 12G.
const FileEnv = "KAMAR_DISK"

// Of is the disk the folder dir is on.
func Of(dir string) (Space, error) {
	file := os.Getenv(FileEnv)
	if file == "" {
		return of(dir)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return Space{}, err
	}
	sizes := strings.Fields(string(data))
	if len(sizes) != 2 {
		return Space{}, fmt.Errorf("%s: give the size of the disk and the room left, such as 147G 12G", file)
	}
	var s Space
	if s.Total, err = proc.ParseSize(sizes[0]); err != nil {
		return Space{}, err
	}
	s.Free, err = proc.ParseSize(sizes[1])
	return s, err
}
