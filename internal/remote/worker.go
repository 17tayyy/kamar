package remote

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/17tayyy/kamar/internal/address"
	"github.com/17tayyy/kamar/internal/api"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/disk"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/secretproxy"
	"github.com/17tayyy/kamar/internal/store"
)

// Worker runs on the computer called Machine up to Slots of the tasks kamar's server has for it at once, with Exec,
// whose factory keeps its clones, worktrees and runs here; it borrows the GitHub token the server gives with each task
// to clone, push and open its pull request, or uses this computer's own when the server gives none. Identity, when set, reads who a task's commits are by when its project says.
type Worker struct {
	Client   Client
	Machine  string
	Slots    int
	Exec     queue.Exec
	Identity func(author string) (repo.Identity, bool)
	Say      func(string)
	// LogEvery is how often the logs of running tasks are sent; a second when zero.
	LogEvery time.Duration
	// Wait is how long each request for work waits for some; 25 seconds when zero.
	Wait time.Duration
	// Version and Platform are this computer's kamar, and Update, when set, brings it to the server's version while
	// no task runs; it returns only if that fails. While kamar here is older than the server's, the server hands it no
	// new tasks, for up to the hold of its settings, for it to update first.
	Version  string
	Platform string
	Update   func(ctx context.Context, version string) error
	// RetryUpdate is how long after an update that failed it is first tried again, doubling each time; a minute when zero.
	RetryUpdate time.Duration
	// Drain, when it closes, has the worker take no new tasks and return once those it runs end, as the desktop app
	// asks before it updates itself. DrainEvery is how often it then tells the server it is alive; 5 seconds when zero.
	Drain      <-chan struct{}
	DrainEvery time.Duration
	// Running, when set, hears the tasks the worker runs, and whether it is stopping once they end, as they change.
	Running func(ids []string, draining bool)
	// ReadyEvery is how often, while no task runs here, the worker asks the server for its repositories and keeps a
	// worktree of each ready, as the factory's KeepReady does; as the server says when zero, never when negative.
	ReadyEvery time.Duration
	// Memory is the most memory, such as 10G, the tasks here take together as this computer's worker.yaml says, empty
	// for no limit; Limit, when set, holds them to another, as kamar's Settings say, without a restart; and
	// MemoryState, when set, says how they are held now, for Settings to show.
	Memory      string
	Limit       func(memory string)
	MemoryState func() api.MemoryState
	// Disk, when set, is the disk kamar here keeps its data on, or nil when it cannot tell.
	Disk      func() *disk.Space
	reporting sync.Mutex
	now       func() time.Time
	// away says the server could not be reached the last time the worker asked it for work, until the worker stops, and
	// recordWait is the first wait of its Recorder.
	away       atomic.Bool
	recordWait time.Duration
}

func (w *Worker) readyEvery(c Claimed) time.Duration {
	switch {
	case w.ReadyEvery != 0:
		return w.ReadyEvery
	case c.ReadyEvery > 0:
		return c.ReadyEvery
	}
	return config.DefaultReadyEvery
}

