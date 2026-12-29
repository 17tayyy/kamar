package keeper

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/17tayyy/kamar/app/words"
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
	// follows are the processes that follow it, and noFollow that kamar is too old for it.
	follows  []*follow
	noFollow bool
	// outrun, when set, is that a service starts one while the keeper starts its own, which fails once it closes.
	outrun chan struct{}
	// starting is how many times more it is asked to stop in vain, as it does not say yet which its process is.
	starting int
	// notReady is why the app cannot run its own.
	notReady string
}

func (w *worker) Ready() string { return w.notReady }

func (w *worker) Start() (Process, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.started++
	if w.outrun != nil {
		return late{w}, nil
	}
	w.done, w.stopped, w.draining = make(chan struct{}), false, false
	return proc{w}, nil
}

func (w *worker) Follow() (Process, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	f := &follow{w: w, done: w.done, cut: make(chan struct{})}
	if w.noFollow {
		close(f.cut)
	}
	w.follows = append(w.follows, f)
	return f, nil
}

func (w *worker) Hold() (Process, error) {
	return &follow{w: w, cut: make(chan struct{})}, nil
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
	if w.starting > 0 {
		w.starting--
		return nil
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

// late is the keeper's kamar worker, which ends as it finds the one of the service.
type late struct{ w *worker }

func (l late) Wait() error {
	<-l.w.outrun
	l.w.mu.Lock()
	defer l.w.mu.Unlock()
	l.w.done, l.w.stopped = make(chan struct{}), false
	return errors.New("exit status 1")
}

func (l late) Kill() error { return nil }

// follow is a process that follows the worker, as a wsl.exe that keeps WSL on: cut, it leaves the worker running.
type follow struct {
	w         *worker
	done, cut chan struct{}
}

func (f *follow) Wait() error {
	select {
	case <-f.done:
		return nil
	case <-f.cut:
		return errors.New("exit status 1")
	}
}

func (f *follow) Kill() error {
	f.w.mu.Lock()
	defer f.w.mu.Unlock()
	if f.open() {
		close(f.cut)
	}
	return nil
}

func (f *follow) open() bool {
	select {
	case <-f.done:
		return false
	case <-f.cut:
		return false
	default:
		return true
	}
}

// followed is how many processes follow the worker now, and how many did in all.
func (w *worker) followed() (now, all int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, f := range w.follows {
		if f.open() {
			now++
		}
	}
	return now, len(w.follows)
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

func within(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal(what)
		}
	}
}

func (w *worker) isFollowed() bool { now, _ := w.followed(); return now == 1 }

// left says that the app neither stopped the worker nor asked it to.
func (w *worker) left(t *testing.T) {
	t.Helper()
	for _, asked := range []string{"drain", "cancel", "terminate", "kill"} {
		if slices.Contains(w.said(), asked) {
			t.Errorf("the app stopped a kamar worker that is not its own: %v", w.said())
		}
	}
}

// Windows turns WSL off, and the service with it, when no wsl.exe runs: the app keeps one while a worker of a service runs.
func TestTheAppFollowsAKamarWorkerThatRunsOnItsOwn(t *testing.T) {
	for name, end := range map[string]func(*Keeper){
		"the user stops using the computer": func(k *Keeper) {
			if err := k.Stop(true); !errors.Is(err, ErrAlone) {
				t.Errorf("stopping it from the app = %v", err)
			}
		},
		"the app quits": (*Keeper).Shutdown,
	} {
		t.Run(name, func(t *testing.T) {
			w := alone(1)
			k := &Keeper{Host: w, Grace: time.Second, Again: 10 * time.Millisecond}
			k.Start()
			within(t, "nothing keeps WSL on while it runs", w.isFollowed)
			k.Start()
			time.Sleep(50 * time.Millisecond)
			if now, all := w.followed(); now != 1 || all != 1 {
				t.Errorf("%d processes follow it, of %d", now, all)
			}
			if on, problem, _, _ := k.State(); on || problem != ErrAlone.Error() || w.starts() != 0 {
				t.Errorf("with one running, the app started %d: running %v, %q", w.starts(), on, problem)
			}
			if n, err := k.Tasks(); n != 1 || err != nil {
				t.Errorf("the app says it runs %d tasks, %v", n, err)
			}
			end(k)
			time.Sleep(50 * time.Millisecond)
			if now, all := w.followed(); now != 0 || all != 1 || w.starts() != 0 {
				t.Errorf("then %d processes follow it, of %d, and the app started %d", now, all, w.starts())
			}
			w.left(t)
		})
	}
}

func TestTheAppRunsKamarWorkerOnceTheOneOnItsOwnEnds(t *testing.T) {
	w := alone(1)
	k := &Keeper{Host: w, Grace: time.Second, Again: time.Hour}
	defer k.Shutdown()
	k.Start()
	within(t, "nothing follows it", w.isFollowed)
	w.left(t)
	w.mu.Lock()
	w.stop()
	w.mu.Unlock()
	within(t, "once it ended, the app did not run kamar worker", func() bool { on, _, _, _ := k.State(); return on })
	if _, problem, _, _ := k.State(); problem != "" || w.starts() != 1 {
		t.Errorf("the app started kamar worker %d times: %q", w.starts(), problem)
	}
}

// The server no longer takes the connection of the one that runs: what its task ended with would be lost, and one the
// app only asked once, as it starts, would run on with it for good.
func TestWithANewConnectionTheAppStopsTheKamarWorkerOfTheOldOne(t *testing.T) {
	for name, c := range map[string]struct{ tasks, starting int }{
		"with a task under way": {tasks: 1},
		"as it starts":          {starting: 3},
	} {
		for _, follows := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, followed before %v", name, follows), func(t *testing.T) {
				w := alone(c.tasks)
				w.starting = c.starting
				k := &Keeper{Host: w, Grace: time.Second, Again: 10 * time.Millisecond}
				defer k.Shutdown()
				if follows {
					k.Start()
					within(t, "nothing follows it", w.isFollowed)
				}
				renewed := make(chan struct{})
				go func() { k.Renew(); close(renewed) }()
				within(t, "the app did not run kamar worker with the new connection", func() bool { on, _, _, _ := k.State(); return on })
				select {
				case <-renewed:
				case <-time.After(5 * time.Second):
					t.Fatal("the app goes on stopping it")
				}
				time.Sleep(50 * time.Millisecond)
				var stops int
				for _, asked := range w.said() {
					switch asked {
					case "terminate":
						stops++
					case "cancel", "drain", "kill":
						t.Errorf("the app asked it to %s", asked)
					}
				}
				if on, problem, _, _ := k.State(); !on || problem != "" || stops != c.starting+1 || w.starts() != 1 {
					t.Errorf("it asked to stop %d times and started %d: running %v, %q", stops, w.starts(), on, problem)
				}
			})
		}
	}
}

