// Package gates runs a repository's checks, such as lint, types and tests, on what an agent left, outside the agent.
package gates

import (
	"context"
	"errors"
	"os/exec"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/proc"
)

// Gate is one check: a name to show and the shell command that runs it. Paths, when set, are the globs from the
// repository's root of the files it checks, such as backend/**: it runs only for a change that touches one of them.
type Gate struct {
	Name    string
	Command string
	Paths   []string `json:",omitempty"`
}

// Same says whether g and o are the same gate.
func (g Gate) Same(o Gate) bool {
	return g.Name == o.Name && g.Command == o.Command && slices.Equal(g.Paths, o.Paths)
}

// Touched says whether any of the files changed, as paths from the repository's root, falls under the gate's paths;
// a gate without paths is touched by every change.
func (g Gate) Touched(changed []string) bool {
	if len(g.Paths) == 0 {
		return true
	}
	for _, f := range changed {
		for _, p := range g.Paths {
			if Match(p, f) {
				return true
			}
		}
	}
	return false
}

// Match says whether file, a path from the repository's root, falls under glob: ** stands for any number of folders,
// a trailing one only for what is inside a folder, and the other wildcards are those of path.Match within one; a glob
// without wildcards names a file or a folder.
func Match(glob, file string) bool {
	glob, file = strings.Trim(glob, "/"), strings.Trim(file, "/")
	if glob == "" || file == "" {
		return false
	}
	if !strings.ContainsAny(glob, "*?[") {
		return file == glob || strings.HasPrefix(file, glob+"/")
	}
	return matchParts(strings.Split(glob, "/"), strings.Split(file, "/"))
}

func matchParts(glob, file []string) bool {
	for len(glob) > 0 {
		if glob[0] == "**" {
			i := 0
			if len(glob) == 1 {
				// A trailing ** is what is inside a folder, not the folder.
				i = 1
			}
			for ; i <= len(file); i++ {
				if matchParts(glob[1:], file[i:]) {
					return true
				}
			}
			return false
		}
		if len(file) == 0 {
			return false
		}
		if ok, err := path.Match(glob[0], file[0]); err != nil || !ok {
			return false
		}
		glob, file = glob[1:], file[1:]
	}
	return len(file) == 0
}

// BadPath is the first of the gate's paths that is not a glob Match reads, or nothing.
func (g Gate) BadPath() string {
	for _, p := range g.Paths {
		for _, part := range strings.Split(p, "/") {
			if _, err := path.Match(part, ""); err != nil {
				return p
			}
		}
	}
	return ""
}

// Outcome is how a gate went, with the end of what it printed.
type Outcome struct {
	Gate     Gate
	OK       bool
	ExitCode int
	TimedOut bool
	Output   string
	Duration time.Duration
	// Flaky says it failed, then passed when run again on the same change: its result says little about the change.
	Flaky bool `json:",omitempty"`
	// Skipped, when set, says why the gate did not run: the change touched none of its paths. It counts as passed.
	Skipped string `json:",omitempty"`
	// OutOfMemory says the kernel killed it for going over the memory limit kamar holds its tasks to, which kamar
	// itself is out of.
	OutOfMemory bool `json:",omitempty"`
}

// Parse reads gates written as NAME=COMMAND, NAME[GLOB,GLOB]=COMMAND for one that checks only those paths, or as a
// bare COMMAND named after its first word.
func Parse(specs []string) []Gate {
	gs := make([]Gate, 0, len(specs))
	for _, s := range specs {
		name, command, ok := strings.Cut(s, "=")
		var paths []string
		if open := strings.IndexByte(name, '['); ok && open > 0 && strings.HasSuffix(name, "]") {
			for _, p := range strings.Split(name[open+1:len(name)-1], ",") {
				if p = strings.TrimSpace(p); p != "" {
					paths = append(paths, p)
				}
			}
			name = name[:open]
		}
		if !ok || strings.ContainsAny(name, " \t'\"[]") {
			gs = append(gs, Gate{Name: strings.Fields(s + " gate")[0], Command: s})
			continue
		}
		gs = append(gs, Gate{Name: name, Command: command, Paths: paths})
	}
	return gs
}

