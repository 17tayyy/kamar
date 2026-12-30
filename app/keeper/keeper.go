// Package keeper keeps kamar worker running for the desktop app, for as long as the user wants this computer to run
// tasks, and stops it without cutting the tasks it runs short unless the user says so.
package keeper

import (
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/17tayyy/kamar/app/words"
)

// Host runs kamar worker: on Windows, in WSL.
type Host interface {
	// Ready says why kamar worker cannot run, or nothing when it can.
	Ready() string
	Start() (Process, error)
	// Follow starts a process that ends well once the kamar worker running here does, whoever started it. On Windows it
	// keeps WSL on meanwhile, which Windows turns off when nothing it started runs there, whatever services do.
	Follow() (Process, error)
	// Hold starts a process that only keeps WSL on, until it is killed or the app ends.
	Hold() (Process, error)
	// State is what kamar worker running here says of itself, as kamar worker state prints it.
	State() (Report, error)
	// Drain has it take no new tasks and stop once those it runs end, as kamar worker drain does.
	Drain() (Report, error)
	// Terminate asks it to stop now: with cancel, as a person who cancels the tasks it runs, with SIGINT, as Ctrl-C does,
	// and they end cancelled; without, with SIGTERM, as the computer does as it shuts down, and they are cut, to go on
	// here once it is back.
	Terminate(cancel bool) error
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

// Busy is why the keeper does not stop kamar worker when asked to, unless forced: it runs tasks, or may run some
// and cannot say, as Unknown says.
type Busy struct {
	Tasks   int
	Unknown bool
}

func (e Busy) Error() string {
	if e.Unknown {
		return "kamar worker may be running tasks here, and cannot say: stopping it now cancels any it runs"
	}
	if e.Tasks == 1 {
		return "kamar worker is running a task here: stopping it now cancels the task"
	}
	return fmt.Sprintf("kamar worker is running %d tasks here: stopping it now cancels them", e.Tasks)
}

// ErrAlone is why the keeper does not start kamar worker, nor stops it: one runs here that it did not start, such as the
// service that kamar worker join leaves. Two would run the same tasks.
var ErrAlone = errors.New("kamar worker already runs here on its own, without the app, as a service or in a terminal")

// Keeper runs kamar worker on Host, starting it again a while after it stops, until Stop.
type Keeper struct {
	Host Host
	Log  func(format string, args ...any)
	// Grace is how long Stop and Shutdown wait for kamar worker to stop by itself before killing it; 15s when zero.
	Grace time.Duration
	// Again is how long after kamar worker stops the keeper starts it again; 5s when zero, a minute after a short run.
	Again time.Duration
	// DrainAgain is how often the keeper asks kamar worker again to drain when it could not, as an old kamar worker
	// that updates itself only once it runs no task; 30s when zero.
	DrainAgain time.Duration

	mu   sync.Mutex
	want bool
	// proc is the kamar worker the keeper started or, when alone, the process that follows one that runs on its own.
	proc    Process
	alone   bool
	exited  chan struct{}
	since   time.Time
	problem string
	// awaits is until when the keeper looks for a kamar worker that starts on its own; zero when it does not look.
	awaits time.Time
	// draining says the keeper waits for kamar worker to stop and then runs then; asked, that kamar worker took the
	// drain, and waiting, how many tasks it last said it runs.
	draining bool
	asked    bool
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

// MakeWay stops the kamar worker that runs here on its own, before this computer connects again: the server drops its
// connection then, and only until then takes from it that its tasks are cut, to go on here. It waits for it to end.
func (k *Keeper) MakeWay() error {
	limit, every := 40*time.Second, time.Second
	if k.Grace > 0 {
		limit = k.Grace
	}
	if k.Again > 0 {
		every = min(every, k.Again)
	}
	for end := time.Now().Add(limit); k.isAlone(); time.Sleep(every) {
		if time.Now().After(end) {
			return fmt.Errorf("the kamar worker that runs here on its own did not stop within %s", limit)
		}
		if err := k.Host.Terminate(false); err != nil {
			return err
		}
	}
	return nil
}

// Renew is Start once this computer's connection changed: a kamar worker that runs here on its own still has the one of
// before, as one that started after MakeWay or could not be stopped then, which the server no longer takes, so it is
// stopped.
func (k *Keeper) Renew() {
	old := k.isAlone()
	k.Start()
	k.mu.Lock()
	old, exited := old && k.proc != nil && k.alone, k.exited
	k.mu.Unlock()
	if !old {
		return
	}
	every := 2 * time.Second
	if k.Again > 0 {
		every = min(every, k.Again)
	}
	said := ""
	for {
		// One that starts does not yet say which its process is: it is asked again until it ends.
		if err := k.Host.Terminate(false); err != nil && err.Error() != said {
			said = err.Error()
			k.log("stopping the kamar worker that runs with the connection of before: %v", err)
		}
		select {
		case <-exited:
			return
		case <-time.After(every):
		}
	}
}

// isAlone says whether a kamar worker runs here that the keeper did not start.
func (k *Keeper) isAlone() bool {
	k.mu.Lock()
	running, alone := k.proc != nil, k.alone
	k.mu.Unlock()
	if running {
		return alone
	}
	r, err := k.Host.State()
	return err == nil && r.Running
}

// launch starts kamar worker once or, when one runs here on its own, follows it until it ends; the lock is held.
func (k *Keeper) launch() {
	why := k.Host.Ready()
	r, err := k.Host.State()
	alone := err == nil && r.Running
	// One may run on its own where the keeper's cannot, as with a Claude Code only the shell that joined finds.
	if why != "" && !alone {
		k.problem = why
		if err != nil {
			go k.retry(time.Minute)
			return
		}
		looks := !k.awaits.IsZero()
		k.awaits = time.Now().Add(awaitFor)
		if !looks {
			go k.await()
		}
		return
	}
	var p Process
	problem := ""
	if alone {
		p, problem = k.follower(), ErrAlone.Error()
	} else if p, err = k.Host.Start(); err != nil {
		k.problem = err.Error()
		go k.retry(time.Minute)
		return
	}
	exited := make(chan struct{})
	k.proc, k.alone, k.exited, k.since, k.problem = p, alone, exited, time.Now(), problem
	go func() {
		err := p.Wait()
		if !alone && err != nil {
			if f := k.outrun(); f != nil {
				alone = true
				err = f.Wait()
			}
		}
		k.mu.Lock()
		k.proc, k.alone = nil, false
		close(exited)
		ran := time.Since(k.since)
		if k.want && !k.draining && err != nil && !alone {
			k.problem = "kamar worker stopped: " + err.Error()
		}
		then := k.then
		if k.draining {
			k.draining, k.asked, k.waiting, k.then = false, false, 0, nil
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
		// The one that ran on its own ended: the keeper's takes its place, before WSL turns off.
		if alone && err == nil {
			wait = min(wait, time.Second)
		}
		k.retry(wait)
	}()
}

// awaitFor is how long the keeper looks for a kamar worker that starts on its own: for longer than the 30s after which
// systemd starts again one that stopped, as one that made way for a new connection.
const awaitFor = time.Minute

// await looks every few seconds, where the keeper cannot run its own kamar worker, for one that starts on its own, and
// follows it. It keeps WSL on meanwhile: off, its service would not get to start it. With none, it looks again later.
func (k *Keeper) await() {
	p, err := k.Host.Hold()
	if err != nil {
		k.log("keeping WSL on until kamar worker starts there: %v", err)
	} else {
		defer func() {
			_ = p.Kill()
			_ = p.Wait()
		}()
	}
	every := 5 * time.Second
	if k.Again > 0 {
		every = min(every, k.Again)
	}
	for {
		time.Sleep(every)
		r, err := k.Host.State()
		found := err == nil && r.Running
		k.mu.Lock()
		if off := !k.want || k.proc != nil || k.draining; off || found || time.Now().After(k.awaits) {
			k.awaits = time.Time{}
			if found && !off {
				k.launch()
			} else if !off {
				go k.retry(time.Minute)
			}
			k.mu.Unlock()
			return
		}
		k.mu.Unlock()
	}
}

// outrun is what follows the kamar worker that made the keeper's end as it started, by starting first, as a service that
// comes up with WSL does; nil when none runs. The keeper goes on with it at once: until it does, WSL may turn off.
func (k *Keeper) outrun() Process {
	if r, err := k.Host.State(); err != nil || !r.Running {
		return nil
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.want {
		return nil
	}
	f := k.follower()
	k.proc, k.alone, k.since, k.problem = f, true, time.Now(), ErrAlone.Error()
	if k.draining {
		// The ask may have gone to the one that ended.
		k.asked = false
		go func() {
			if _, err := k.drain(); err != nil {
				k.drainLater()
			}
		}()
	}
	return f
}

func (k *Keeper) follower() *follower {
	return &follower{host: k.Host, again: k.Again, log: k.log, stop: make(chan struct{})}
}

// follower is the kamar worker that runs on its own, as a process: Wait returns once it ends, and Kill leaves it running
// and stops following it.
type follower struct {
	host  Host
	again time.Duration
	log   func(format string, args ...any)
	stop  chan struct{}

	mu sync.Mutex
	p  Process
}

var errLeft = errors.New("the kamar worker that runs on its own is no longer followed")

func (f *follower) Wait() error {
	// Soon enough for WSL not to turn off meanwhile, also with an old kamar that cannot follow it.
	again, said := f.again, ""
	if again <= 0 {
		again = 5 * time.Second
	}
	for {
		err := f.follow()
		if err == nil || errors.Is(err, errLeft) {
			return err
		}
		// What followed it was cut, or an old kamar cannot follow it: it may run still.
		if r, serr := f.host.State(); serr == nil && !r.Running {
			return nil
		}
		if err.Error() != said {
			said = err.Error()
			f.log("following the kamar worker that runs on its own: %v", err)
		}
		select {
		case <-f.stop:
			return errLeft
		case <-time.After(again):
		}
	}
}

// follow follows it once.
func (f *follower) follow() error {
	f.mu.Lock()
	if f.left() {
		f.mu.Unlock()
		return errLeft
	}
	p, err := f.host.Follow()
	f.p = p
	f.mu.Unlock()
	if err != nil {
		return err
	}
	if err = p.Wait(); err != nil && f.left() {
		return errLeft
	}
	return err
}

func (f *follower) left() bool {
	select {
	case <-f.stop:
		return true
	default:
		return false
	}
}

func (f *follower) Kill() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.left() {
		close(f.stop)
	}
	if f.p == nil {
		return nil
	}
	return f.p.Kill()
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
// When kamar worker cannot drain, as an old one, AfterDrain says why and keeps waiting: it asks again every
// DrainAgain, and never runs then while kamar worker runs. Asked again while it waits, it runs the latest then. Start,
// as when then fails, runs kamar worker again.
func (k *Keeper) AfterDrain(then func()) (int, error) {
	k.mu.Lock()
	if k.proc == nil {
		k.mu.Unlock()
		go then()
		return 0, nil
	}
	k.then = then
	if k.draining {
		asked := k.asked
		k.mu.Unlock()
		if !asked {
			return 0, errNotYet
		}
		return k.remaining(), nil
	}
	k.draining = true
	k.mu.Unlock()
	n, err := k.drain()
	if err != nil {
		go k.drainLater()
	}
	return n, err
}

var errNotYet = errors.New("kamar worker has not yet taken the ask to stop once its tasks end")

// drain asks kamar worker to drain once.
func (k *Keeper) drain() (int, error) {
	r, err := k.Host.Drain()
	if err != nil {
		return 0, err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.draining && k.proc != nil {
		k.asked, k.waiting = true, r.Tasks
		k.log("kamar worker stops once its %s end", tasks(r.Tasks))
	}
	return r.Tasks, nil
}

func (k *Keeper) drainLater() {
	every := k.DrainAgain
	if every <= 0 {
		every = 30 * time.Second
	}
	for {
		time.Sleep(every)
		k.mu.Lock()
		still := k.draining && !k.asked && k.proc != nil
		k.mu.Unlock()
		if !still {
			return
		}
		if _, err := k.drain(); err == nil {
			return
		}
	}
}

// remaining is how many tasks a draining kamar worker still runs, as it says now, or as it last said.
func (k *Keeper) remaining() int {
	r, err := k.Host.State()
	k.mu.Lock()
	defer k.mu.Unlock()
	if err == nil && k.draining {
		k.waiting = r.Tasks
	}
	return k.waiting
}

// Stop stops kamar worker and keeps it stopped, as the user asks. Unless forced, it does not when kamar worker runs
// tasks, and says how many with Busy; forced, it stops it at once and the tasks end cancelled, as the user said. One
// that runs on its own goes on, as whoever started it would start it again, and Stop says so with ErrAlone.
func (k *Keeper) Stop(force bool) error {
	if k.isAlone() {
		k.mu.Lock()
		k.want, k.problem = false, ""
		k.mu.Unlock()
		k.terminate(true)
		return ErrAlone
	}
	if !force {
		n, err := k.Tasks()
		if err != nil {
			return Busy{Unknown: true}
		}
		if n > 0 {
			return Busy{Tasks: n}
		}
	}
	k.mu.Lock()
	k.want = false
	k.mu.Unlock()
	k.terminate(true)
	return nil
}

// Shutdown stops kamar worker as the app quits, for good, but one that runs on its own. The tasks it runs are cut, to go
// on here once the app runs kamar worker again: the app quits as well when Windows shuts down or restarts, which it
// cannot tell from its user quitting it, and neither says to cancel them.
func (k *Keeper) Shutdown() {
	k.mu.Lock()
	k.want = false
	k.then = nil
	k.mu.Unlock()
	k.terminate(false)
}

// terminate asks kamar worker to stop, so that it can tell the server of its tasks, cancelled when cancel says so, or
// else cut, to go on once it is back; and kills it when it takes longer than Grace. It only stops following one that
// runs on its own.
func (k *Keeper) terminate(cancel bool) {
	k.mu.Lock()
	p, alone, exited := k.proc, k.alone, k.exited
	k.mu.Unlock()
	if p == nil {
		return
	}
	grace := k.Grace
	if grace <= 0 {
		grace = 15 * time.Second
	}
	if alone {
		_ = p.Kill()
		select {
		case <-exited:
		case <-time.After(grace):
		}
		return
	}
	if err := k.Host.Terminate(cancel); err != nil {
		k.log("asking kamar worker to stop: %v", err)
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

// Tasks is how many tasks kamar worker runs here, none when it does not run; an error says it runs and cannot say.
func (k *Keeper) Tasks() (int, error) {
	k.mu.Lock()
	running := k.proc != nil
	k.mu.Unlock()
	if !running {
		return 0, nil
	}
	r, err := k.Host.State()
	if err != nil {
		k.log("asking kamar worker how many tasks it runs: %v", err)
		return 0, err
	}
	return r.Tasks, nil
}

// Quitting is what to tell the user in lang before the app quits, of the tasks kamar worker runs here, and what the
// button that quits says; nothing when it runs none.
func (k *Keeper) Quitting(lang words.Lang) (message, button string) {
	n, err := k.Tasks()
	if err == nil && n == 0 {
		return "", ""
	}
	k.mu.Lock()
	alone := k.proc != nil && k.alone
	k.mu.Unlock()
	one, many, unknown := words.QuitOne, words.QuitMany, words.QuitUnknown
	cancelOne, cancelMany, anyway := words.CancelOne, words.CancelMany, words.QuitAnyway
	if alone {
		// Quitting cancels nothing of it.
		one, many, unknown = words.QuitAloneOne, words.QuitAloneMany, words.QuitAloneUnknown
		cancelOne, cancelMany, anyway = words.Quit, words.Quit, words.Quit
	}
	switch {
	case err != nil:
		return lang.Say(unknown), lang.Say(anyway)
	case n == 1:
		return lang.Say(one), lang.Say(cancelOne)
	}
	return lang.Say(many, "n", strconv.Itoa(n)), lang.Say(cancelMany)
}

// State is what the page shows of kamar worker here: whether it runs, what keeps it from running, and, when the
// keeper waits for it to stop, how many tasks it still runs, -1 when it has not yet taken the ask to drain.
func (k *Keeper) State() (running bool, problem string, draining bool, waiting int) {
	k.mu.Lock()
	draining, asked := k.draining, k.asked
	k.mu.Unlock()
	if draining && asked {
		k.remaining()
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	waiting = k.waiting
	if k.draining && !k.asked {
		waiting = -1
	}
	return k.proc != nil && !k.alone, k.problem, k.draining, waiting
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
