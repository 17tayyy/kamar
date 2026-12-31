package factory

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/17tayyy/kamar/internal/config"
)

// tempRule tells the agents where what they write for a while goes.
const tempRule = "Put temporary files in $TMPDIR, never in /tmp: kamar gives this task that folder, and deletes it each time the task stops."

// tempLock ends the name of the file beside a temporary folder that says it is one of kamar's. Whoever runs with the
// folder holds it, and the system lets it go as that kamar ends, however it does.
const tempLock = ".lock"

// lockTemps gives where the temporary folders of f are, with nobody else making nor deleting one until it is let go.
func (f Factory) lockTemps() (string, func(), error) {
	data, err := filepath.Abs(f.Data)
	if err != nil {
		return "", nil, err
	}
	free, err := config.Lock(filepath.Join(data, "tmp"+tempLock))
	return filepath.Join(data, "tmp"), free, err
}

// withTemp is f with a temporary folder for the agents, setups and gates it runs as id, and what deletes it once they
// ended. It is on the disk of kamar's data, as /tmp may be memory, which counts as that of the task's processes. Its path
// is short, since programs make sockets there, whose own holds some 100 characters, and the same each time the task
// runs, as Claude Code names it in the session.
func (f Factory) withTemp(id string) (Factory, func(context.Context), error) {
	if f.Data == "" {
		return f, func(context.Context) {}, nil
	}
	temps, free, err := f.lockTemps()
	if err != nil {
		return f, nil, err
	}
	defer free()
	dir := filepath.Join(temps, id)
	if err := makeTemp(dir); err != nil {
		return f, nil, err
	}
	release, err := config.Share(dir + tempLock)
	if err != nil {
		return f, nil, err
	}
	f.temp = dir
	// Claude Code keeps its own in /tmp on some systems, whatever TMPDIR says.
	f.Env = append(slices.Clone(f.Env), "TMPDIR="+dir, "CLAUDE_CODE_TMPDIR="+dir)
	return f, func(ctx context.Context) {
		if ctx.Err() == nil || errors.Is(context.Cause(ctx), ErrPaused) {
			// As in the worktree: what a cut left is stopped as the task goes on.
			stopProcessesIn(dir, false)
		}
		release()
		// What cannot be deleted now is tried again as another task ends and as kamar starts, which says why.
		_ = f.SweepTemp()
	}, nil
}

// keepTemp makes the temporary folder again if what ran before deleted it, for the next to have it.
func (f Factory) keepTemp() {
	if f.temp != "" {
		_ = makeTemp(f.temp)
	}
}

// makeTemp makes the temporary folder at dir, or takes the one a run that was cut left there.
func makeTemp(dir string) error {
	if info, err := os.Lstat(dir); err == nil && !info.IsDir() {
		// A link that took its place leads somewhere else.
		if err := os.Remove(dir); err != nil {
			return err
		}
	}
	return os.MkdirAll(dir, 0o700)
}

// SweepTemp deletes the temporary folders nothing runs with any more: those of a kamar that was stopped or killed, and
// those a process that a task left running still used as the task ended.
func (f Factory) SweepTemp() error {
	if f.Data == "" {
		return nil
	}
	temps, free, err := f.lockTemps()
	if err != nil {
		return err
	}
	defer free()
	locks, _ := filepath.Glob(filepath.Join(temps, "*"+tempLock))
	for _, lock := range locks {
		release, lerr := config.TryLock(lock)
		if lerr != nil {
			continue
		}
		if dir := strings.TrimSuffix(lock, tempLock); !usedAsTemp(dir) {
			if rerr := removeTemp(dir); rerr != nil {
				err = errors.Join(err, rerr)
			} else {
				_ = os.Remove(lock)
			}
		}
		release()
	}
	return err
}

// removeTemp deletes the folder at dir with all it holds, and nothing a link in it leads to.
func removeTemp(dir string) error {
	root, err := os.OpenRoot(filepath.Dir(dir))
	if err != nil {
		return err
	}
	defer root.Close()
	name := filepath.Base(dir)
	if root.RemoveAll(name) == nil {
		return nil
	}
	// Go's module cache, for one, makes folders nobody may delete from.
	_ = fs.WalkDir(root.FS(), name, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = root.Chmod(path, 0o700)
		}
		return nil
	})
	return root.RemoveAll(name)
}
