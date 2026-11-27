package main

import (
	"context"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/busy"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/upgrade"
)

func TestListenWaitsForAPortInUse(t *testing.T) {
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := held.Addr().String()
	go func() {
		time.Sleep(1500 * time.Millisecond)
		held.Close()
	}()
	var said []string
	ln, err := listenRetrying(context.Background(), addr, 10*time.Second, func(s string) { said = append(said, s) })
	if err != nil {
		t.Fatalf("listen once the port is free: %v", err)
	}
	ln.Close()
	if len(said) != 1 || !strings.Contains(said[0], "in use") {
		t.Errorf("said %q", said)
	}
}

func TestListenGivesUpOnAPortStillInUse(t *testing.T) {
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	start := time.Now()
	if _, err := listenRetrying(context.Background(), held.Addr().String(), 1500*time.Millisecond, func(string) {}); err == nil {
		t.Fatal("it listened at a port in use")
	}
	if d := time.Since(start); d < time.Second || d > 5*time.Second {
		t.Errorf("it gave up after %s", d)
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
