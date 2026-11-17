//go:build unix

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/17tayyy/kamar/internal/remote"
)

// replaceSelf puts the server's kamar for this platform in place of this program, and says where it is.
func replaceSelf(ctx context.Context, c remote.Client, version string) (string, error) {
	exe, err := selfPath()
	if err != nil {
		return "", err
	}
	return exe, replaceFile(ctx, c, exe, version)
}

func selfPath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// replaceFile downloads the server's kamar to a file of its own next to exe and renames it over exe, so that two
// updates at once each put a whole program in place.
func replaceFile(ctx context.Context, c remote.Client, exe, version string) error {
	f, err := os.CreateTemp(filepath.Dir(exe), ".kamar-"+version+"-*.new")
	if err != nil {
		return err
	}
	tmp := f.Name()
	f.Close()
	got, err := c.Download(ctx, tmp)
	if err == nil && got != version {
		err = fmt.Errorf("the server sent kamar %s, not %s", got, version)
	}
	if err == nil {
		err = os.Chmod(tmp, 0o755)
	}
	if err == nil {
		err = os.Rename(tmp, exe)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// lockWait is how long the worker waits for another update of kamar on this computer before trying again later.
const lockWait = 11 * time.Minute

// selfUpdate brings kamar on this computer to the server's version: it puts the server's program in place of this
// one and runs it in this one's stead, so that whoever runs kamar worker, such as the desktop app, sees no change.
// It calls pause just before running the new program, and resume if that fails.
func selfUpdate(c remote.Client, pause, resume func()) func(ctx context.Context, version string) error {
	return func(ctx context.Context, version string) error {
		exe, err := selfPath()
		if err != nil {
			return err
		}
		u := selfUpdater{
			exe:     exe,
			lock:    func(ctx context.Context) (func(), error) { return waitUpdateLock(ctx, lockWait, time.Second) },
			version: versionOf,
			replace: func(ctx context.Context) error { return replaceFile(ctx, c, exe, version) },
			exec:    func() error { return syscall.Exec(exe, os.Args, os.Environ()) },
			pause:   pause,
			resume:  resume,
		}
		return u.update(ctx, version)
	}
}

type selfUpdater struct {
	exe     string
	lock    func(ctx context.Context) (func(), error)
	version func(ctx context.Context, exe string) string
	replace func(ctx context.Context) error
	exec    func() error
	pause   func()
	resume  func()
}

// update runs the kamar on disk when it is already of version, as when kamar worker update put it there, and
// otherwise downloads it first, holding the lock of updates on this computer while it does.
func (u selfUpdater) update(ctx context.Context, version string) error {
	if u.version(ctx, u.exe) == version {
		return u.run()
	}
	unlock, err := u.lock(ctx)
	if err != nil {
		return err
	}
	if u.version(ctx, u.exe) != version {
		if err := u.replace(ctx); err != nil {
			unlock()
			return err
		}
	}
	unlock()
	return u.run()
}

// run pauses what must not outlive this program, such as Remote Control, only now that the new one is about to run.
func (u selfUpdater) run() error {
	if u.pause != nil {
		u.pause()
	}
	err := u.exec()
	if u.resume != nil {
		u.resume()
	}
	return err
}

// waitUpdateLock takes updateLock, waiting up to limit for another update to let it go.
func waitUpdateLock(ctx context.Context, limit, every time.Duration) (func(), error) {
	deadline := time.Now().Add(limit)
	for {
		if unlock, ok := updateLock(); ok {
			return unlock, nil
		}
		if time.Now().After(deadline) {
			return nil, errors.New("another update of kamar on this computer has not finished")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(every):
		}
	}
}

// versionOf is the version of the kamar at exe, or "" when it cannot say.
func versionOf(ctx context.Context, exe string) string {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe, "version").Output()
	if err != nil {
		return ""
	}
	v, ok := strings.CutPrefix(strings.TrimSpace(string(out)), "kamar ")
	if !ok {
		return ""
	}
	return v
}
