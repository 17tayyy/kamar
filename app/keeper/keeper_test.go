package keeper

import (
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
)

// worker is kamar worker as a test runs it: it runs tasks until they end, stops once they end when drained, and
// stops at once, cancelling them, when terminated or killed.
type worker struct {
	mu       sync.Mutex
	tasks    int
	draining bool
	done     chan struct{}
	stopped  bool
	asked    []string
	noDrain  bool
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
	return Report{Running: !w.stopped, Tasks: w.tasks, Draining: w.draining}, nil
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

func (w *worker) Terminate() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.asked = append(w.asked, "terminate")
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
	if n, _ := k.AfterDrain(func() { close(updated) }); n != 2 {
		t.Errorf("asked again, the keeper waits for %d tasks", n)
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

func TestAnUpdateSaysWhenTheWorkerCannotDrain(t *testing.T) {
	w := &worker{tasks: 1, noDrain: true}
	k := running(t, w)
	if _, err := k.AfterDrain(func() { t.Error("updated") }); err == nil {
		t.Fatal("an old kamar worker, which cannot drain, did not stop the wait")
	}
	if on, _, draining, _ := k.State(); !on || draining {
		t.Errorf("after a drain that failed, running %v, draining %v", on, draining)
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
	if on, _, _, _ := k.State(); !on || slices.Contains(w.said(), "terminate") {
		t.Fatalf("kamar worker stopped before the user said so: %v", w.said())
	}
	if err := k.Stop(true); err != nil {
		t.Fatal(err)
	}
	if on, _, _, _ := k.State(); on {
		t.Error("forced, kamar worker kept running")
	}
	if said := w.said(); !slices.Contains(said, "terminate") || slices.Contains(said, "kill") {
		t.Errorf("forced, the keeper %v", said)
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

func (s *stubborn) Terminate() error { return nil }

func TestShutdownKillsAWorkerThatDoesNotStop(t *testing.T) {
	w := &stubborn{}
	k := &Keeper{Host: w, Grace: 50 * time.Millisecond, Again: time.Hour}
	k.Start()
	k.Shutdown()
	if on, _, _, _ := k.State(); on || !slices.Contains(w.said(), "kill") {
		t.Errorf("a kamar worker that did not stop: running %v, %v", on, w.said())
	}
}