// The shell of the app may not find Claude Code when the service, which has the PATH of the one that joined, does.
func TestTheAppFollowsAKamarWorkerWhereItCannotRunItsOwn(t *testing.T) {
	w := alone(1)
	w.notReady = "Claude Code is not installed in WSL"
	k := &Keeper{Host: w, Grace: time.Second, Again: 10 * time.Millisecond}
	defer k.Shutdown()
	k.Start()
	within(t, "nothing follows it", w.isFollowed)
	if _, problem, _, _ := k.State(); problem != ErrAlone.Error() {
		t.Errorf("the app says %q", problem)
	}
	k.Renew()
	within(t, "it ended, and the app does not say why it runs none", func() bool { _, problem, _, _ := k.State(); return problem == w.notReady })
	if !slices.Contains(w.said(), "terminate") || w.starts() != 0 {
		t.Errorf("with a new connection, the app asked %v and started %d", w.said(), w.starts())
	}
}

// windows is a computer whose WSL turns off 15s after the last wsl.exe ends, and the kamar worker of its service with it.
// The service starts it 8s after WSL turns on, and 30s after it ends. The app cannot run its own there.
type windows struct {
	mu      sync.Mutex
	service bool
	on      bool
	// open is how many wsl.exe run, and offs how many times WSL turned off.
	open, offs  int
	idle, start *time.Timer
	// worker closes as the kamar worker of the service ends; nil when none runs.
	worker chan struct{}
}

// wsl is a wsl.exe that starts, and turns WSL on; the lock is held.
func (w *windows) wsl() {
	if !w.on {
		w.on = true
		w.starts(8 * time.Second)
	}
	w.rests()
}

