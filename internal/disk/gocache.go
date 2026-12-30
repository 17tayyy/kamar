package disk

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// ErrNotGoCache says that a folder is not a build cache of Go, or is a link to one: nothing in it is touched.
var ErrNotGoCache = errors.New("not a build cache of Go")

// Go writes this in the README of its build cache.
const goCacheReadme = "This directory holds cached build artifacts from the Go build system."

// A piece of the cache is an action or an output, by its hash, in the folder of the first two letters of it. An output
// that is a program is a folder with the program inside.
var goCachePiece = regexp.MustCompile(`^[0-9a-f]{64}-[ad]$`)

// Cleaned is what a cleaning removed; Failed are the pieces it could not remove, the first because of Err.
type Cleaned struct {
	Pieces int
	Bytes  int64
	Failed int
	Err    error
}

// CleanGoCache removes from Go's build cache at dir the pieces last used before before, as their dates say, which Go
// brings up to date as it uses them. It touches nothing else there, and builds and other cleanings may go on meanwhile.
func CleanGoCache(ctx context.Context, dir string, before time.Time) (Cleaned, error) {
	var did Cleaned
	if !filepath.IsAbs(dir) {
		return did, ErrNotGoCache
	}
	// With a slash at its end, Lstat would follow a link.
	dir = filepath.Clean(dir)
	info, err := os.Lstat(dir)
	if err != nil {
		return did, err
	}
	if !info.IsDir() {
		return did, ErrNotGoCache
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return did, err
	}
	defer root.Close()
	if opened, err := root.Stat("."); err != nil || !os.SameFile(info, opened) {
		return did, ErrNotGoCache
	}
	if readme, err := root.ReadFile("README"); err != nil || !strings.HasPrefix(string(readme), goCacheReadme) {
		return did, ErrNotGoCache
	}
	for i := range 256 {
		folder := fmt.Sprintf("%02x", i)
		if info, err := root.Lstat(folder); err != nil || !info.IsDir() {
			continue
		}
		for _, name := range namesIn(root, folder) {
			if err := ctx.Err(); err != nil {
				return did, err
			}
			if goCachePiece.MatchString(name) && strings.HasPrefix(name, folder) {
				did.remove(root, path.Join(folder, name), before)
			}
		}
	}
	return did, nil
}

func namesIn(root *os.Root, folder string) []string {
	f, err := root.Open(folder)
	if err != nil {
		return nil
	}
	defer f.Close()
	names, _ := f.Readdirnames(-1)
	return names
}

func (did *Cleaned) remove(root *os.Root, piece string, before time.Time) {
	info, err := root.Lstat(piece)
	if err != nil || !info.ModTime().Before(before) {
		return
	}
	size := info.Size()
	switch {
	case info.IsDir():
		size = 0
		_ = fs.WalkDir(root.FS(), piece, func(_ string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if info, err := d.Info(); err == nil {
				size += info.Size()
			}
			return nil
		})
		err = root.RemoveAll(piece)
	case info.Mode().IsRegular():
		err = root.Remove(piece)
	default:
		return
	}
	switch {
	case err == nil:
		did.Pieces++
		did.Bytes += size
	case !errors.Is(err, fs.ErrNotExist):
		// Another cleaning may have removed it first; Windows also keeps a program that runs.
		if did.Failed++; did.Err == nil {
			did.Err = err
		}
	}
}