// Run works until ctx ends, then stops the running tasks, which tells the server they were cut because kamar worker
// was stopped, for them to go on here once it is back, and returns; when ctx ends with StoppedByHand, as Stopping's
// does when a person stops kamar worker, they end cancelled instead. Once Drain closes it takes no new tasks and returns when those it runs end.
func (w *Worker) Run(ctx context.Context) error {
	var mu sync.Mutex
	running := map[string]context.CancelCauseFunc{}
	// checking are the checks of pull requests the worker runs, which take its slots as tasks do.
	checking := map[int64]context.CancelCauseFunc{}
	checkIDs := func() []int64 {
		mu.Lock()
		defer mu.Unlock()
		ids := make([]int64, 0, len(checking))
		for id := range checking {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		return ids
	}
	ended := make(chan struct{}, 1)
	var wg sync.WaitGroup
	// Tasks outlive ctx so that, when it ends, the worker stops them with a cause the server is told.
	tasks := context.WithoutCancel(ctx)
	runningIDs := func() []string {
		mu.Lock()
		defer mu.Unlock()
		ids := make([]string, 0, len(running))
		for id := range running {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		return ids
	}
	var draining atomic.Bool
	// publishing counts the publishes the worker was handed and has not settled: like tasks, they keep it busy.
	var publishing atomic.Int32
	backoff, failing := time.Second, false
	var tried time.Time
	triedVersion, wait := "", time.Duration(0)
	// The worktrees kept ready are made while the worker is free, and stop when it stops or drains.
	readyCtx, stopReady := context.WithCancel(ctx)
	defer stopReady()
	stopPreparing := func() {}
	var readied time.Time
	var preparing atomic.Bool
	askReady := false
	// held says the server hands no new tasks for now, for kamar here to update first.
	held := false
	// paused says the user paused this computer.
	paused := false
	// own is how this computer runs tasks as it was started, and set how it runs them now, as Settings may say.
	own := store.MachineSettings{Slots: w.Slots, Memory: w.Memory}
	set := own
	for ctx.Err() == nil {
		if !draining.Load() && w.Drain != nil {
			select {
			case <-w.Drain:
				draining.Store(true)
				stopReady()
				ids := runningIDs()
				w.say("asked to stop once its tasks end: it takes no new ones, and " + waitingFor(ids))
				w.report(ids, true)
			default:
			}
		}
		ids := runningIDs()
		checks := checkIDs()
		if draining.Load() && len(ids) == 0 && len(checks) == 0 && publishing.Load() == 0 {
			w.say("no task runs here any more: stopping")
			break
		}
		slots, claimWait := w.Slots, w.wait()
		if draining.Load() {
			slots, claimWait = 0, 0
		}
		// A drain does not cut short a claim that waits for work: the server may have given it a task already, which
		// would be lost. The worker runs what it brings, and asks with no slots from then on.
		updates := w.Update != nil && w.Version != "dev" && (tried.IsZero() || w.clock().Sub(tried) >= wait)
		var memory *api.MemoryState
		if w.MemoryState != nil {
			ms := w.MemoryState()
			memory = &ms
		}
		var room *disk.Space
		if w.Disk != nil {
			room = w.Disk()
		}
		c, err := w.Client.Claim(ctx, Ask{Machine: w.Machine, Version: w.Version, Platform: w.Platform, Slots: slots,
			Capacity: w.Slots, Draining: draining.Load(), Updates: updates, Running: ids, Checks: checks, Wait: claimWait, Ready: askReady,
			Memory: memory, Disk: room})
		if ctx.Err() != nil {
			break
		}
		w.away.Store(err != nil)
		if err != nil {
			var drain <-chan struct{}
			if !draining.Load() {
				drain = w.Drain
			}
			if !failing {
				w.say("kamar's server cannot be reached: " + err.Error())
				failing = true
			}
			select {
			case <-ctx.Done():
			case <-drain:
			case <-time.After(backoff):
			}
			backoff = min(backoff*2, time.Minute)
			continue
		}
		if failing {
			w.say("kamar's server answers again")
			failing = false
		}
		backoff = time.Second
		if c.GitHubAt != nil {
			github.Use(*c.GitHubAt)
		}
		set = w.settle(c.Settings, own, set)
		if c.Updating && !held && !draining.Load() && len(ids) > 0 {
			w.say("takes no new tasks until kamar here is updated to the server's version, " + c.Version + ": " + waitingFor(ids))
		}
		held = c.Updating
		if now := c.Paused != nil; now != paused {
			if paused = now; now {
				w.say("the user paused this computer: it starts no task until it is resumed")
				stopPreparing()
			} else {
				w.say("this computer is resumed: it takes tasks again")
			}
		}
		idle := len(ids) == 0 && len(c.Tasks) == 0 && len(c.Publish) == 0 && publishing.Load() == 0 && len(checks) == 0 &&
			len(c.Checks) == 0
		if askReady {
			readied = w.clock()
			if c.Ready != nil && idle && !draining.Load() && !w.outdated(c) && preparing.CompareAndSwap(false, true) {
				wg.Add(1)
				pctx, stop := context.WithCancel(readyCtx)
				stopPreparing = stop
				go func(repos []factory.ReadyRepo) {
					defer wg.Done()
					defer preparing.Store(false)
					defer stop()
					f := w.Exec.Factory
					f.OnReadyCut = func(source string, leaks []secretproxy.Leak) {
						// Told even when the setup stopped because a task came in.
						ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
						defer cancel()
						if err := w.Client.ReadyCut(ctx, source, leaks); err != nil {
							w.say("telling the server of a request cut while making a worktree ready: " + err.Error())
						}
					}
					f.KeepReady(pctx, repos, w.Client.TellSetup, w.say)
				}(c.Ready)
			}
		}
		askReady = idle && !draining.Load() && !w.outdated(c) && !preparing.Load() && w.readyEvery(c) > 0 &&
			w.clock().Sub(readied) >= w.readyEvery(c)
		if idle && !draining.Load() && w.outdated(c) && (c.Version != triedVersion || w.clock().Sub(tried) >= wait) {
			if c.Version != triedVersion {
				triedVersion, wait = c.Version, w.retry()
			} else {
				wait = min(wait*2, maxRetryUpdate)
			}
			tried = w.clock()
			w.say("updating kamar here to the server's version, " + c.Version)
			if err := w.Update(ctx, c.Version); err != nil {
				w.say("kamar here could not update, and tries again in " + wait.String() + ": " + err.Error())
			}
		}
		mu.Lock()
		for _, id := range c.Stop {
			if cancel, ok := running[id]; ok {
				if slices.Contains(c.Pausing, id) {
					cancel(queue.ErrPaused)
				} else {
					cancel(queue.ErrStopped)
				}
			}
		}
		for _, id := range c.StopChecks {
			if cancel, ok := checking[id]; ok {
				cancel(queue.ErrStopped)
			}
		}
		mu.Unlock()
		for _, cc := range c.Checks {
			cctx, cancel := context.WithCancelCause(tasks)
			mu.Lock()
			if _, ok := checking[cc.ID]; ok {
				mu.Unlock()
				cancel(nil)
				continue
			}
			checking[cc.ID] = cancel
			mu.Unlock()
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer cancel(nil)
				w.check(cctx, cc)
				mu.Lock()
				delete(checking, cc.ID)
				mu.Unlock()
				select {
				case ended <- struct{}{}:
				default:
				}
			}()
		}
		for _, cl := range c.Clean {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := w.Exec.Factory.Cleanup(ctx, cl.Source, cl.ID); err != nil {
					w.say("removing the worktree of task " + cl.ID + ": " + err.Error())
				}
				// The server keeps the evidence it was sent; this computer's copy only served the task's reviewer.
				_ = os.RemoveAll(filepath.Join(w.Exec.Factory.Data, "evidence", cl.ID))
			}()
		}
		for _, ct := range c.Publish {
			wg.Add(1)
			publishing.Add(1)
			go func() {
				defer wg.Done()
				w.publish(tasks, ct)
				publishing.Add(-1)
				select {
				case ended <- struct{}{}:
				default:
				}
			}()
		}
		for _, ct := range c.Tasks {
			t := ct.Task
			tctx, cancel := context.WithCancelCause(tasks)
			mu.Lock()
			if _, ok := running[t.ID]; ok {
				// The server handed it again, as when it did not know its answer got here: one agent works on it.
				mu.Unlock()
				cancel(nil)
				continue
			}
			running[t.ID] = cancel
			mu.Unlock()
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer cancel(nil)
				w.run(tctx, ct)
				mu.Lock()
				delete(running, t.ID)
				mu.Unlock()
				ids := runningIDs()
				if draining.Load() {
					w.say(t.ID + " ended while stopping: " + waitingFor(ids))
				}
				w.report(ids, draining.Load())
				select {
				case ended <- struct{}{}:
				default:
				}
			}()
		}
		if len(c.Tasks) > 0 {
			w.report(runningIDs(), draining.Load())
		}
		if draining.Load() {
			// Asked often enough to keep the server's lease on the tasks, and at once when one ends.
			select {
			case <-ctx.Done():
			case <-ended:
			case <-time.After(w.drainEvery()):
			}
		}
	}
	stopReady()
	// Nobody asks for work any more to find the server back: the tasks that end are tried only for a while.
	w.away.Store(false)
	if ids := runningIDs(); len(ids) > 0 && ctx.Err() != nil {
		stopped := WorkerStopped{Machine: w.Machine, ByHand: errors.Is(context.Cause(ctx), StoppedByHand)}
		if stopped.ByHand {
			w.say(fmt.Sprintf("stopped by hand with %s running: %s cancelled", plural(len(ids), "task"), strings.Join(ids, ", ")))
		} else {
			w.say(fmt.Sprintf("stopped with %s running: %s cut, to go on here once kamar worker is back", plural(len(ids), "task"), strings.Join(ids, ", ")))
		}
		mu.Lock()
		for _, cancel := range running {
			cancel(stopped)
		}
		mu.Unlock()
	}
	if ctx.Err() != nil {
		// A check cut short is handed again once the server hears nothing of it.
		mu.Lock()
		for _, cancel := range checking {
			cancel(WorkerStopped{Machine: w.Machine})
		}
		mu.Unlock()
	}
	wg.Wait()
	w.report(nil, draining.Load())
	return nil
}