func (w *windows) rests() {
	if w.idle != nil {
		w.idle.Stop()
	}
	if w.open > 0 {
		return
	}
	w.idle = time.AfterFunc(15*time.Second, func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.open > 0 {
			return
		}
		w.on = false
		w.offs++
		w.ends()
		if w.start != nil {
			w.start.Stop()
		}
	})
}

func (w *windows) starts(after time.Duration) {
	if !w.service {
		return
	}
	w.start = time.AfterFunc(after, func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.worker = make(chan struct{})
	})
}

func (w *windows) ends() {
	if w.worker != nil {
		close(w.worker)
		w.worker = nil
	}
}

func (w *windows) Ready() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.wsl()
	return "Claude Code is not installed in WSL"
}

func (w *windows) Start() (Process, error) {
	return nil, errors.New("Claude Code is not installed in WSL")
}

func (w *windows) State() (Report, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.wsl()
	return Report{Running: w.worker != nil}, nil
}

func (w *windows) Drain() (Report, error) { return w.State() }

func (w *windows) Terminate(bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.wsl()
	if w.worker != nil {
		w.ends()
		w.starts(30 * time.Second)
	}
	return nil
}

func (w *windows) Follow() (Process, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.wsl()
	if w.worker == nil {
		return nil, errors.New("none runs")
	}
	w.open++
	return &wslExe{w: w, ends: w.worker, cut: make(chan struct{})}, nil
}

func (w *windows) Hold() (Process, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.wsl()
	w.open++
	return &wslExe{w: w, cut: make(chan struct{})}, nil
}

type wslExe struct {
	w         *windows
	ends, cut chan struct{}
}

func (p *wslExe) Wait() error {
	select {
	case <-p.ends:
	case <-p.cut:
	}
	p.w.mu.Lock()
	defer p.w.mu.Unlock()
	p.w.open--
	p.w.rests()
	return nil
}

func (p *wslExe) Kill() error { close(p.cut); return nil }

func (w *windows) is() (runs bool, open, offs int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.worker != nil, w.open, w.offs
}

// Only the service finds Claude Code: until it starts kamar worker nothing runs in WSL, which would turn off before.
func TestTheAppKeepsWSLOnUntilTheServiceStartsKamarWorker(t *testing.T) {
	for name, does := range map[string]func(*Keeper, *windows){
		"the computer connects again": func(k *Keeper, w *windows) {
			_, _ = w.State()
			time.Sleep(10 * time.Second)
			if runs, _, _ := w.is(); !runs {
				t.Fatal("the service runs none")
			}
			if err := k.MakeWay(); err != nil {
				t.Error(err)
			}
			k.Renew()
		},
		"the app starts, with WSL off": func(k *Keeper, _ *windows) { k.Start() },
		"the one it follows fails": func(k *Keeper, w *windows) {
			k.Start()
			time.Sleep(time.Minute)
			_ = w.Terminate(false)
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := &windows{service: true}
				k := &Keeper{Host: w}
				does(k, w)
				for _, later := range []time.Duration{45 * time.Second, time.Hour} {
					time.Sleep(later)
					runs, open, offs := w.is()
					if _, problem, _, _ := k.State(); !runs || open != 1 || offs != 0 || problem != ErrAlone.Error() {
						t.Errorf("%s later it runs: %v; %d wsl.exe run, WSL turned off %d times, and the app says %q", later, runs, open, offs, problem)
					}
				}
				k.Shutdown()
				time.Sleep(2 * time.Minute)
				if _, open, _ := w.is(); open != 0 {
					t.Errorf("the app quit, and %d wsl.exe run", open)
				}
			})
		})
	}
}

func TestWithNoServiceTheAppLetsWSLTurnOffAndLooksAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := &windows{}
		k := &Keeper{Host: w}
		k.Start()
		time.Sleep(50 * time.Second)
		k.Start()
		if _, open, offs := w.is(); open != 1 || offs != 0 {
			t.Errorf("as it looks for one, %d wsl.exe run and WSL turned off %d times", open, offs)
		}
		time.Sleep(90 * time.Second)
		if _, open, offs := w.is(); open != 0 || offs != 1 {
			t.Errorf("with none, %d wsl.exe run and WSL turned off %d times", open, offs)
		}
		w.mu.Lock()
		w.service = true
		w.mu.Unlock()
		time.Sleep(2 * time.Minute)
		if runs, open, _ := w.is(); !runs || open != 1 {
			t.Errorf("with a service since, it runs: %v, and %d wsl.exe", runs, open)
		}
		k.Shutdown()
		time.Sleep(2 * time.Minute)

		w = &windows{}
		k = &Keeper{Host: w}
		k.Start()
		time.Sleep(time.Second)
		if err := k.Stop(false); err != nil {
			t.Error(err)
		}
		time.Sleep(5 * time.Second)
		if _, open, _ := w.is(); open != 0 {
			t.Errorf("the user stopped using the computer, and %d wsl.exe run", open)
		}
	})
}