// Skip is the outcome of a gate that did not run because the change touched none of its paths.
func Skip(g Gate) Outcome {
	return Outcome{Gate: g, OK: true, Skipped: "the change touches none of " + strings.Join(g.Paths, ", ")}
}

// Passed reports whether every gate passed.
func Passed(outcomes []Outcome) bool {
	for _, o := range outcomes {
		if !o.OK {
			return false
		}
	}
	return true
}

// Run runs every gate in dir, in order, each with at most timeout.
func Run(ctx context.Context, dir string, gs []Gate, timeout time.Duration) []Outcome {
	outcomes := make([]Outcome, 0, len(gs))
	for _, g := range gs {
		outcomes = append(outcomes, run(ctx, dir, g, timeout, nil))
	}
	return outcomes
}

// RunEnv runs the gates as Run does, with env besides the clean environment, such as the run's secrets.
func RunEnv(ctx context.Context, dir string, gs []Gate, timeout time.Duration, env []string) []Outcome {
	outcomes := make([]Outcome, 0, len(gs))
	for _, g := range gs {
		outcomes = append(outcomes, run(ctx, dir, g, timeout, env))
	}
	return outcomes
}

// Setup runs a repository's setup command in a new worktree, with env besides the clean environment.
func Setup(ctx context.Context, dir, command string, timeout time.Duration, env []string) Outcome {
	return run(ctx, dir, Gate{Name: "setup", Command: command}, timeout, env)
}

func run(ctx context.Context, dir string, g Gate, timeout time.Duration, env []string) Outcome {
	o := Outcome{Gate: g, ExitCode: -1}
	cmd := proc.Command("sh", "-c", g.Command)
	// Held to a memory limit, the gate runs in a scope of its own: a shell around it says, before the scope goes, how
	// many of its processes the kernel killed for memory, and no other task's.
	counted := proc.Memory().Limit > 0
	if counted {
		cmd = proc.Command("sh", "-c", countKills, "kamar-gate", g.Command)
	}
	cmd.Dir = dir
	cmd.Env = append(proc.CleanEnv(), env...)
	var out tail
	cmd.Stdout, cmd.Stderr = &out, &out
	proc.OwnGroup(cmd)
	start := time.Now()
	if err := proc.Start(cmd); err != nil {
		o.Output = err.Error()
		return o
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	var err error
	select {
	case err = <-done:
	case <-timer.C:
		o.TimedOut = true
		proc.Kill(cmd)
		err = <-done
	case <-ctx.Done():
		proc.Kill(cmd)
		err = <-done
	}
	o.Duration = time.Since(start)
	o.Output = out.String()
	kills := 0
	if counted {
		o.Output, kills = cutKills(o.Output)
	}
	var exit *exec.ExitError
	switch {
	case err == nil:
		o.OK, o.ExitCode = true, 0
	case errors.As(err, &exit) && !o.TimedOut:
		o.ExitCode = exit.ExitCode()
		if signaled(exit) && kills > 0 {
			o.OutOfMemory = true
			o.Output = strings.TrimSpace(o.Output + "\nkamar: the kernel killed this gate, or something it ran, for going over the memory limit of the task's processes")
		}
	}
	return o
}

// countKills runs the gate in $1, then writes, last, how many processes of its own scope the kernel killed for going
// over the memory limit, as the scope's memory.events says while the gate's shell still keeps it.
const countKills = `sh -c "$1"; s=$?; e="/sys/fs/cgroup$(sed -n 's/^0:://p' /proc/self/cgroup)/memory.events"; ` +
	`printf '\n%s %s\n' ` + killsMark + ` "$(sed -n 's/^oom_kill //p' "$e" 2>/dev/null)" >&2; exit $s`

const killsMark = "kamar-oom-kills"

// cutKills takes from a gate's output the line countKills wrote, and returns the output without it and the kills it
// says.
func cutKills(output string) (string, int) {
	i := strings.LastIndex(output, killsMark)
	if i < 0 || (i > 0 && output[i-1] != '\n') {
		return output, 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(output[i+len(killsMark):]))
	return strings.TrimSpace(output[:i]), n
}

// tail keeps the last 8 KB written to it.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - 8192; over > 0 {
		t.buf = t.buf[over:]
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.buf))
}
