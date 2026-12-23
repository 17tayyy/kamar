package keeper

import (
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
)

// worker is kamar worker as a test runs it: it runs tasks until they end, stops once they end when drained, and
// stops at once when terminated or killed: with its tasks cancelled when told to cancel them, or else cut.
type worker struct {
	mu       sync.Mutex
	tasks    int
	draining bool
	done     chan struct{}
	stopped  bool
	asked    []string
	noDrain  bool
	noState  bool
	started  int
}

func (w *worker) Ready() string { return "" }

func (w *worker) Start() (Process, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.started++
	w.done, w.stopped, w.draining = make(chan struct{}), false, false
	return proc{w}, nil
}

func (w *worker) State() (Report, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.asked = append(w.asked, "state")
	if w.noState {
		return Report{}, errors.New(`unknown command "state" for "kamar worker"`)
	}
	return Report{Running: w.done != nil && !w.stopped, Tasks: w.tasks, Draining: w.draining}, nil
}

func (w *worker) Drain() (Report, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.asked = append(w.asked, "drain")
	if w.noDrain {
		return Report{}, errors.New(`unknown command "drain" for "kamar worker"`)
	}
	w.draining = true
	if w.tasks == 0 {
		w.stop()
	}
	return Report{Running: true, Tasks: w.tasks, Draining: true}, nil
}

func (w *worker) Terminate(cancel bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if cancel {
		w.asked = append(w.asked, "cancel")
	} else {
		w.asked = append(w.asked, "terminate")
	}
	w.stop()
	return nil
}

// end ends one of its tasks.
func (w *worker) end() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.tasks--
	if w.draining && w.tasks == 0 {
		w.stop()
	}
}

func (w *worker) stop() {
	if !w.stopped {
		w.stopped = true
		close(w.done)
	}
}

func (w *worker) said() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.asked)
}

type proc struct{ w *worker }

func (p proc) Wait() error {
	p.w.mu.Lock()
	done := p.w.done
	p.w.mu.Unlock()
	<-done
	return nil
}

func (p proc) Kill() error {
	p.w.mu.Lock()
	defer p.w.mu.Unlock()
	p.w.asked = append(p.w.asked, "kill")
	p.w.stop()
	return nil
}

func running(t *testing.T, w *worker) *Keeper {
	t.Helper()
	k := &Keeper{Host: w, Grace: time.Second, Again: time.Hour}
	k.Start()
	if on, _, _, _ := k.State(); !on {
		t.Fatal("kamar worker did not start")
	}
	return k
}

func TestAnUpdateWaitsForTheTasksToEnd(t *testing.T) {
	w := &worker{tasks: 2}
	k := running(t, w)
	updated := make(chan struct{})
	n, err := k.AfterDrain(func() { close(updated) })
	if err != nil || n != 2 {
		t.Fatalf("AfterDrain = %d, %v", n, err)
	}
	if _, _, draining, waiting := k.State(); !draining || waiting != 2 {
		t.Errorf("while waiting the keeper says draining %v, for %d tasks", draining, waiting)
	}
	w.end()
	select {
	case <-updated:
		t.Fatal("the app updated before kamar worker's tasks ended")
	case <-time.After(100 * time.Millisecond):
	}
	if n, _ := k.AfterDrain(func() { close(updated) }); n != 1 {
		t.Errorf("asked again with one task left, the keeper waits for %d tasks", n)
	}
	if _, _, _, waiting := k.State(); waiting != 1 {
		t.Errorf("with one task left, the keeper says it waits for %d", waiting)
	}
	w.end()
	select {
	case <-updated:
	case <-time.After(5 * time.Second):
		t.Fatal("the app did not update once kamar worker's tasks ended")
	}
	if said := w.said(); slices.Contains(said, "terminate") || slices.Contains(said, "kill") {
		t.Errorf("updating, the app cut kamar worker short: %v", said)
	}
	if w.started != 1 {
		t.Errorf("kamar worker started %d times while the app updated", w.started)
	}
}

