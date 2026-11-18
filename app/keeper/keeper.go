// Package keeper keeps kamar worker running for the desktop app, for as long as the user wants this computer to run
// tasks, and stops it without cutting the tasks it runs short unless the user says so.
package keeper

import (
	"fmt"
	"sync"
	"time"
)

// Host runs kamar worker: on Windows, in WSL.
type Host interface {
	// Ready says why kamar worker cannot run, or nothing when it can.
	Ready() string
	Start() (Process, error)
	// State is what kamar worker running here says of itself, as kamar worker state prints it.
	State() (Report, error)
	// Drain has it take no new tasks and stop once those it runs end, as kamar worker drain does.
	Drain() (Report, error)
	// Terminate asks it to stop now, with SIGTERM: the tasks it runs end cancelled.
	Terminate() error
}

// Process is kamar worker as the host started it.
type Process interface {
	Wait() error
	Kill() error
}

// Report is what kamar worker says of itself: whether it runs, how many tasks it runs, and whether it stops once
// they end.
type Report struct {
	Running  bool `json:"running"`
	Tasks    int  `json:"tasks"`
	Draining bool `json:"draining"`
}

// Busy is why the keeper does not stop kamar worker when asked to, unless forced: it runs tasks.
type Busy struct{ Tasks int }

func (e Busy) Error() string {
	if e.Tasks == 1 {
		return "kamar worker is running a task here: stopping it now cancels the task"
	}
	return fmt.Sprintf("kamar worker is running %d tasks here: stopping it now cancels them", e.Tasks)
}

// Keeper runs kamar worker on Host, starting it again a while after it stops, until Stop.
type Keeper struct {
	Host Host
	Log  func(format string, args ...any)
	// Grace is how long Stop and Shutdown wait for kamar worker to stop by itself before killing it; 15s when zero.
	Grace time.Duration
	// Again is how long after kamar worker stops the keeper starts it again; 5s when zero, a minute after a short run.
	Again time.Duration

	mu      sync.Mutex
	want    bool
	proc    Process
	exited  chan struct{}
	since   time.Time
	problem string
	// waiting is how many tasks a drain waits for, and then what runs once kamar worker stops.
	draining bool
	waiting  int
	then     func()
}

// Start runs kamar worker until Stop, starting it again a while after it stops.
func (k *Keeper) Start() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.want = true
	if k.proc == nil && !k.draining {
		k.launch()
	}
}

// launch starts kamar worker once; the lock is held.
func (k *Keeper) launch() {
	if why := k.Host.Ready(); why != "" {
		k.problem = why
		go k.retry(time.Minute)
		return
	}
	p, err := k.Host.Start()
	if err != nil {
		k.problem = err.Error()
		go k.retry(time.Minute)
		return
	}
	exited := make(chan struct{})
	k.proc, k.exited, k.since, k.problem = p, exited, time.Now(), ""
	go func() {
		err := p.Wait()
		k.mu.Lock()
		k.proc = nil
		close(exited)
		ran := time.Since(k.since)
		if k.want && !k.draining && err != nil {
			k.problem = "kamar worker stopped: " + err.Error()
		}
		then := k.then
		if k.draining {
			k.draining, k.waiting, k.then = false, 0, nil
		}
		k.mu.Unlock()
		if then != nil {
			then()
			return
		}
		wait := k.Again
		if wait <= 0 {
			wait = 5 * time.Second
			if ran < 30*time.Second {
				wait = time.Minute
			}
		}
		k.retry(wait)
	}()
}

func (k *Keeper) retry(after time.Duration) {
	time.Sleep(after)
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.want && k.proc == nil && !k.draining {
		k.launch()
	}
}

// AfterDrain has kamar worker take no new tasks and stop once those it runs end, and then runs then, as the app does
// before it updates itself; it says how many tasks it waits for. When kamar worker does not run, then runs at once.
// Asked again while it waits, it keeps waiting and runs the latest then. Start, as when then fails, runs kamar worker
// again.
func (k *Keeper) AfterDrain(then func()) (int, error) {
	k.mu.Lock()
	if k.proc == nil {
		k.mu.Unlock()
		go then()
		return 0, nil
	}
	if k.draining {
		k.then = then
		n := k.waiting
		k.mu.Unlock()
		return n, nil
	}
	k.mu.Unlock()
	r, err := k.Host.Drain()
	k.mu.Lock()
	defer k.mu.Unlock()
	if err != nil {
		return 0, err
	}
	if k.proc == nil {
		go then()
		return 0, nil
	}
	k.draining, k.waiting, k.then = true, r.Tasks, then
	k.log("kamar worker stops once its %s end", tasks(r.Tasks))
	return r.Tasks, nil
}

// Stop stops kamar worker and keeps it stopped. Unless forced, it does not when kamar worker runs tasks, and says how
// many with Busy; forced, it stops it at once and the tasks end cancelled.
func (k *Keeper) Stop(force bool) error {
	if !force {
		if n := k.Tasks(); n > 0 {
			return Busy{Tasks: n}
		}
	}
	k.mu.Lock()
	k.want = false
	k.mu.Unlock()
	k.terminate()
	return nil
}

// Shutdown stops kamar worker as the app quits, for good; the tasks it runs end cancelled.
func (k *Keeper) Shutdown() {
	k.mu.Lock()
	k.want = false
	k.then = nil
	k.mu.Unlock()
	k.terminate()
}

// terminate asks kamar worker to stop, so that it can record its tasks cancelled, and kills it when it takes longer
// than Grace.
func (k *Keeper) terminate() {
	k.mu.Lock()
	p, exited := k.proc, k.exited
	k.mu.Unlock()
	if p == nil {
		return
	}
	if err := k.Host.Terminate(); err != nil {
		k.log("asking kamar worker to stop: %v", err)
	}
	grace := k.Grace
	if grace <= 0 {
		grace = 15 * time.Second
	}
	select {
	case <-exited:
	case <-time.After(grace):
		k.log("kamar worker did not stop within %s: killing it", grace)
		_ = p.Kill()
		select {
		case <-exited:
		case <-time.After(grace):
		}
	}
}

// Tasks is how many tasks kamar worker runs here: none when it does not run, or cannot say.
func (k *Keeper) Tasks() int {
	k.mu.Lock()
	running := k.proc != nil
	k.mu.Unlock()
	if !running {
		return 0
	}
	r, err := k.Host.State()
	if err != nil {
		k.log("asking kamar worker how many tasks it runs: %v", err)
		return 0
	}
	return r.Tasks
}

// State is what the page shows of kamar worker here: whether it runs, what keeps it from running, and how many tasks
// it finishes before it stops, when it was asked to.
func (k *Keeper) State() (running bool, problem string, draining bool, waiting int) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.proc != nil, k.problem, k.draining, k.waiting
}

func (k *Keeper) log(format string, args ...any) {
	if k.Log != nil {
		k.Log(format, args...)
	}
}

func tasks(n int) string {
	if n == 1 {
		return "1 task"
	}
	return fmt.Sprintf("%d tasks", n)
}
