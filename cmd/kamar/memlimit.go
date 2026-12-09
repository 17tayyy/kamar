package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/api"
	"github.com/17tayyy/kamar/internal/proc"
)

// memoryLimit holds the processes of the tasks kamar runs here, agents, setups and gates, to the most memory they take
// together, as worker.yaml, kamar.yaml or Settings ask; it tries again while systemd cannot take the limit, and says
// in the log when how they are held changes. kamar itself stays out of the limit, so that what goes over it dies and
// kamar goes on.
type memoryLimit struct {
	say func(string)
	// every is how often keep looks again, 15 seconds when zero, and retry how long it waits to try again a limit
	// systemd could not take, a minute when zero.
	every, retry time.Duration
	// confine is proc.Confine, unless a test says otherwise.
	confine func(ctx context.Context, limit int64, warn func(error)) error
	mu      sync.Mutex
	want    string
	// bad is why the limit could not be set, the last time kamar tried.
	bad  *proc.Problem
	said string
}

// set holds the tasks to want, such as 10G, from their next process on; empty for no limit.
func (m *memoryLimit) set(ctx context.Context, want string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.want = strings.TrimSpace(want)
	m.apply(ctx)
}

func (m *memoryLimit) apply(ctx context.Context) {
	m.bad = nil
	if m.want == "" {
		proc.Unconfine(ctx)
		if m.said != "" {
			m.tell("the tasks run with no memory limit")
		}
		return
	}
	limit, err := proc.ParseSize(m.want)
	if err != nil {
		proc.Unconfine(ctx)
		m.bad = &proc.Problem{Kind: proc.ProblemSize, Detail: err.Error()}
		m.tell(fmt.Sprintf("the tasks run with no memory limit: %v", err))
		return
	}
	warn := func(err error) {
		m.say("a task's process runs with no memory limit, since this computer's systemd could not take it: " + err.Error())
	}
	confine := m.confine
	if confine == nil {
		confine = proc.Confine
	}
	if err := confine(ctx, limit, warn); err != nil {
		if !errors.As(err, &m.bad) {
			m.bad = &proc.Problem{Kind: proc.ProblemSystemd, Detail: err.Error()}
		}
		m.tell(fmt.Sprintf("the tasks run with no memory limit, since this computer's systemd cannot hold them to %s: %v%s", m.want, err, fixOf(err)))
		return
	}
	m.tell(fmt.Sprintf("the tasks take at most %s of memory together, in systemd's %s", m.want, proc.SliceName()))
}

// fixOf is how to fix a problem of the limit, for the log.
func fixOf(err error) string {
	var p *proc.Problem
	if !errors.As(err, &p) || p.Kind != proc.ProblemManager {
		return ""
	}
	return fmt.Sprintf("; to fix it, keep systemd's user manager running with sudo loginctl enable-linger %s, and make sure dbus-user-session is installed", p.User)
}

// tell says line once, until how the tasks are held changes.
func (m *memoryLimit) tell(line string) {
	if line != m.said {
		m.said = line
		m.say(line)
	}
}

// state is how the tasks are held now, for Settings to show.
func (m *memoryLimit) state() api.MemoryState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return api.MemoryState{Limit: m.want, Problem: m.problem()}
}

// problem is why the tasks run with no limit, all or some, while one is asked.
func (m *memoryLimit) problem() *proc.Problem {
	switch {
	case m.want == "":
		return nil
	case m.bad != nil:
		return m.bad
	}
	return proc.Memory().Problem
}

// keep follows want, when set, as kamar.yaml changes, and tries the limit again each minute while systemd cannot
// take it, such as until linger keeps the user's manager running, with no restart; it returns when ctx ends.
func (m *memoryLimit) keep(ctx context.Context, want func() string) {
	every, retry := m.every, m.retry
	if every <= 0 {
		every = 15 * time.Second
	}
	if retry <= 0 {
		retry = time.Minute
	}
	var failed time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
		m.mu.Lock()
		switch p := m.problem(); {
		case want != nil && strings.TrimSpace(want()) != m.want:
			m.want = strings.TrimSpace(want())
			m.apply(ctx)
		case p != nil && p.Kind != proc.ProblemOS && p.Kind != proc.ProblemSize:
			if failed.IsZero() {
				failed = time.Now()
			} else if time.Since(failed) >= retry {
				failed = time.Time{}
				m.apply(ctx)
			}
		default:
			failed = time.Time{}
		}
		m.mu.Unlock()
	}
}