// settle has the worker run tasks as Settings now say, over own, how it was started, when that is not how it runs
// them already, as set: how many at once, from the next claim on, and the most memory they take, from the next
// process on. What Settings say nothing of goes as own does, whatever they send for it: that is how the server last heard
// it runs, for a kamar of before this. It returns how it runs them then.
func (w *Worker) settle(settings *store.MachineSettings, own, set store.MachineSettings) store.MachineSettings {
	want, from := own, "as it was started"
	if settings != nil {
		want, from = *settings, "as kamar's Settings say"
		want.Slots = min(max(want.Slots, 1), 32)
		if settings.OwnSlots {
			want.Slots = own.Slots
		}
		if settings.OwnMemory {
			want.Memory = own.Memory
		}
		want.OwnSlots, want.OwnMemory = false, false
	}
	if want == set {
		return set
	}
	if want.Slots != set.Slots {
		w.Slots = want.Slots
		w.say(fmt.Sprintf("runs up to %d at once, %s", w.Slots, from))
	}
	if want.Memory != set.Memory && w.Limit != nil {
		w.Limit(want.Memory)
	}
	return want
}

// WorkerStopped is why a task's run ends when kamar worker, which ran it, is stopped while it runs, as by SIGTERM: its
// round in flight is left cut, and the server has the task go on here by itself once kamar worker is back. ByHand says
// a person stopped it, and the task with it, as Ctrl-C does: the task ends cancelled, as a person cancelling it would.
type WorkerStopped struct {
	Machine string
	ByHand  bool
}

