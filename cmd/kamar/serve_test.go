package main

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

// listenClock is the clock listenRetryingBy reads, which moves only when it waits, by as long as it waits, and calls
// waited after each wait.
type listenClock struct {
	at     time.Time
	waits  []time.Duration
	waited func()
}

func (c *listenClock) now() time.Time { return c.at }

func (c *listenClock) wait(_ context.Context, d time.Duration) {
	c.at = c.at.Add(d)
	c.waits = append(c.waits, d)
	if c.waited != nil {
		c.waited()
	}
}

func TestListenWaitsForAPortInUse(t *testing.T) {
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := held.Addr().String()
	clock := &listenClock{at: time.Date(2030, 1, 7, 9, 0, 0, 0, time.UTC)}
	// The port frees up after the second wait.
	clock.waited = func() {
		if len(clock.waits) == 2 {
			held.Close()
		}
	}
	var said []string
	ln, err := listenRetryingBy(context.Background(), addr, 10*time.Second, func(s string) { said = append(said, s) }, clock.now, clock.wait)
	if err != nil {
		t.Fatalf("listen once the port is free: %v", err)
	}
	ln.Close()
	if len(said) != 1 || !strings.Contains(said[0], "in use") {
		t.Errorf("said %q", said)
	}
	if len(clock.waits) != 2 || clock.waits[0] != time.Second || clock.waits[1] != time.Second {
		t.Errorf("waited %v before listening, not a second each time until the port was free", clock.waits)
	}
}

func TestListenGivesUpOnAPortStillInUse(t *testing.T) {
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	start := time.Date(2030, 1, 7, 9, 0, 0, 0, time.UTC)
	clock := &listenClock{at: start}
	if _, err := listenRetryingBy(context.Background(), held.Addr().String(), 1500*time.Millisecond, func(string) {}, clock.now, clock.wait); err == nil {
		t.Fatal("it listened at a port in use")
	}
	// It tries every second, so it gives up at the first try past its patience.
	if d := clock.at.Sub(start); d != 2*time.Second {
		t.Errorf("it gave up after %s, trying at %v", d, clock.waits)
	}
}
