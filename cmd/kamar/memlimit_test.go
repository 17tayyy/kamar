package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/proc"
)

// With no systemd user manager, the tasks run with no limit: kamar says why and how to fix it, in its log and to
// Settings, and once systemd is there, as after enable-linger, it holds them to the limit with no restart.
func TestWithNoSystemdTheLimitSaysHowToFixItAndComesOnceItCan(t *testing.T) {
	var mu sync.Mutex
	var log []string
	var there atomic.Bool
	tries := 0
	m := &memoryLimit{every: 5 * time.Millisecond, retry: 20 * time.Millisecond,
		say: func(l string) { mu.Lock(); log = append(log, l); mu.Unlock() },
		confine: func(_ context.Context, limit int64, _ func(error)) error {
			mu.Lock()
			tries++
			mu.Unlock()
			if limit != 6<<30 {
				t.Errorf("confined to %d bytes", limit)
			}
			if !there.Load() {
				return &proc.Problem{Kind: proc.ProblemManager, Detail: "no systemd user manager listens in /run/user/1000", User: "someone"}
			}
			return nil
		}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.set(ctx, "6G")
	st := m.state()
	if st.Limit != "6G" || st.Problem == nil || st.Problem.Kind != proc.ProblemManager || st.Problem.User != "someone" {
		t.Fatalf("with no systemd, the state is %+v", st)
	}
	mu.Lock()
	if len(log) != 1 || !strings.Contains(log[0], "no memory limit") || !strings.Contains(log[0], "sudo loginctl enable-linger someone") {
		t.Errorf("the log says %q", log)
	}
	mu.Unlock()
	done := make(chan struct{})
	go func() { defer close(done); m.keep(ctx, nil) }()
	// It tries again while it fails, saying it once.
	waitUntil(t, func() bool { mu.Lock(); defer mu.Unlock(); return tries >= 3 })
	mu.Lock()
	if len(log) != 1 {
		t.Errorf("trying again, the log says %q", log)
	}
	mu.Unlock()
	there.Store(true)
	waitUntil(t, func() bool { return m.state().Problem == nil })
	mu.Lock()
	if last := log[len(log)-1]; !strings.Contains(last, "at most 6G") {
		t.Errorf("once systemd is there, the log says %q", log)
	}
	mu.Unlock()
	cancel()
	<-done
}

func TestALimitThatIsNoAmountOfMemoryIsSaid(t *testing.T) {
	m := &memoryLimit{say: func(string) {}, confine: func(context.Context, int64, func(error)) error { return errors.New("not asked") }}
	m.set(context.Background(), "lots")
	if st := m.state(); st.Problem == nil || st.Problem.Kind != proc.ProblemSize {
		t.Errorf("state %+v", st)
	}
	m.set(context.Background(), "")
	if st := m.state(); st.Problem != nil || st.Limit != "" {
		t.Errorf("with no limit asked, state %+v", st)
	}
}

func waitUntil(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("waited in vain")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