func (e WorkerStopped) Error() string {
	if e.ByHand {
		return reason.WorkerStoppedByHand.Text("name", e.Machine)
	}
	return reason.WorkerStopped.Text("name", e.Machine)
}
func (e WorkerStopped) Unwrap() []error { return []error{queue.ErrStopped, factory.ErrCut} }

// StoppedByHand is the cause the context of Run ends with when a person stops kamar worker and the tasks it runs, as
// Ctrl-C, or the desktop app's Cancel them and stop, do: those tasks end cancelled, not cut to go on once it is back.
var StoppedByHand = errors.New("kamar worker was stopped by hand")

// Stopping is the context kamar worker runs in until it is stopped, and the function that ends it: by a person, with
// SIGINT, as Ctrl-C sends and the desktop app when its user cancels the tasks here, which ends it with StoppedByHand;
// or by the computer, with SIGTERM, as a shutdown, a restart, its service manager or the cloud taking the machine back
// send, for its tasks to go on here once it is back.
func Stopping(parent context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancelCause(parent)
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		select {
		case s := <-sig:
			if s == os.Interrupt {
				cancel(StoppedByHand)
			}
			cancel(nil)
		case <-ctx.Done():
		}
	}()
	return ctx, func() {
		signal.Stop(sig)
		cancel(nil)
	}
}

func (w *Worker) report(ids []string, draining bool) {
	if w.Running == nil {
		return
	}
	w.reporting.Lock()
	defer w.reporting.Unlock()
	w.Running(ids, draining)
}

func (w *Worker) drainEvery() time.Duration {
	if w.DrainEvery > 0 {
		return w.DrainEvery
	}
	return 5 * time.Second
}

