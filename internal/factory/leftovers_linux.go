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
// run that was cut. A Claude Code of the user's, who went on with the task by hand, is left alone, and so is what it
// runs, down to the commands it is starting. It returns the processes that still work there after that.
func stopProcessesIn(dir string, agents bool) []int {
	dir = filepath.Clean(dir)
	find := func() []int {
		entries, err := os.ReadDir("/proc")
		if err != nil {
			return nil
		}
		p := procs{dir: dir}
		var pids []int
		for _, e := range entries {
			pid, err := strconv.Atoi(e.Name())
			if err != nil || pid == os.Getpid() || !p.within(pid) || p.spared(pid, agents) {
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

// usedAsTemp says whether a process still has the folder at dir, or one in it, as its TMPDIR, as all that a task starts
// does, works in it, runs a program from it or has a file of it open, as Chromium, whose environment /proc does not say.
func usedAsTemp(dir string) bool {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		real = dir
	}
	in := func(path, dir string) bool { return path == dir || strings.HasPrefix(path, dir+"/") }
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == os.Getpid() {
			continue
		}
		links := []string{"cwd", "exe"}
		open, _ := os.ReadDir(filepath.Join("/proc", e.Name(), "fd"))
		for _, fd := range open {
			links = append(links, filepath.Join("fd", fd.Name()))
		}
		for _, link := range links {
			if to, err := os.Readlink(filepath.Join("/proc", e.Name(), link)); err == nil && in(to, real) {
				return true
			}
		}
		env, _ := os.ReadFile(filepath.Join("/proc", e.Name(), "environ"))
		for _, kv := range strings.Split(string(env), "\x00") {
			if tmp, ok := strings.CutPrefix(kv, "TMPDIR="); ok && in(tmp, dir) {
				return true
			}
		}
	}
	return false
}

// procs reads what /proc says of the processes, once each for a look at dir.
type procs struct {
	dir     string
	parents map[int]int
}

// within says whether the process works in dir or below it.
func (p *procs) within(pid int) bool {
	cwd, err := os.Readlink(filepath.Join("/proc", strconv.Itoa(pid), "cwd"))
	return err == nil && (cwd == p.dir || strings.HasPrefix(cwd, p.dir+"/"))
}

// spared says whether the process belongs to a Claude Code that is left alone: the nearest Claude Code working in dir
// among it and those that started it, unless with agents it is one of kamar's. What a Claude Code runs is its own
// until it is left behind, when its parent becomes another; a child it has just forked even bears its name and
// arguments until it runs its command.
func (p *procs) spared(pid int, agents bool) bool {
	for seen := 0; pid > 1 && seen < 64; seen++ {
		if comm, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "comm")); err == nil &&
			strings.TrimSpace(string(comm)) == "claude" && p.within(pid) {
			return !(agents && printMode(pid))
		}
		pid = p.parent(pid)
	}
	return false
}

func (p *procs) parent(pid int) int {
	if ppid, ok := p.parents[pid]; ok {
		return ppid
	}
	ppid := 0
	if stat, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat")); err == nil {
		// The name in brackets may hold spaces and brackets of its own; the state and the parent follow the last one.
		if i := strings.LastIndexByte(string(stat), ')'); i >= 0 {
			if f := strings.Fields(string(stat[i+1:])); len(f) > 1 {
				ppid, _ = strconv.Atoi(f[1])
			}
		}
	}
	if p.parents == nil {
		p.parents = map[int]int{}
	}
	p.parents[pid] = ppid
	return ppid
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
