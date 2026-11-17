//go:build linux

package factory

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// stopProcessesIn ends the processes still working in dir or below it, as a dev server an agent left running: asked
// to stop first, then made to. A Claude Code of the user's, who went on with the task by hand, is left alone.
func stopProcessesIn(dir string) {
	dir = filepath.Clean(dir)
	find := func() []int {
		entries, err := os.ReadDir("/proc")
		if err != nil {
			return nil
		}
		var pids []int
		for _, e := range entries {
			pid, err := strconv.Atoi(e.Name())
			if err != nil || pid == os.Getpid() {
				continue
			}
			cwd, err := os.Readlink(filepath.Join("/proc", e.Name(), "cwd"))
			if err != nil || (cwd != dir && !strings.HasPrefix(cwd, dir+"/")) {
				continue
			}
			if comm, err := os.ReadFile(filepath.Join("/proc", e.Name(), "comm")); err == nil && strings.TrimSpace(string(comm)) == "claude" {
				continue
			}
			pids = append(pids, pid)
		}
		return pids
	}
	pids := find()
	for _, pid := range pids {
		_ = syscall.Kill(pid, syscall.SIGTERM)
	}
	if len(pids) == 0 {
		return
	}
	time.Sleep(3 * time.Second)
	for _, pid := range find() {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
}