func waitingFor(ids []string) string {
	if len(ids) == 0 {
		return "no task runs here"
	}
	return fmt.Sprintf("it waits for %s to end: %s", plural(len(ids), "task"), strings.Join(ids, ", "))
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func (w *Worker) clock() time.Time {
	if w.now != nil {
		return w.now()
	}
	return time.Now()
}

// maxRetryUpdate is the longest the worker waits to try again an update that keeps failing.
const maxRetryUpdate = 6 * time.Hour

// retry is how long after the first failed update of a version the worker tries it again; each failure doubles it.
func (w *Worker) retry() time.Duration {
	if w.RetryUpdate > 0 {
		return w.RetryUpdate
	}
	return time.Minute
}

// outdated says whether the server runs another kamar this computer could run instead of its own.
func (w *Worker) outdated(c Claimed) bool {
	return w.Update != nil && c.Version != "" && c.Version != "dev" && w.Version != "dev" && c.Version != w.Version &&
		(c.Platform == w.Platform || slices.Contains(c.Platforms, w.Platform))
}

func (w *Worker) run(ctx context.Context, ct ClaimedTask) {
	t := ct.Task
	w.say(t.ID + " started: " + firstLine(t.Text))
	exec := w.exec(ctx, ct)
	ev := &evidenceSent{sent: map[string]int64{}}
	exec.Factory.OnEvidence = func(id string, round int, dir string) []string { return w.sendEvidence(ctx, ev, id, round, dir) }
	last := t.Gates
	exec.GatesFor = func(string) ([]gates.Gate, bool) {
		gs, err := Recorder{Client: w.Client, wait: w.recordWait}.TaskGates(ctx, t.ID)
		switch {
		case err == nil:
			last = gs
		case ctx.Err() == nil:
			w.say(t.ID + ": this round passes the gates kamar's server last gave, as it did not say those of now: " + err.Error())
		}
		return last, true
	}
	done := make(chan struct{})
	synced := make(chan struct{})
	go func() {
		defer close(synced)
		w.syncLogs(context.WithoutCancel(ctx), t.ID, done)
	}()
	began := time.Now()
	r, err := exec.Run(ctx, t, nil)
	close(done)
	<-synced
	w.resendEvidence(context.WithoutCancel(ctx), ev, t.ID)
	for _, l := range queue.Unread(t.ID, r, began) {
		w.say(l)
	}
	switch {
	case errors.Is(err, queue.ErrStopped):
		w.say(t.ID + " stopped")
	case err != nil:
		w.say(t.ID + " ended: " + err.Error())
	default:
		w.say(t.ID + " ended")
	}
}

// check runs, with no agent, a check of the pull request of a task this computer ran, merged into its base as it is
// now, as kamar's server asked: in a worktree of this computer's clone, its setup and gates held to the memory limit
// of the tasks here. Then it tells the server how that went, unless it was stopped, which leaves it to the server.
func (w *Worker) check(ctx context.Context, cc ClaimedCheck) {
	c := cc.Check
	what := fmt.Sprintf("%s#%d", repo.Name(c.Source), c.Number)
	w.say(fmt.Sprintf("%s, of task %s: checking it merged into %s as it is now", what, cc.Task, c.Base))
	res, err := w.Exec.Factory.CheckMerged(ctx, c)
	if ctx.Err() != nil {
		w.say(what + ": its check was stopped")
		return
	}
	failure := ""
	switch {
	case err != nil:
		failure = err.Error()
		w.say(what + ": its check could not run: " + failure)
	case len(res.Conflicts) > 0:
		w.say(what + ": it does not merge into " + c.Base)
	case len(res.OutOfMemory()) > 0:
		w.say(what + ": " + strings.Join(res.OutOfMemory(), ", ") + " did not fit in the memory limit of the tasks here")
	case res.Passed():
		w.say(what + ": it passes its gates merged into " + c.Base)
	default:
		w.say(what + ": it fails its gates merged into " + c.Base)
	}
	if err := (Recorder{Client: w.Client}).Checked(cc.ID, &res, failure); err != nil {
		w.say(what + ": telling kamar's server how its check went: " + err.Error())
	}
}

// publishTimeout is the most pushing a task's branch and opening its pull request may take.
const publishTimeout = 10 * time.Minute

// publish pushes the branch of a task this computer ran, from its worktree here, and opens its pull request, with no
// agent, as kamar's server asked; then it tells the server how that went.
func (w *Worker) publish(ctx context.Context, ct ClaimedTask) {
	t := ct.Task
	w.say(t.ID + ": pushing its branch and opening its pull request")
	ctx, cancel := context.WithTimeout(ctx, publishTimeout)
	defer cancel()
	pr, err := w.exec(ctx, ct).Publish(ctx, t)
	failure := ""
	if err != nil {
		failure = reason.Publishing.With(err.Error())
		w.say(t.ID + ": " + failure)
	} else {
		w.say(t.ID + ": opened " + pr.URL)
	}
	if err := (Recorder{Client: w.Client}).Published(t.ID, failure); err != nil {
		w.say(t.ID + ": telling kamar's server how publishing went: " + err.Error())
	}
}

// exec is how this computer runs, and publishes, a task the server handed it, with all the server handed with it:
// recorded on the server, as its kamar.yaml says, with the GitHub token the server lends for it.
func (w *Worker) exec(ctx context.Context, ct ClaimedTask) queue.Exec {
	t, token := ct.Task, ct.GitHub
	exec := w.Exec
	exec.Record = Recorder{Client: w.Client, Away: w.away.Load, wait: w.recordWait}
	exec.Configure(func(string) config.TaskSettings { return ct.TaskSettings }, w.Identity)
	exec.SecretsFor = func(string) map[string]string { return ct.Secrets }
	exec.HostedFor = func(string) []secretproxy.Secret { return ct.Hosted }
	exec.NotesFor = func(context.Context, store.Task) memory.Work {
		return memory.Work{Text: ct.Notes, Paths: ct.NotePaths, Repo: ct.NotesRepo}
	}
	exec.BrainFor = func(context.Context, store.Task) map[string]string { return ct.Brain }
	exec.PreferencesFor = func(context.Context, store.Task) map[string]string { return ct.Preferences }
	exec.NoteWordsFor = func(context.Context, store.Task) map[string]string { return ct.NoteWords }
	exec.ShelvesFor = func(context.Context, store.Task) []string { return ct.Shelves }
	exec.DecisionsFor = func(context.Context, store.Task) map[string]string { return ct.Decisions }
	exec.ShelfNotesFor = func(context.Context, store.Task) map[string]memory.NoteCopy { return ct.ShelfNotes }
	exec.Factory.Address = func() string { return w.address(ct) }
	// The pages its agent published are on the server, which its pull request links to.
	exec.Factory.Pages = func(id string) []factory.PageLink {
		kamar := w.address(ct)
		pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		pages, err := w.Client.TaskPages(pctx, id)
		if err != nil || kamar == "" {
			return nil
		}
		links := make([]factory.PageLink, len(pages))
		for i, p := range pages {
			links[i] = factory.PageLink{Title: p.Title, URL: address.Of(kamar, address.Page(p.ID))}
		}
		return links
	}
	exec.Factory.Overlaps = func(id string, public bool) []factory.Overlap {
		octx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		// Without them, as from a server older than this, the pull request goes all the same.
		overlaps, _ := w.Client.TaskOverlaps(octx, id, public)
		return overlaps
	}
	exec.CaptureFor = w.Client.TaskCapture
	exec.PullFor = func(context.Context, store.Task) *factory.PullAsk { return ct.Pull }
	exec.GitHubIssuesFor = func(string) bool { return ct.GitHubIssues }
	if token != "" {
		// The server's tokens may last less than the task, so each use asks for a fresh one.
		fresh := func(ctx context.Context) string {
			fctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			if t, err := w.Client.GitHubToken(fctx, t.ID); err == nil && t != "" {
				return t
			}
			return token
		}
		exec.Factory.Token = func(string) string { return fresh(ctx) }
		exec.Factory.Visibility = func(ctx context.Context, source string) (bool, error) {
			return github.PublicSource(ctx, source, fresh(ctx))
		}
		exec.Publisher = func(ctx context.Context, source string) (factory.Publisher, error) {
			r, err := github.Upstream(ctx, source)
			if err != nil {
				return nil, err
			}
			return github.Publisher{Repo: r, Client: github.Client{Token: fresh(ctx)}}, nil
		}
	}
	return exec
}

// syncLogs sends the server the logs of a task's runs as they grow, whole lines at a time, until done, and then what
// is left of them.
func (w *Worker) syncLogs(ctx context.Context, id string, done <-chan struct{}) {
	sent := map[string]int64{}
	dir := filepath.Join(w.Exec.Factory.Data, "runs", id)
	every := w.LogEvery
	if every <= 0 {
		every = time.Second
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-done:
			w.sendLogs(ctx, id, dir, sent, true)
			return
		case <-tick.C:
			w.sendLogs(ctx, id, dir, sent, false)
		}
	}
}

