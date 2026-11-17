// Package gates runs a repository's checks, such as lint, types and tests, on what an agent left, outside the agent.
package gates

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/proc"
)

// Gate is one check: a name to show and the shell command that runs it.
type Gate struct {
	Name    string
	Command string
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
}

// Parse reads gates written as NAME=COMMAND, or as a bare COMMAND named after its first word.
func Parse(specs []string) []Gate {
	gs := make([]Gate, 0, len(specs))
	for _, s := range specs {
		name, command, ok := strings.Cut(s, "=")
		if !ok || strings.ContainsAny(name, " \t'\"") {
			name, command = strings.Fields(s + " gate")[0], s
		}
		gs = append(gs, Gate{Name: name, Command: command})
	}
	return gs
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
	var exit *exec.ExitError
	switch {
	case err == nil:
		o.OK, o.ExitCode = true, 0
	case errors.As(err, &exit) && !o.TimedOut:
		o.ExitCode = exit.ExitCode()
	}
	return o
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