func TestAnUpdateWithNoTasksGoesAhead(t *testing.T) {
	w := &worker{}
	k := running(t, w)
	updated := make(chan struct{})
	if n, err := k.AfterDrain(func() { close(updated) }); err != nil || n != 0 {
		t.Fatalf("AfterDrain = %d, %v", n, err)
	}
	select {
	case <-updated:
	case <-time.After(5 * time.Second):
		t.Fatal("with no tasks the app did not update")
	}

	idle := &Keeper{Host: &worker{}}
	updated = make(chan struct{})
	if n, err := idle.AfterDrain(func() { close(updated) }); err != nil || n != 0 {
		t.Fatalf("with no kamar worker, AfterDrain = %d, %v", n, err)
	}
	select {
	case <-updated:
	case <-time.After(5 * time.Second):
		t.Fatal("with no kamar worker the app did not update")
	}
}

func TestAnUpdateWaitsForAWorkerThatCannotDrainYet(t *testing.T) {
	w := &worker{tasks: 1, noDrain: true, noState: true}
	k := running(t, w)
	k.DrainAgain = 20 * time.Millisecond
	updated := make(chan struct{})
	if _, err := k.AfterDrain(func() { close(updated) }); err == nil {
		t.Fatal("an old kamar worker, which cannot drain, did not say so")
	}
	if _, err := k.AfterDrain(func() { close(updated) }); err == nil {
		t.Error("asked again, the keeper did not say kamar worker has not taken the drain yet")
	}
	if on, _, draining, waiting := k.State(); !on || !draining || waiting != -1 {
		t.Errorf("waiting for an old kamar worker: running %v, draining %v, waiting %d", on, draining, waiting)
	}
	select {
	case <-updated:
		t.Fatal("the app updated, cancelling the task of a kamar worker that could not drain")
	case <-time.After(200 * time.Millisecond):
	}
	// kamar worker updates itself once it runs no task, and the new one drains.
	w.mu.Lock()
	w.noDrain, w.noState = false, false
	w.mu.Unlock()
	deadline := time.Now().Add(5 * time.Second)
	for _, _, _, waiting := k.State(); waiting != 1; _, _, _, waiting = k.State() {
		if time.Now().After(deadline) {
			t.Fatalf("once kamar worker drains, the keeper waits for %d tasks", waiting)
		}
		time.Sleep(10 * time.Millisecond)
	}
	w.end()
	select {
	case <-updated:
	case <-time.After(5 * time.Second):
		t.Fatal("the app did not update once kamar worker drained")
	}
	if said := w.said(); slices.Contains(said, "terminate") || slices.Contains(said, "kill") {
		t.Errorf("updating, the app cut kamar worker short: %v", said)
	}
}

func TestStoppingByHandWhenTheWorkerCannotSaySaysSoFirst(t *testing.T) {
	w := &worker{tasks: 1, noState: true}
	k := running(t, w)
	var busy Busy
	if err := k.Stop(false); !errors.As(err, &busy) || !busy.Unknown {
		t.Fatalf("stopping a kamar worker that cannot say what it runs = %v", err)
	}
	if on, _, _, _ := k.State(); !on {
		t.Error("kamar worker stopped before the user said so")
	}
}

func TestStoppingByHandWithTasksSaysSoFirst(t *testing.T) {
	w := &worker{tasks: 2}
	k := running(t, w)
	err := k.Stop(false)
	var busy Busy
	if !errors.As(err, &busy) || busy.Tasks != 2 || err.Error() != "kamar worker is running 2 tasks here: stopping it now cancels them" {
		t.Fatalf("stopping with tasks = %v", err)
	}
	if on, _, _, _ := k.State(); !on || slices.Contains(w.said(), "terminate") || slices.Contains(w.said(), "cancel") {
		t.Fatalf("kamar worker stopped before the user said so: %v", w.said())
	}
	if err := k.Stop(true); err != nil {
		t.Fatal(err)
	}
	if on, _, _, _ := k.State(); on {
		t.Error("forced, kamar worker kept running")
	}
	// The user said to cancel the tasks: they end cancelled, not cut to go on once the computer runs tasks again.
	if said := w.said(); !slices.Contains(said, "cancel") || slices.Contains(said, "terminate") || slices.Contains(said, "kill") {
		t.Errorf("forced, the keeper %v", said)
	}
}