func (w *Worker) sendLogs(ctx context.Context, id, dir string, sent map[string]int64, all bool) {
	files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	for _, f := range files {
		step := strings.TrimSuffix(filepath.Base(f), ".jsonl")
		for range 2 {
			data, err := readFrom(f, sent[step])
			if err != nil || len(data) == 0 {
				break
			}
			if !all {
				i := bytes.LastIndexByte(data, '\n')
				if i < 0 {
					break
				}
				data = data[:i+1]
			}
			sctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			size, err := w.Client.AppendLog(sctx, id, step, sent[step], data)
			cancel()
			if errors.Is(err, ErrOffset) {
				sent[step] = size
				continue
			}
			if err == nil {
				sent[step] = size
			}
			break
		}
	}
}

// address is where the user opens kamar, for a task's pull request to link its page: the one the server gives with
// the task, or else the server's, when others could reach it there too.
func (w *Worker) address(ct ClaimedTask) string {
	if ct.Address != "" {
		return ct.Address
	}
	if server := strings.TrimRight(w.Client.Server, "/"); api.Public(server) {
		return server
	}
	return ""
}

// evidenceSent is the evidence of a task the server has, by path and size, and what of it to send again.
type evidenceSent struct {
	mu     sync.Mutex
	sent   map[string]int64
	failed map[int]string
}

