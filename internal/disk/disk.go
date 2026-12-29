// Package disk looks at the room left on the disk kamar's data folder is on, says when it is little, and makes some by
// cleaning Go's build cache.
package disk

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/17tayyy/kamar/internal/proc"
)

// Space is a disk's size and the room left on it for whoever runs kamar, in bytes: what a system keeps for root or
// over the user's quota is not in Free.
type Space struct {
	Total int64 `json:"total"`
	Free  int64 `json:"free"`
	// ID tells the disk from any other, for two kamars on one computer to say they share it; empty when kamar cannot tell.
	ID string `json:"id,omitempty"`
	// Cleaning says kamar there makes room now, or is about to, so that what is left may be more in a while.
	Cleaning bool `json:"cleaning,omitempty"`
}

const gb = 1 << 30

// Every limit of room kamar goes by is here. Each is an amount or a share of the disk, whichever is less, so that it
// asks too much neither of a small disk nor of a huge one.
const (
	// Under these a disk has little room: Settings show it and kamar cleans Go's build cache.
	lowBytes   = 20 * gb
	lowPercent = 15
	// Under these it has no room for new work: the computer gets no tasks nor checks of pull requests.
	noneBytes   = 8 * gb
	nonePercent = 6
	// With these it gets them again: more than those, so that it does not stop and go on time and again.
	enoughBytes   = 12 * gb
	enoughPercent = 9
)

func (s Space) limit(bytes, percent int64) int64 { return min(bytes, s.Total/100*percent) }

func (s Space) under(bytes, percent int64) bool { return s.Free < s.limit(bytes, percent) }

// Low says whether the disk has little room left.
func (s Space) Low() bool { return s.under(lowBytes, lowPercent) }

// None says whether the disk has no room for new work.
func (s Space) None() bool { return s.under(noneBytes, nonePercent) }

// Enough is the room with which a disk that had none for new work has it again.
func (s Space) Enough() int64 { return s.limit(enoughBytes, enoughPercent) }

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
		s, err := of(dir)
		if err == nil {
			s.ID = idOf(dir)
		}
		return s, err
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
	if real, rerr := filepath.EvalSymlinks(file); rerr == nil {
		s.ID = digest("file", real)
	}
	return s, err
}

func digest(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:8])
}

// IsFull says whether err is that a disk had no room left.
func IsFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || err != nil && SaysFull(err.Error())
}

// SaysFull says whether what a program said is that a disk had no room left.
func SaysFull(text string) bool {
	text = strings.ToLower(text)
	for _, said := range []string{"no space left on device", "not enough space on the disk", "disk quota exceeded", "database or disk is full"} {
		if strings.Contains(text, said) {
			return true
		}
	}
	// Node gives the same code when the system lets it watch no more files, which has nothing to do with the disk.
	return strings.Contains(text, "enospc") && !strings.Contains(text, "file watchers")
}