// Quitting the app, as Windows does when it shuts down or restarts, stops kamar worker with its tasks cut, to go on
// here once the app runs it again: the user did not say to cancel them.
func TestShutdownLeavesTheTasksToGoOn(t *testing.T) {
	w := &worker{tasks: 1}
	k := running(t, w)
	k.Shutdown()
	if on, _, _, _ := k.State(); on {
		t.Error("kamar worker kept running as the app quit")
	}
	if said := w.said(); !slices.Contains(said, "terminate") || slices.Contains(said, "cancel") || slices.Contains(said, "kill") {
		t.Errorf("as the app quit, the keeper %v", said)
	}
}

func TestStoppingByHandWithNoTasks(t *testing.T) {
	w := &worker{}
	k := running(t, w)
	if err := k.Stop(false); err != nil {
		t.Fatal(err)
	}
	if on, _, _, _ := k.State(); on {
		t.Error("kamar worker kept running")
	}
}

type stubborn struct{ worker }

func (s *stubborn) Terminate(bool) error { return nil }

func TestShutdownKillsAWorkerThatDoesNotStop(t *testing.T) {
	w := &stubborn{}
	k := &Keeper{Host: w, Grace: 50 * time.Millisecond, Again: time.Hour}
	k.Start()
	k.Shutdown()
	if on, _, _, _ := k.State(); on || !slices.Contains(w.said(), "kill") {
		t.Errorf("a kamar worker that did not stop: running %v, %v", on, w.said())
	}
}

// alone is a kamar worker that runs in WSL on its own, as the service that kamar worker join leaves does.
func alone(tasks int) *worker { return &worker{tasks: tasks, done: make(chan struct{})} }

func (w *worker) starts() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.started
}

func TestTheAppLeavesAKamarWorkerThatRunsOnItsOwn(t *testing.T) {
	w := alone(1)
	k := &Keeper{Host: w, Grace: time.Second, Again: 20 * time.Millisecond}
	k.Start()
	time.Sleep(100 * time.Millisecond)
	if on, problem, _, _ := k.State(); on || problem != ErrAlone.Error() || w.starts() != 0 {
		t.Fatalf("with one running, the app started %d: running %v, %q", w.starts(), on, problem)
	}
	updated := make(chan struct{})
	if n, err := k.AfterDrain(func() { close(updated) }); err != nil || n != 0 {
		t.Fatalf("AfterDrain = %d, %v", n, err)
	}
	select {
	case <-updated:
	case <-time.After(5 * time.Second):
		t.Fatal("the app waited to update for a kamar worker that its update does not stop")
	}
	if err := k.Stop(true); !errors.Is(err, ErrAlone) {
		t.Errorf("stopping it from the app = %v", err)
	}
	k.Shutdown()
	for _, asked := range []string{"drain", "cancel", "terminate", "kill"} {
		if slices.Contains(w.said(), asked) {
			t.Errorf("the app stopped a kamar worker that is not its own: %v", w.said())
		}
	}
}

func TestTheAppRunsKamarWorkerOnceTheOneOnItsOwnEnds(t *testing.T) {
	w := alone(1)
	k := &Keeper{Host: w, Grace: time.Second, Again: 20 * time.Millisecond}
	defer k.Shutdown()
	// Connected again, the one that runs has the connection of before: it ends its task and stops.
	k.Renew()
	if !slices.Contains(w.said(), "drain") || w.starts() != 0 {
		t.Fatalf("with a new connection, the app asked %v and started %d", w.said(), w.starts())
	}
	w.end()
	deadline := time.Now().Add(5 * time.Second)
	for on, _, _, _ := k.State(); !on; on, _, _, _ = k.State() {
		if time.Now().After(deadline) {
			t.Fatal("once it ended, the app did not run kamar worker")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, problem, _, _ := k.State(); problem != "" || w.starts() != 1 {
		t.Errorf("the app started kamar worker %d times: %q", w.starts(), problem)
	}
}