func TestTheKamarWorkerOnItsOwnMakesWayForANewConnection(t *testing.T) {
	w := alone(1)
	w.starting = 2
	k := &Keeper{Host: w, Grace: time.Second, Again: 10 * time.Millisecond}
	if err := k.MakeWay(); err != nil || k.isAlone() {
		t.Errorf("it runs still: %v", err)
	}
	if said := w.said(); slices.Contains(said, "cancel") || !slices.Contains(said, "terminate") || w.starts() != 0 {
		t.Errorf("the app asked %v and started %d", said, w.starts())
	}
	if err := k.MakeWay(); err != nil {
		t.Errorf("with none: %v", err)
	}
	w = alone(1)
	w.starting = 1 << 30
	k = &Keeper{Host: w, Grace: 50 * time.Millisecond, Again: 10 * time.Millisecond}
	if err := k.MakeWay(); err == nil {
		t.Error("one that does not stop, and the app does not say so")
	}
}

func TestQuittingTheAppEndsItsAskingTheOldKamarWorkerToStop(t *testing.T) {
	w := alone(1)
	w.starting = 1 << 30
	k := &Keeper{Host: w, Grace: time.Second, Again: 10 * time.Millisecond}
	renewed := make(chan struct{})
	go func() { k.Renew(); close(renewed) }()
	within(t, "the app does not stop it", func() bool { return slices.Contains(w.said(), "terminate") })
	k.Shutdown()
	select {
	case <-renewed:
	case <-time.After(5 * time.Second):
		t.Fatal("the app quit, and goes on stopping it")
	}
}

// As the app starts over to update itself WSL may turn off: it waits for the tasks, whoever started kamar worker.
func TestAnUpdateWaitsForTheTasksOfAWorkerOnItsOwn(t *testing.T) {
	w := alone(1)
	k := &Keeper{Host: w, Grace: time.Second, Again: 10 * time.Millisecond}
	k.Start()
	within(t, "nothing follows it", w.isFollowed)
	updated := make(chan struct{})
	if n, err := k.AfterDrain(func() { close(updated) }); err != nil || n != 1 {
		t.Fatalf("AfterDrain = %d, %v", n, err)
	}
	// Cut, what follows it says nothing of its tasks.
	w.mu.Lock()
	first := w.follows[0]
	w.mu.Unlock()
	_ = first.Kill()
	within(t, "cut, nothing follows it again", func() bool { now, all := w.followed(); return now == 1 && all == 2 })
	select {
	case <-updated:
		t.Fatal("the app updated before its task ended")
	case <-time.After(50 * time.Millisecond):
	}
	w.end()
	select {
	case <-updated:
	case <-time.After(5 * time.Second):
		t.Fatal("the app did not update once its task ended")
	}
	if w.starts() != 0 {
		t.Errorf("the app started %d kamar worker as it updated", w.starts())
	}
}

func TestAnOldKamarThatCannotBeFollowedIsAskedAgain(t *testing.T) {
	w := alone(0)
	w.noFollow = true
	k := &Keeper{Host: w, Grace: time.Second, Again: 10 * time.Millisecond}
	defer k.Shutdown()
	k.Start()
	within(t, "the app looked only once whether it runs", func() bool { _, all := w.followed(); return all > 2 })
	if w.starts() != 0 {
		t.Fatalf("the app started %d next to it", w.starts())
	}
	w.left(t)
	w.mu.Lock()
	w.stop()
	w.mu.Unlock()
	within(t, "once it ended, the app did not run kamar worker", func() bool { on, _, _, _ := k.State(); return on })
}