// sendEvidence sends the server the evidence a task's trial left in dir, once kamar kept in it only what may be
// evidence, and returns what the server would not keep and why, for the round to say. What could not be sent goes
// again once the task ends.
func (w *Worker) sendEvidence(ctx context.Context, ev *evidenceSent, id string, round int, dir string) []string {
	ev.mu.Lock()
	defer ev.mu.Unlock()
	var dropped []string
	kept := factory.KeptEvidence(dir)
	for _, f := range kept {
		path := filepath.Join(dir, f.Name)
		if ev.sent[path] == f.Size {
			continue
		}
		err := w.putEvidence(ctx, id, round, path, f.Size)
		switch {
		case errors.Is(err, ErrTooBig):
			w.say(fmt.Sprintf("%s: kamar's server keeps no more of its evidence, so %s stays here only", id, f.Name))
			dropped = append(dropped, fmt.Sprintf("%s: %s, past the %d MB kamar's server keeps of a task", f.Name,
				sizeOf(f.Size), factory.EvidenceTaskMax>>20))
			ev.sent[path] = f.Size
		case errors.Is(err, ErrNotEvidence):
			w.say(fmt.Sprintf("%s: kamar's server does not keep %s, so it stays here only", id, f.Name))
			dropped = append(dropped, f.Name+": "+ErrNotEvidence.Error())
			ev.sent[path] = f.Size
		case err != nil:
			w.say(fmt.Sprintf("%s: sending its evidence %s: %v", id, f.Name, err))
			if ev.failed == nil {
				ev.failed = map[int]string{}
			}
			ev.failed[round] = dir
		default:
			ev.sent[path] = f.Size
		}
	}
	return dropped
}

func sizeOf(n int64) string {
	if n >= 1<<20 {
		return fmt.Sprintf("%d MB", n>>20)
	}
	return fmt.Sprintf("%d KB", max(n>>10, 1))
}

func (w *Worker) resendEvidence(ctx context.Context, ev *evidenceSent, id string) {
	ev.mu.Lock()
	failed := ev.failed
	ev.failed = nil
	ev.mu.Unlock()
	for round, dir := range failed {
		_ = w.sendEvidence(ctx, ev, id, round, dir)
	}
}

func (w *Worker) putEvidence(ctx context.Context, id string, round int, path string, size int64) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	return w.Client.PutEvidence(ctx, id, round, filepath.Base(path), io.LimitReader(f, size), size)
}

func readFrom(path string, offset int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, err
	}
	return io.ReadAll(io.LimitReader(f, 4<<20))
}

func (w *Worker) wait() time.Duration {
	if w.Wait > 0 {
		return w.Wait
	}
	return 25 * time.Second
}

func (w *Worker) say(line string) {
	if w.Say != nil {
		w.Say(line)
	}
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if r := []rune(s); len(r) > 80 {
		s = string(r[:80]) + "…"
	}
	return s
}
