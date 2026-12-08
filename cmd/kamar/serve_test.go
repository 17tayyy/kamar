package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/busy"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/upgrade"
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

func TestOnlyWhatRunsOnTheServerHoldsItsUpdate(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	desk, _ := st.Add(store.Task{Source: "/code/x", Text: "on the desk", Machine: "desk"})
	if _, ok, err := st.ClaimFor("desk", "device-1"); !ok || err != nil {
		t.Fatalf("the desk took no task: %v", err)
	}
	q := &storeQueue{s: st, work: &busy.Work{}}
	if here, err := q.Here(); err != nil || len(here) != 0 {
		t.Fatalf("with a task running on the desk, %s, the server runs %v (%v)", desk.ID, here, err)
	}
	st.Add(store.Task{Source: "/code/x", Text: "on the server"})
	if _, ok, _ := st.Claim(); !ok {
		t.Fatal("the server took no task")
	}
	done := q.work.Start(busy.Summary)
	here, _ := q.Here()
	if here[upgrade.Tasks] != 1 || here[busy.Summary] != 1 || len(here) != 2 {
		t.Errorf("the server runs %v; want its task and the summary it writes", here)
	}
	if got := upgrade.Describe(here); got != "1 summary, 1 task" {
		t.Errorf("Describe = %q", got)
	}
	done()
	if here, _ := q.Here(); len(here) != 1 {
		t.Errorf("once the summary is written, the server runs %v", here)
	}
}

// TestServeStartsWithNothingSetUp starts kamar serve as on a computer kamar has just reached: no kamar.yaml, no Linear
// key, no GitHub, nothing in front of it such as Tailscale or Cloudflare Access. It serves its apps all the same.
func TestServeStartsWithNothingSetUp(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("KAMAR_DATA", filepath.Join(home, "data"))
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := executeUntil(t, "pair one with kamar pair", "serve", "--claude", bin, "--author", "Ada <ada@example.com>", "--listen", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("kamar serve with nothing set up: %v\n%s", err, out)
	}
	for _, want := range []string{"serving the queue with up to", "kamar's apps reach it at http://127.0.0.1:"} {
		if !strings.Contains(out, want) {
			t.Errorf("kamar serve's output lacks %q:\n%s", want, out)
		}
	}
	for _, unwanted := range []string{"Linear", "Cloudflare"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("kamar serve asks for %s, which nothing set up:\n%s", unwanted, out)
		}
	}
}
