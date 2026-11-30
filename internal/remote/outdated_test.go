package remote

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/api"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
)

// testClock is the server's clock, which the test moves by hand.
type testClock struct {
	mu sync.Mutex
	at time.Time
}

func (c *testClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *testClock) add(d time.Duration) {
	c.mu.Lock()
	c.at = c.at.Add(d)
	c.mu.Unlock()
}

// versions is kamar's server on one store as it runs v1 and then, once the test says, v2, as when it updates itself:
// the address of both, the device's token, and a function that has v2 answer from then on.
type versions struct {
	st    *store.Store
	url   string
	token string
	clock *testClock
	to    func(version string)
}

func twoVersions(t *testing.T, hold string) versions {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	clock := &testClock{at: time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)}
	cfg := config.Fixed(config.Config{Update: config.Update{MachineHold: hold}})
	data := t.TempDir()
	handlers := map[string]http.Handler{}
	for _, v := range []string{"v1", "v2"} {
		s := &api.Server{Store: st, Data: data, Config: cfg, Version: v, Now: clock.now}
		handlers[v] = s.Handler()
	}
	var current atomic.Value
	current.Store("v1")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handlers[current.Load().(string)].ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	p, err := st.StartPairing("desk")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.ApprovePairing(p.Code); err != nil {
		t.Fatal(err)
	}
	token, err := st.ClaimPairing(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	return versions{st: st, url: srv.URL, token: token, clock: clock, to: func(v string) { current.Store(v) }}
}

// updates is what the worker's Update hears: each version it was asked for, with the state of the tasks then.
type updates struct {
	mu    sync.Mutex
	asked []string
	seen  []map[string]store.State
	done  chan struct{}
}

func (u *updates) count() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.asked)
}

// hook is an Update that brings the worker to the version asked, as relaunching it with that kamar would, and notes the
// states of the tasks as it did.
func (u *updates) hook(w *Worker, st *store.Store) func(context.Context, string) error {
	return func(_ context.Context, v string) error {
		states := map[string]store.State{}
		all, _ := st.List(100)
		for _, t := range all {
			states[t.ID] = t.State
		}
		u.mu.Lock()
		u.asked, u.seen = append(u.asked, v), append(u.seen, states)
		u.mu.Unlock()
		w.Version = v
		select {
		case u.done <- struct{}{}:
		default:
		}
		return nil
	}
}

