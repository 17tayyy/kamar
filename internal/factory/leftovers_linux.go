//go:build linux

package factory

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// stopProcessesIn ends the processes still working in dir or below it, as a dev server an agent left running: asked
// to stop first, then made to. With agents it ends kamar's own agents there too, Claude Code run with -p, as those of a
// run that was cut. A Claude Code of the user's, who went on with the task by hand, is left alone. It returns the
// processes that still work there after that.
func stopProcessesIn(dir string, agents bool) []int {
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
			if comm, err := os.ReadFile(filepath.Join("/proc", e.Name(), "comm")); err == nil && strings.TrimSpace(string(comm)) == "claude" &&
				!(agents && printMode(pid)) {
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
		return nil
	}
	time.Sleep(3 * time.Second)
	for _, pid := range find() {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
	var left []int
	for range 20 {
		if left = find(); len(left) == 0 {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return left
}

// printMode says whether the process runs Claude Code with -p, as kamar runs its agents, rather than in a terminal.
func printMode(pid int) bool {
	raw, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cmdline"))
	if err != nil {
		return false
	}
	args := strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
	return slices.Contains(args, "-p") || slices.Contains(args, "--print")
}