// As the computer starts, the app and the service start kamar worker at once. When the service's is first, the keeper's
// ends, and WSL turns off unless the app follows the other one at once.
func TestTheAppFollowsAKamarWorkerThatStartedBeforeItsOwn(t *testing.T) {
	w := &worker{tasks: 1, outrun: make(chan struct{})}
	// With the waits of the app: a minute after a short run.
	k := &Keeper{Host: w}
	k.Start()
	if on, _, _, _ := k.State(); !on || w.starts() != 1 {
		t.Fatalf("with none running yet, the app started %d", w.starts())
	}
	close(w.outrun)
	within(t, "the app does not follow the one that started first", w.isFollowed)
	if on, problem, _, _ := k.State(); on || problem != ErrAlone.Error() || w.starts() != 1 {
		t.Errorf("the app started %d: running %v, %q", w.starts(), on, problem)
	}
	k.Shutdown()
	if now, _ := w.followed(); now != 0 {
		t.Error("the app quit, and follows it still")
	}
	w.left(t)
}

func TestAnUpdateWaitsForAKamarWorkerThatStartedBeforeItsOwn(t *testing.T) {
	w := &worker{tasks: 1, outrun: make(chan struct{})}
	k := &Keeper{Host: w}
	k.Start()
	updated := make(chan struct{})
	if _, err := k.AfterDrain(func() { close(updated) }); err != nil {
		t.Fatal(err)
	}
	// The ask went to the one that ends now.
	w.mu.Lock()
	w.draining = false
	w.mu.Unlock()
	close(w.outrun)
	within(t, "the app does not follow the one that started first", w.isFollowed)
	within(t, "the app did not ask it to end its tasks", func() bool { w.mu.Lock(); defer w.mu.Unlock(); return w.draining })
	select {
	case <-updated:
		t.Fatal("the app updated before the task ended")
	case <-time.After(50 * time.Millisecond):
	}
	w.end()
	select {
	case <-updated:
	case <-time.After(5 * time.Second):
		t.Fatal("the app did not update once the task ended")
	}
}

func TestQuittingSaysWhatBecomesOfTheTasks(t *testing.T) {
	const (
		goesOn = "in a kamar worker that runs without the app. If you quit, "
		sigue  = "en un kamar worker que corre sin la app. Si sales, "
	)
	for name, c := range map[string]struct {
		w               *worker
		lang            words.Lang
		message, button string
	}{
		"its own":                      {&worker{tasks: 2}, words.English, "This computer has 2 pieces of work under way. If you quit, they stop and are cancelled.", "Quit and cancel them"},
		"its own, with a task":         {&worker{tasks: 1}, words.English, "This computer has a piece of work under way. If you quit, it stops and is cancelled.", "Quit and cancel it"},
		"its own, that cannot say":     {&worker{noState: true}, words.English, "Kamar cannot tell whether this computer has work under way. If you quit, any it has stops and is cancelled.", "Quit anyway"},
		"its own, with none":           {&worker{}, words.English, "", ""},
		"on its own":                   {alone(2), words.English, "This computer has 2 pieces of work under way, " + goesOn + "they go on only while WSL is on", "Quit Kamar"},
		"on its own, with a task":      {alone(1), words.English, "This computer has a piece of work under way, " + goesOn + "it goes on only while WSL is on", "Quit Kamar"},
		"on its own, with none":        {alone(0), words.English, "", ""},
		"on its own, and says nothing": {alone(1), words.English, "Kamar cannot tell whether this computer has work under way, " + goesOn + "any it has goes on only while WSL is on", "Quit Kamar"},
		"on its own, in Spanish":       {alone(2), words.Spanish, "Este ordenador tiene 2 trabajos en marcha, " + sigue + "siguen solo mientras WSL esté encendido", "Salir de Kamar"},
	} {
		t.Run(name, func(t *testing.T) {
			k := &Keeper{Host: c.w, Grace: time.Second}
			k.Start()
			defer k.Shutdown()
			if strings.Contains(name, "says nothing") {
				c.w.mu.Lock()
				c.w.noState = true
				c.w.mu.Unlock()
			}
			message, button := k.Quitting(c.lang)
			if button != c.button || !strings.HasPrefix(message, c.message) || c.message == "" && message != "" {
				t.Errorf("the app says %q, and %q quits", message, button)
			}
			if strings.HasPrefix(name, "on its own") && strings.Contains(message, "cancel") {
				t.Errorf("quitting cancels no task of it, and the app says %q", message)
			}
		})
	}
}
