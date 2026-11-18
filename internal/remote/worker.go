package remote

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/repo"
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
	// no task runs; it returns only if that fails.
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
	Running   func(ids []string, draining bool)
	reporting sync.Mutex
}

// Run works until ctx ends, then stops the running tasks, which records them cancelled because kamar worker was
// stopped, and returns. Once Drain closes it takes no new tasks and returns when those it runs end.
func (w *Worker) Run(ctx context.Context) error {
	var mu sync.Mutex
	running := map[string]context.CancelCauseFunc{}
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
	backoff, failing := time.Second, false
	var tried time.Time
	triedVersion, wait := "", time.Duration(0)
	for ctx.Err() == nil {
		if !draining.Load() && w.Drain != nil {
			select {
			case <-w.Drain:
				draining.Store(true)
				ids := runningIDs()
				w.say("asked to stop once its tasks end: it takes no new ones, and " + waitingFor(ids))
				w.report(ids, true)
			default:
			}
		}
		ids := runningIDs()
		if draining.Load() && len(ids) == 0 {
			w.say("no task runs here any more: stopping")
			break
		}
		slots, claimWait := w.Slots, w.wait()
		if draining.Load() {
			slots, claimWait = 0, 0
		}
		// A drain cuts short the claim that waits for work, so that the server gives no task to a worker told to take
		// none, and asks again at once with no slots.
		var drain <-chan struct{}
		if !draining.Load() {
			drain = w.Drain
		}
		claimCtx, cancelClaim := context.WithCancel(ctx)
		claimed := make(chan struct{})
		go func() {
			select {
			case <-drain:
				cancelClaim()
			case <-claimed:
			}
		}()
		c, err := w.Client.Claim(claimCtx, w.Machine, slots, ids, claimWait)
		close(claimed)
		cut := claimCtx.Err() != nil
		cancelClaim()
		if ctx.Err() != nil {
			break
		}
		if err != nil && cut {
			continue
		}
		if err != nil {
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
		idle := len(ids) == 0 && len(c.Tasks) == 0
		if idle && !draining.Load() && w.outdated(c) && (c.Version != triedVersion || time.Since(tried) >= wait) {
			if c.Version != triedVersion {
				triedVersion, wait = c.Version, w.retry()
			} else {
				wait = min(wait*2, maxRetryUpdate)
			}
			tried = time.Now()
			w.say("updating kamar here to the server's version, " + c.Version)
			if err := w.Update(ctx, c.Version); err != nil {
				w.say("kamar here could not update, and tries again in " + wait.String() + ": " + err.Error())
			}
		}
		mu.Lock()
		for _, id := range c.Stop {
			if cancel, ok := running[id]; ok {
				cancel(queue.ErrStopped)
			}
		}
		mu.Unlock()
		for _, cl := range c.Clean {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := w.Exec.Factory.Cleanup(ctx, cl.Source, cl.ID); err != nil {
					w.say("removing the worktree of task " + cl.ID + ": " + err.Error())
				}
			}()
		}
		for _, ct := range c.Tasks {
			t := ct.Task
			tctx, cancel := context.WithCancelCause(tasks)
			mu.Lock()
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
	if ids := runningIDs(); len(ids) > 0 && ctx.Err() != nil {
		w.say(fmt.Sprintf("stopped with %s running: %s end cancelled, as kamar worker was stopped", plural(len(ids), "task"), strings.Join(ids, ", ")))
		mu.Lock()
		for _, cancel := range running {
			cancel(WorkerStopped{Machine: w.Machine})
		}
		mu.Unlock()
	}
	wg.Wait()
	w.report(nil, draining.Load())
	return nil
}

// WorkerStopped is why a task ends cancelled when kamar worker, which ran it, is stopped while it runs, as by SIGTERM.
type WorkerStopped struct{ Machine string }

func (e WorkerStopped) Error() string { return "kamar worker was stopped on " + e.Machine }
func (e WorkerStopped) Unwrap() error { return queue.ErrStopped }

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
	t, author, token, language := ct.Task, ct.Author, ct.GitHub, ct.Language
	w.say(t.ID + " started: " + firstLine(t.Text))
	exec := w.Exec
	exec.Record = Recorder{Client: w.Client}
	if language != "" {
		exec.Factory.Language = func() string { return language }
	}
	exec.Factory.Learn = func() bool { return ct.Learn }
	if ct.Notes != "" {
		exec.NotesFor = func(context.Context, store.Task) string { return ct.Notes }
	}
	exec.SetupFor = func(string) string { return ct.Setup }
	exec.SecretsFor = func(string) map[string]string { return ct.Secrets }
	exec.VerifyFor = func(string) string { return ct.Verify }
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
		exec.Publisher = func(ctx context.Context, source string) (factory.Publisher, error) {
			r, err := github.Upstream(ctx, source)
			if err != nil {
				return nil, err
			}
			return github.Publisher{Repo: r, Client: github.Client{Token: fresh(ctx)}}, nil
		}
	}
	if author != "" && w.Identity != nil {
		if id, ok := w.Identity(author); ok {
			exec.IdentityFor = func(string) (repo.Identity, bool) { return id, true }
		}
	}
	done := make(chan struct{})
	synced := make(chan struct{})
	go func() {
		defer close(synced)
		w.syncLogs(context.WithoutCancel(ctx), t.ID, done)
	}()
	_, err := exec.Run(ctx, t, nil)
	close(done)
	<-synced
	switch {
	case errors.Is(err, queue.ErrStopped):
		w.say(t.ID + " stopped")
	case err != nil:
		w.say(t.ID + " ended: " + err.Error())
	default:
		w.say(t.ID + " ended")
	}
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
