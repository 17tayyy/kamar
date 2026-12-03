package queue

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/store"
)

// limitEvent is a rate_limit_event that says the five-hour window is at five of its percent.
func limitEvent(five int) string {
	return fmt.Sprintf(`{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","unifiedWindows":{"five_hour":{"utilization":%.2f,"resetsAt":4102444800,"status":"allowed"},"seven_day":{"utilization":0.6,"resetsAt":4102444800,"status":"allowed"}}}}`,
		float64(five)/100)
}

func (c *fakeClock) move(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

func TestALongTaskKeepsThePlansUsageWhileItRunsAtMostOnceAMinute(t *testing.T) {
	steps := t.TempDir()
	// The agent says the plan's usage three times, each once the test lets it go on.
	s, f := setup(t, `echo '`+limitEvent(30)+`'
while [ ! -f "`+steps+`/1" ]; do sleep 0.01; done
echo '`+limitEvent(40)+`'
while [ ! -f "`+steps+`/2" ]; do sleep 0.01; done
echo '`+limitEvent(50)+`'
echo hi > done.txt`)
	start := time.Date(2030, 12, 2, 10, 22, 0, 0, time.UTC)
	had := start.Add(-23 * time.Hour)
	if err := s.SetUsageAt(agent.Usage{Status: "allowed", FiveHour: agent.Window{Utilization: 0.79, ResetsAt: had.Add(150 * time.Minute)}}, had); err != nil {
		t.Fatal(err)
	}
	task, _ := s.Add(store.Task{Source: source(t), Text: "x"})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	clock := &fakeClock{at: start, end: start.Add(time.Hour), stop: cancel, pace: time.Millisecond}
	limits := make(chan struct{}, 100)
	w := &Worker{Exec: Exec{Store: s, Factory: f}, Agents: 1, Every: 2 * time.Second, Pause: plan.Limits{FiveHour: 0.9, SevenDay: 0.9},
		OnEvent: func(_ string, e agent.Event) {
			if e.Type == "rate_limit_event" {
				limits <- struct{}{}
			}
		}}
	clock.drive(w)
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	next := func() {
		t.Helper()
		select {
		case <-limits:
		case <-ctx.Done():
			t.Fatal("the agent said no more of the plan's usage")
		}
	}
	kept := func(when string, five float64, asOf time.Time) {
		t.Helper()
		u, read, err := s.Usage()
		if err != nil || u.FiveHour.Utilization != five || !read.Equal(asOf) {
			t.Errorf("%s, the usage kept is %.2f as of %s, not %.2f as of %s (%v)", when, u.FiveHour.Utilization, read, five, asOf, err)
		}
	}
	next()
	kept("once the agent first says it", 0.30, start)
	clock.move(30 * time.Second)
	os.WriteFile(filepath.Join(steps, "1"), nil, 0o644)
	next()
	kept("30 seconds later", 0.30, start)
	clock.move(40 * time.Second)
	os.WriteFile(filepath.Join(steps, "2"), nil, 0o644)
	next()
	kept("70 seconds later", 0.50, start.Add(70*time.Second))
	if got, _ := s.Get(task.ID); got.State != store.Running {
		t.Errorf("the task is %s while its agent still runs", got.State)
	}
	for ctx.Err() == nil {
		if got, _ := s.Get(task.ID); got.State == store.Done {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(task.ID); got.State != store.Done {
		t.Errorf("the task ended %s", got.State)
	}
}

func TestAWindowThatStartedOverDoesNotHoldTheQueue(t *testing.T) {
	s, w, reads := setupReading(t, usageAnswer(96))
	// As on 2 December at 10:22: kamar had 95% of a five-hour window that reset at 14:20 the day before.
	start := time.Date(2030, 12, 2, 10, 22, 0, 0, time.UTC)
	had := time.Date(2030, 12, 1, 11, 46, 0, 0, time.UTC)
	if err := s.SetUsageAt(agent.Usage{Status: "allowed", FiveHour: agent.Window{Utilization: 0.95, ResetsAt: time.Date(2030, 12, 1, 14, 20, 0, 0, time.UTC)},
		SevenDay: agent.Window{Utilization: 0.3, ResetsAt: start.Add(72 * time.Hour)}}, had); err != nil {
		t.Fatal(err)
	}
	task, _ := s.Add(store.Task{Source: source(t), Text: "x"})
	var mu sync.Mutex
	var said []string
	w.Say = func(line string) { mu.Lock(); said = append(said, line); mu.Unlock() }
	w.Every = 2 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	(&fakeClock{at: start, end: start.Add(time.Hour), stop: cancel, pace: time.Millisecond}).drive(w)
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	for ctx.Err() == nil {
		if got, _ := s.Get(task.ID); got.State == store.Done {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(task.ID); got.State != store.Done {
		t.Errorf("the task is %s with a window that started over", got.State)
	}
	if n := readsIn(reads); n != 0 {
		t.Errorf("the plan's usage was read %d times, as if it held the queue", n)
	}
	mu.Lock()
	defer mu.Unlock()
	if joined := strings.Join(said, "\n"); strings.Contains(joined, "paused until") {
		t.Errorf("the worker paused: %q", said)
	}
}