func waitMachine(t *testing.T, st *store.Store, until func(store.Machine) bool) {
	t.Helper()
	for range 400 {
		if ms, _ := st.Machines(); len(ms) == 1 && until(ms[0]) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	ms, _ := st.Machines()
	t.Fatalf("the computer never came to that: %+v", ms)
}

func TestAnOutdatedComputerEndsItsTasksAndUpdatesBeforeTakingMore(t *testing.T) {
	v := twoVersions(t, "")
	src, w, release := slowWorker(t, v.url, v.token)
	w.Slots, w.Version, w.Platform, w.Wait = 2, "v1", runtime.GOOS+"/"+runtime.GOARCH, 200*time.Millisecond
	first, _ := v.st.Add(store.Task{Source: src, Text: "Run long", Machine: "desk"})
	u := &updates{done: make(chan struct{}, 1)}
	w.Update = u.hook(w, v.st)
	claims := &claimCounter{after: -1}
	w.Client.HTTP = &http.Client{Transport: claims}
	run(t, w)
	if got := waitState(t, v.st, first.ID, func(t store.Task) bool { return t.State == store.Running }); got.State != store.Running {
		t.Fatalf("the first task did not start: %s", got.State)
	}

	// The server updates itself to v2, and an automatic task for the desk waits, with a slot of the desk free. A claim
	// v1 still answered would bring it, as a restart of the server cuts: it comes once v2 answered one.
	v.to("v2")
	waitMachine(t, v.st, func(m store.Machine) bool { return m.Updating && m.Slots == 2 })
	second, _ := v.st.Add(store.Task{Source: src, Text: "Come in automatic", Machine: "desk", Start: store.Auto})
	for n := claims.n.Load(); claims.n.Load() < n+3; {
		time.Sleep(20 * time.Millisecond)
	}
	if got, _ := v.st.Get(second.ID); got.State != store.Queued {
		t.Fatalf("the outdated desk took the automatic task: %s", got.State)
	}
	if u.count() != 0 {
		t.Fatal("the desk updated with a task running")
	}

	os.WriteFile(release, nil, 0o644)
	select {
	case <-u.done:
	case <-time.After(20 * time.Second):
		t.Fatal("the desk never updated once its task ended")
	}
	u.mu.Lock()
	asked, seen := u.asked[0], u.seen[0]
	u.mu.Unlock()
	if asked != "v2" || seen[first.ID] == store.Running || seen[first.ID] == store.Queued || seen[second.ID] != store.Queued {
		t.Fatalf("the desk updated to %s with the tasks %v", asked, seen)
	}
	got := waitState(t, v.st, second.ID, func(t store.Task) bool { return t.State != store.Queued && t.State != store.Running })
	if got.Worker == "" || got.State == store.Failed || got.State == store.Cancelled {
		t.Fatalf("once updated, the desk's automatic task is %s: %q", got.State, got.Error)
	}
	waitMachine(t, v.st, func(m store.Machine) bool { return !m.Updating })
}

func TestAnOutdatedComputerTakesTasksPastTheHoldAndUpdatesOnceFree(t *testing.T) {
	v := twoVersions(t, "1h")
	src, w, release := slowWorker(t, v.url, v.token)
	w.Slots, w.Version, w.Platform, w.Wait = 2, "v1", runtime.GOOS+"/"+runtime.GOARCH, 200*time.Millisecond
	first, _ := v.st.Add(store.Task{Source: src, Text: "Run long", Machine: "desk"})
	u := &updates{done: make(chan struct{}, 1)}
	w.Update = u.hook(w, v.st)
	run(t, w)
	if got := waitState(t, v.st, first.ID, func(t store.Task) bool { return t.State == store.Running }); got.State != store.Running {
		t.Fatalf("the first task did not start: %s", got.State)
	}
	v.to("v2")
	waitMachine(t, v.st, func(m store.Machine) bool { return m.Updating })
	second, _ := v.st.Add(store.Task{Source: src, Text: "Come in automatic", Machine: "desk", Start: store.Auto})
	v.clock.add(59 * time.Minute)
	time.Sleep(time.Second)
	if got, _ := v.st.Get(second.ID); got.State != store.Queued {
		t.Fatalf("within the hold the desk took the task: %s", got.State)
	}

	v.clock.add(2 * time.Minute)
	if got := waitState(t, v.st, second.ID, func(t store.Task) bool { return t.State == store.Running }); got.State != store.Running {
		t.Fatalf("past the hold the desk did not take the task: %s", got.State)
	}
	if u.count() != 0 {
		t.Fatal("the desk updated with tasks running")
	}
	os.WriteFile(release, nil, 0o644)
	select {
	case <-u.done:
	case <-time.After(20 * time.Second):
		t.Fatal("the desk never updated once free")
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if s := u.seen[0]; s[first.ID] == store.Running || s[second.ID] == store.Running {
		t.Errorf("the desk updated with the tasks %v", s)
	}
}

func TestAnOutdatedComputerUpdatesBeforeItsFirstTask(t *testing.T) {
	v := twoVersions(t, "")
	v.to("v2")
	src, w, release := slowWorker(t, v.url, v.token)
	os.WriteFile(release, nil, 0o644)
	w.Version, w.Platform, w.Wait = "v1", runtime.GOOS+"/"+runtime.GOARCH, 200*time.Millisecond
	task, _ := v.st.Add(store.Task{Source: src, Text: "Wait for the update", Machine: "desk", Start: store.Auto})
	claims := &claimCounter{after: -1}
	w.Client.HTTP = &http.Client{Transport: claims}
	var atClaim int32
	var state store.State
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w.Update = func(context.Context, string) error {
		atClaim = claims.n.Load()
		got, _ := v.st.Get(task.ID)
		state = got.State
		cancel()
		return nil
	}
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("the outdated desk did not update")
	}
	if atClaim != 1 || state != store.Queued {
		t.Errorf("the desk updated after %d claims, with its task %s", atClaim, state)
	}
}
