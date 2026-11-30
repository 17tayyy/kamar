package remote

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/api"
	"github.com/17tayyy/kamar/internal/proc"
	"github.com/17tayyy/kamar/internal/store"
)

// serveAt runs kamar's API on st at addr until the server it returns is closed.
func serveAt(t *testing.T, st *store.Store, addr string) *http.Server {
	t.Helper()
	var ln net.Listener
	var err error
	for range 100 {
		if ln, err = net.Listen("tcp", addr); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: (&api.Server{Store: st, Data: t.TempDir()}).Handler()}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return srv
}

// Updating kamar's server restarts kamar serve: what the user's computers run goes on, and reaches the new one.
func TestAComputersTaskGoesOnWhileTheServerRestarts(t *testing.T) {
	db := filepath.Join(t.TempDir(), "kamar.db")
	st, err := store.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := st.StartPairing("desk")
	st.ApprovePairing(p.Code)
	token, err := st.ClaimPairing(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close()
	srv := serveAt(t, st, addr)

	src, w, release := slowWorker(t, "http://"+addr, token)
	task, _ := st.Add(store.Task{Source: src, Text: "Take long", Machine: "desk"})
	// The server marks the task running as it hands it over: kamar serve stops only once the desk has it, or the
	// answer that hands it over could be cut short with the server.
	started := make(chan struct{}, 1)
	w.Say = func(l string) {
		if strings.HasPrefix(l, task.ID+" started") {
			started <- struct{}{}
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		got, _ := st.Get(task.ID)
		t.Fatalf("the desk did not start its task: %s", got.State)
	}
	if got, _ := st.Get(task.ID); got.State != store.Running {
		t.Fatalf("the desk's task is %s while it runs", got.State)
	}
	if n, _ := st.RunningHere(); n != 0 {
		t.Errorf("the desk's task counts as one of the server's: %d", n)
	}

	// kamar serve stops, as it does to run its new version, and starts again on the same database.
	srv.Close()
	st.Close()
	time.Sleep(1500 * time.Millisecond)
	if st, err = store.Open(db); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if n, err := st.Abandon("kamar stopped while it ran", proc.Alive); err != nil || n != 0 {
		t.Fatalf("starting again, kamar marked %d tasks failed (%v)", n, err)
	}
	serveAt(t, st, addr)
	if got, _ := st.Get(task.ID); got.State != store.Running {
		t.Fatalf("after the restart the desk's task is %s: %s", got.State, got.Error)
	}

	os.WriteFile(release, nil, 0o644)
	got := waitState(t, st, task.ID, func(t store.Task) bool { return t.State != store.Running })
	cancel()
	<-done
	// Its agent changes nothing, so the task ends not done: what counts is that the desk ran it to its end.
	if got.State != store.NotDone || got.Error != "the agent left no changes" {
		t.Fatalf("the desk's task ended %s: %s", got.State, got.Error)
	}
}
