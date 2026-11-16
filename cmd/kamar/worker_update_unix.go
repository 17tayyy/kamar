//go:build unix

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"github.com/17tayyy/kamar/internal/remote"
)

// selfUpdate brings kamar on this computer to the server's version: it puts the server's program in place of this
// one and runs it in this one's stead, so that whoever runs kamar worker, such as the desktop app, sees no change.
func selfUpdate(c remote.Client) func(ctx context.Context, version string) error {
	return func(ctx context.Context, version string) error {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		if exe, err = filepath.EvalSymlinks(exe); err != nil {
			return err
		}
		tmp := filepath.Join(filepath.Dir(exe), ".kamar-"+version+".new")
		got, err := c.Download(ctx, tmp)
		if err != nil {
			return err
		}
		if got != version {
			os.Remove(tmp)
			return fmt.Errorf("the server sent kamar %s, not %s", got, version)
		}
		if err := os.Rename(tmp, exe); err != nil {
			os.Remove(tmp)
			return err
		}
		return syscall.Exec(exe, os.Args, os.Environ())
	}
}
