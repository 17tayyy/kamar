package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/remote"
	"github.com/17tayyy/kamar/internal/store"
)

func newWatchCmd() *cobra.Command {
	var w taskWatch
	var on []string
	var local bool
	cmd := &cobra.Command{
		Use:   "watch",
		Short: "Print a line each time a task this Claude Code session follows is done, asks something or stops",
		Long: `Print a line each time a task this Claude Code session queued or follows is done, waits for the user, stops
short or is cancelled, and nothing for the rounds in between. The session is the one CLAUDE_CODE_SESSION_ID names;
--task, --repo, --project and --all watch something else instead. It ends once every task it watches has ended:
done, not done, needing a person, failed or cancelled, and not while one waits for the user. A task in the backlog
that only the user starts does not keep it going until it starts, when it counts again; start_task reminds the
session to start a watch if none runs by then. One the factory starts on its own keeps it going: an automatic task
while the factory works alone, and a manual one too while it takes manual tasks, unless it goes after a task that
waits for someone: one that never gets in, needs a person, has its pull request waiting to be merged or only the
user starts. A task that waits for the user's
OK may still start without start_task, approved in the app: no reminder comes then, and the hooks of kamar's plugin
tell the session how it ends with the user's next message, unless a watch is started again. It never ends with
--repo, --project or --all, nor while the session follows an issue, a repository, a project or all, which new tasks
may join.

A task done that wants a pull request is told once it has one, waiting for it up to three minutes, and the watch
does not end meanwhile; if none opens by then, its line says so and why, when kamar knows.

It remembers in a file what it printed, so that started again it prints what happened meanwhile and never the
same line twice. Of an issue, a repository, a project or all, a session hears what changes since it follows them,
and not what had ended, stopped or waited by then. A session's watches share that file with the hooks of kamar's
plugin, which tell the session the same lines with each message of the user: what one told, the others do not tell
again. Run from Claude Code with Monitor, each line wakes the session. While it watches a session's tasks, it leaves
a sign that it runs, so that kamar mcp stops reminding the session to start one.

On a computer connected with kamar worker connect it watches that server's tasks, as kamar mcp does.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var err error
			if w.on, err = parseOn(on); err != nil {
				return err
			}
			w.session = mcp.CleanSession(os.Getenv("CLAUDE_CODE_SESSION_ID"))
			if w.session == "" && len(w.tasks) == 0 && w.repo == "" && w.project == "" && !w.all {
				return errors.New("this is not a Claude Code session, which CLAUDE_CODE_SESSION_ID would name: say what to watch with --task, --repo, --project or --all")
			}
			if w.statePath, err = watchStatePath(w.scope()); err != nil {
				return err
			}
			w.out, w.errs = cmd.OutOrStdout(), cmd.ErrOrStderr()
			ctx := cmd.Context()
			if w.followsSession() {
				// Stopped, as Monitor does once its timeout is over, it takes its sign of life away before it ends.
				var stop context.CancelFunc
				ctx, stop = signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
				defer stop()
				defer keepWatchAlive(w.session)()
			}
			if checked, ok := ctx.Value(watchChecked{}).(func(over bool)); ok {
				w.checked = checked
			}
			changes, done, err := w.connect(ctx, local)
			if err != nil {
				return err
			}
			defer done()
			return w.run(ctx, changes)
		},
	}
	cmd.Flags().StringSliceVar(&w.tasks, "task", nil, "watch these tasks, by id")
	cmd.Flags().StringVar(&w.repo, "repo", "", "watch every task of this repository")
	cmd.Flags().StringVar(&w.project, "project", "", "watch every task of this project")
	cmd.Flags().BoolVar(&w.all, "all", false, "watch every task")
	cmd.Flags().StringSliceVar(&on, "on", nil, "print only these: done, waiting, stopped (not_done, needs_human, failed), cancelled")
	cmd.Flags().BoolVar(&local, "local", false, "watch this computer's kamar, even when it is connected to a server")
	cmd.MarkFlagsMutuallyExclusive("task", "repo", "project", "all")
	return cmd
}

// connect points the watch at the tasks of kamar's server when this computer is connected to one with kamar worker
// connect, as kamar mcp does, and else, or with local, at this computer's kamar. It returns what signals each change
// and what to call once the watch ends.
func (w *taskWatch) connect(ctx context.Context, local bool) (changes <-chan struct{}, done func(), err error) {
	if !local {
		if wc, err := loadWorker(); err == nil {
			c := wc.client()
			c.HTTP = &http.Client{Timeout: time.Minute}
			c.Session = w.session
			w.call = remoteCall(c)
			return remoteChanges(ctx, c, w.errs), func() {}, nil
		}
	}
	cfg, err := config.Open("")
	if err != nil {
		return nil, nil, err
	}
	k, err := open()
	if err != nil {
		return nil, nil, err
	}
	apps, err := k.local(cfg)
	if err != nil {
		k.Close()
		return nil, nil, err
	}
	w.call = localCall(apps.Tools, w.session)
	return storeChanges(ctx, k.store, 2*time.Second), func() { k.Close() }, nil
}

// watchChecked is the key of a func(over bool) in kamar watch's context that hears after each look at the tasks
// whether the watch is over: from outside, a watch that ended on its own and one cut short look the same.
type watchChecked struct{}

// taskWatch prints a line for each change that asks something of the user in the tasks it watches: those the session
// follows, or those its flags name.
type taskWatch struct {
	session       string
	tasks         []string
	repo, project string
	all           bool
	// on are the states worth a line, all of them when empty.
	on        map[store.State]bool
	statePath string
	call      func(ctx context.Context, tool string, args map[string]any) (json.RawMessage, error)
	out, errs io.Writer

	// prWait is how long a done task waits for its pull request before its line is printed without it.
	prWait time.Duration
	// now and after are its clock, the real one when nil; checked, when set, hears after each check whether the
	// watch is over.
	now     func() time.Time
	after   func(time.Duration) <-chan time.Time
	checked func(over bool)

	// stay keeps it watching after every task it watches has ended, for new ones to join, and says nothing when the
	// session follows none yet.
	stay bool
	// tell, when set, takes each change in place of the line printed on out, with how many more the same look found
	// after it; afterLook, when set, runs after each look.
	tell      func(t watched, more int)
	afterLook func(ctx context.Context)

	seen map[string]string
	held map[string]heldLine
	// quiet are the tasks in seen as they still stand that were never told, as they stood so before the session followed
	// what takes them in: followed by its id, one is told.
	quiet  map[string]bool
	fresh  bool
	looked bool
}

// heldLine is a done task whose line waits for its pull request: the change it is about, and since when.
type heldLine struct {
	Key   string    `json:"key"`
	Since time.Time `json:"since"`
}

const prWait = 3 * time.Minute

// watched is a task as the tools list it, with what a line needs.
type watched struct {
	ID          string `json:"id"`
	State       string `json:"state"`
	Repo        string `json:"repo"`
	Issue       string `json:"issue"`
	Task        string `json:"task"`
	PR          string `json:"pr"`
	Why         string `json:"why"`
	Question    string `json:"question"`
	Secret      string `json:"secret"`
	Ended       string `json:"ended"`
	WantsPR     bool   `json:"wants_pr"`
	ReportOnly  bool   `json:"report_only"`
	BackInQueue bool   `json:"back_in_queue"`
	QueuedAgain string `json:"queued_again,omitempty"`
	StartsAlone bool   `json:"starts_alone"`
	GatesPassed *bool  `json:"gates_passed"`
	// FollowedSince is since when the session follows what takes the task in; empty for one it follows by its id, and
	// for any from a server too old to say it.
	FollowedSince string `json:"followed_since,omitempty"`
	// byID says the session follows it by its id.
	byID   bool
	Review *struct {
		Approved bool   `json:"approved"`
		Summary  string `json:"summary"`
	} `json:"review"`
}

var notable = []store.State{store.Done, store.Waiting, store.NotDone, store.NeedsHuman, store.Failed, store.Cancelled}

func parseOn(names []string) (map[store.State]bool, error) {
	if len(names) == 0 {
		return nil, nil
	}
	on := map[store.State]bool{}
	for _, n := range names {
		switch n = strings.ToLower(strings.TrimSpace(n)); n {
		case "stopped":
			on[store.NotDone], on[store.NeedsHuman], on[store.Failed] = true, true, true
		case "done", "waiting", "not_done", "needs_human", "failed", "cancelled":
			on[store.State(n)] = true
		default:
			return nil, fmt.Errorf("--on %q: say done, waiting, stopped, not_done, needs_human, failed or cancelled", n)
		}
	}
	return on, nil
}

// followsSession says whether it watches the tasks the session queued or follows, and not what its flags name.
func (w *taskWatch) followsSession() bool {
	return w.session != "" && len(w.tasks) == 0 && w.repo == "" && w.project == "" && !w.all
}

// A kamar watch of a session's tasks renews its sign of life every watchAliveEvery; a sign older than watchAliveFor
// is of one that died without taking it away.
const (
	watchAliveEvery = 30 * time.Second
	watchAliveFor   = 2 * time.Minute
)

// watchAliveDir holds the signs of life of a session's kamar watches, a file for each, named by its process.
func watchAliveDir(session string) (string, error) {
	dir, err := brainStateDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(session))
	return filepath.Join(dir, "watch", "alive", hex.EncodeToString(sum[:8])), nil
}

// keepWatchAlive leaves this process's sign of life for the session and renews it until stop, which takes it away.
// It first takes away the stale signs of every session, left by watches that died without stop.
func keepWatchAlive(session string) (stop func()) {
	dir, err := watchAliveDir(session)
	if err != nil {
		return func() {}
	}
	if sessions, err := os.ReadDir(filepath.Dir(dir)); err == nil {
		for _, e := range sessions {
			if e.IsDir() {
				freshWatchSigns(filepath.Join(filepath.Dir(dir), e.Name()), time.Now())
			}
		}
	}
	path := filepath.Join(dir, strconv.Itoa(os.Getpid()))
	touch := func() {
		if os.MkdirAll(dir, 0o700) == nil {
			_ = os.WriteFile(path, []byte(time.Now().UTC().Format(time.RFC3339)), 0o600)
		}
	}
	touch()
	done, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		tick := time.NewTicker(watchAliveEvery)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				touch()
			}
		}
	}()
	return func() {
		close(done)
		<-ended
		os.Remove(path)
		os.Remove(dir)
	}
}

// watchRunning says whether the session has a kamar watch of its tasks running: one whose sign of life is fresh.
func watchRunning(session string, now time.Time) bool {
	dir, err := watchAliveDir(session)
	if err != nil {
		return false
	}
	return freshWatchSigns(dir, now)
}

// freshWatchSigns says whether a session's folder of signs of life has a fresh one, and takes away the stale ones, and
// the folder once it is empty.
func freshWatchSigns(dir string, now time.Time) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	fresh := false
	for _, e := range entries {
		info, err := e.Info()
		switch {
		case err != nil:
		case now.Sub(info.ModTime()) < watchAliveFor:
			fresh = true
		default:
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	if !fresh {
		// Only an empty folder goes: a sign left meanwhile keeps it.
		os.Remove(dir)
	}
	return fresh
}

// scope names what this watch watches, and which lines it prints, for its file.
func (w *taskWatch) scope() string {
	var s string
	switch {
	case len(w.tasks) > 0:
		ids := slices.Clone(w.tasks)
		slices.Sort(ids)
		s = "tasks:" + strings.Join(ids, ",")
	case w.repo != "":
		s = "repo:" + strings.ToLower(w.repo)
	case w.project != "":
		s = "project:" + w.project
	case w.all:
		s = "all"
	default:
		// Every watch and hook of a session shares what it was told, whatever lines each prints.
		return "session:" + w.session + "|on:"
	}
	var on []string
	for st := range w.on {
		on = append(on, string(st))
	}
	slices.Sort(on)
	return s + "|on:" + strings.Join(on, ",")
}

func watchStatePath(scope string) (string, error) {
	dir, err := brainStateDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(scope))
	return filepath.Join(dir, "watch", hex.EncodeToString(sum[:8])+".json"), nil
}

// fetch reads the tasks watched, whether new ones may join them, and which of them were named one by one.
func (w *taskWatch) fetch(ctx context.Context) (tasks []watched, endless bool, named map[string]bool, err error) {
	named = map[string]bool{}
	list := func(args map[string]any) error {
		args["limit"] = 200
		raw, err := w.call(ctx, "list_tasks", args)
		if err != nil {
			return err
		}
		return json.Unmarshal(raw, &tasks)
	}
	switch {
	case len(w.tasks) > 0:
		for _, id := range w.tasks {
			raw, err := w.call(ctx, "get_task", map[string]any{"id": id, "short": true})
			if err != nil {
				return nil, false, nil, err
			}
			var t watched
			if err := json.Unmarshal(raw, &t); err != nil {
				return nil, false, nil, err
			}
			tasks = append(tasks, t)
			named[t.ID] = true
		}
		return tasks, false, named, nil
	case w.repo != "":
		return tasks, true, named, list(map[string]any{"repo": w.repo})
	case w.project != "":
		return tasks, true, named, list(map[string]any{"project": w.project})
	case w.all:
		return tasks, true, named, list(map[string]any{})
	}
	raw, err := w.call(ctx, "following", map[string]any{})
	if err != nil {
		return nil, false, nil, err
	}
	var f mcp.FollowingView
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, false, nil, err
	}
	if err := list(map[string]any{"followed": true}); err != nil {
		return nil, false, nil, err
	}
	for i, t := range tasks {
		tasks[i].byID = slices.Contains(f.Tasks, t.ID)
		if tasks[i].byID || (t.FollowedSince == "" && t.Issue != "" && slices.ContainsFunc(f.Issues, func(i string) bool { return strings.EqualFold(i, t.Issue) })) {
			named[t.ID] = true
		}
	}
	return tasks, f.Endless(), named, nil
}

// check compares the tasks with how they stood before, prints a line for each change that asks something of the
// user, and says whether nothing it watches can change any more and, while a line waits for a pull request, when to
// check again.
func (w *taskWatch) check(ctx context.Context) (over bool, wake time.Time, err error) {
	news, _, over, wake, err := w.look(ctx)
	if err != nil {
		return false, time.Time{}, err
	}
	for i, t := range news {
		if w.tell != nil {
			w.tell(t, len(news)-1-i)
			continue
		}
		fmt.Fprintln(w.out, newsLine(t))
	}
	if w.afterLook != nil {
		w.afterLook(ctx)
	}
	return over && !w.stay, wake, nil
}

// look compares the tasks with what the session was last told, in the file it shares with every watch and hook of
// the same session, and records as told the changes it returns in news. It gives every task it watches too.
func (w *taskWatch) look(ctx context.Context) (news, tasks []watched, over bool, wake time.Time, err error) {
	unlock, err := lockWatchState(ctx, w.statePath)
	if err != nil {
		return nil, nil, false, time.Time{}, err
	}
	defer unlock()
	// The tasks are read with the lock held, so that a look that read them earlier never records an older state over
	// what another one told; a read that takes longer than the lock is held for is given up.
	ctx, cancel := context.WithTimeout(ctx, watchLockHeld)
	defer cancel()
	tasks, endless, named, err := w.fetch(ctx)
	if err != nil {
		return nil, nil, false, time.Time{}, err
	}
	w.load()
	now := w.clock()
	wait := w.prWait
	if wait == 0 {
		wait = prWait
	}
	ids := map[string]bool{}
	if w.fresh && !w.looked && len(tasks) == 0 && !endless && !w.stay {
		fmt.Fprintln(w.errs, "kamar watch: nothing to watch: this session has queued or followed no task yet")
	}
	w.looked = true
	slices.SortStableFunc(tasks, func(a, b watched) int { return strings.Compare(a.Ended, b.Ended) })
	pending := false
	for _, t := range tasks {
		st := store.State(t.State)
		// A task of the backlog that only the user starts keeps nothing waiting until they do, which may be never: once
		// started it counts again, and start_task reminds the session to start a watch if this one ended meanwhile. One
		// the factory working alone starts on its own, with no start_task to remind it, keeps counting.
		if (st == store.Backlog && t.StartsAlone) || st == store.Queued || st == store.Running || st == store.Waiting || t.State == "stopping" {
			pending = true
		}
		ids[t.ID] = true
		key := t.State + "@" + t.Ended
		before, had := w.seen[t.ID]
		old, dated := beforeFollowed(t)
		if !dated {
			// The first time, what ended before is news only for what the session named one by one.
			old = !had && w.fresh && !named[t.ID]
		}
		worth := slices.Contains(notable, st) || backToQueue(t)
		unheard := t.byID && w.quiet[t.ID]
		if (before == key && !unheard) || !worth || old {
			if before != key {
				delete(w.quiet, t.ID)
				if worth {
					w.quiet[t.ID] = true
				}
			}
			w.seen[t.ID] = key
			delete(w.held, t.ID)
			continue
		}
		if w.on != nil && !w.on[st] && !(backToQueue(t) && w.on[store.Failed]) {
			// Left untold, for the hooks and the watches of the same session that do tell it.
			delete(w.held, t.ID)
			continue
		}
		if st == store.Done && t.WantsPR && t.PR == "" && t.Why == "" {
			h, ok := w.held[t.ID]
			if !ok || h.Key != key {
				h = heldLine{Key: key, Since: now}
				if ended, err := time.Parse(time.RFC3339Nano, t.Ended); err == nil && ended.Before(now) {
					h.Since = ended
				}
			}
			if until := h.Since.Add(wait); now.Before(until) {
				w.held[t.ID] = h
				if wake.IsZero() || until.Before(wake) {
					wake = until
				}
				continue
			}
		}
		w.seen[t.ID] = key
		delete(w.held, t.ID)
		delete(w.quiet, t.ID)
		news = append(news, t)
	}
	for id := range w.held {
		if !ids[id] {
			delete(w.held, id)
		}
	}
	if err := ctx.Err(); err != nil {
		// Whoever gave up waiting tells nothing: none of it is recorded as told.
		return nil, nil, false, time.Time{}, err
	}
	// A session that follows nothing leaves no file behind.
	if !w.fresh || len(tasks) > 0 || endless {
		if err := w.save(); err != nil {
			return nil, nil, false, time.Time{}, err
		}
	}
	return news, tasks, !endless && !pending && len(w.held) == 0, wake, nil
}

// watchLockHeld is the longest a look holds the lock of a session's file; one held longer was left by a look that
// died, and is taken.
const watchLockHeld = 20 * time.Second

// lockWatchState keeps the file of what a session was told for one look at a time, among its watches and hooks.
func lockWatchState(ctx context.Context, path string) (unlock func(), err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	lock := path + ".lock"
	for {
		f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			f.Close()
			return func() { os.Remove(lock) }, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		if info, err := os.Stat(lock); err == nil && time.Since(info.ModTime()) > watchLockHeld+10*time.Second {
			os.Remove(lock)
			continue
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// load reads what the session was told, again on each look, since its other watches and hooks may have told it more.
func (w *taskWatch) load() {
	w.fresh, w.seen, w.held, w.quiet = false, map[string]string{}, map[string]heldLine{}, map[string]bool{}
	data, err := os.ReadFile(w.statePath)
	if err != nil {
		w.fresh = true
		return
	}
	var st struct {
		Seen  map[string]string   `json:"seen"`
		Held  map[string]heldLine `json:"held"`
		Quiet map[string]bool     `json:"quiet"`
	}
	if json.Unmarshal(data, &st) != nil || st.Seen == nil {
		w.fresh = true
		return
	}
	w.seen = st.Seen
	if st.Held != nil {
		w.held = st.Held
	}
	if st.Quiet != nil {
		w.quiet = st.Quiet
	}
}

func (w *taskWatch) save() error {
	data, err := json.Marshal(map[string]any{"scope": w.scope(), "seen": w.seen, "held": w.held, "quiet": w.quiet})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(w.statePath), 0o700); err != nil {
		return err
	}
	tmp := w.statePath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, w.statePath)
}

// run checks at once, on each change and when a line stops waiting for its pull request, until nothing it watches can
// change or ctx ends. A check that fails after the first is said and tried again on the next change.
func (w *taskWatch) run(ctx context.Context, changes <-chan struct{}) error {
	over, wake, err := w.check(ctx)
	if err != nil {
		return err
	}
	w.heard(over)
	failing := false
	for !over {
		var timeout <-chan time.Time
		var timer *time.Timer
		if !wake.IsZero() {
			if w.after != nil {
				timeout = w.after(wake.Sub(w.clock()))
			} else {
				timer = time.NewTimer(time.Until(wake))
				timeout = timer.C
			}
		}
		select {
		case <-ctx.Done():
		case <-changes:
		case <-timeout:
		}
		if timer != nil {
			timer.Stop()
		}
		if ctx.Err() != nil {
			return nil
		}
		var next time.Time
		over, next, err = w.check(ctx)
		switch {
		case err != nil && ctx.Err() != nil:
			return nil
		case err != nil && !failing:
			fmt.Fprintln(w.errs, "kamar watch: "+err.Error()+"; trying again on the next change")
		}
		failing = err != nil
		if err == nil {
			wake = next
			w.heard(over)
		} else if !wake.IsZero() {
			wake = w.clock().Add(10 * time.Second)
		}
	}
	return nil
}

func (w *taskWatch) clock() time.Time {
	if w.now != nil {
		return w.now()
	}
	return time.Now()
}

func (w *taskWatch) heard(over bool) {
	if w.checked != nil {
		w.checked(over)
	}
}

// newsLine is one line for a change: what came of the task, and what it asks of the user.
func newsLine(t watched) string {
	head := "kamar task " + t.ID
	where := ""
	if t.Repo != "" {
		where = " (" + t.Repo + ")"
	}
	what := oneLine(t.Task, 120)
	why := oneLine(t.Why, 400)
	if why == "" {
		why = what
	}
	switch store.State(t.State) {
	case store.Done:
		var parts []string
		switch {
		case t.PR != "":
			parts = append(parts, "pull request "+t.PR)
		case t.ReportOnly:
			parts = append(parts, "its report is ready")
		case !t.WantsPR:
			parts = append(parts, "no pull request")
		case t.Why != "":
			parts = append(parts, "pull request not opened: "+oneLine(t.Why, 400))
		default:
			parts = append(parts, "pull request not opened")
		}
		switch {
		case t.GatesPassed == nil:
		case *t.GatesPassed:
			parts = append(parts, "gates passed")
		default:
			parts = append(parts, "gates failed")
		}
		switch {
		case t.Review == nil:
		case t.Review.Approved:
			parts = append(parts, "reviewer approved: "+oneLine(t.Review.Summary, 300))
		default:
			parts = append(parts, "reviewer did not approve: "+oneLine(t.Review.Summary, 300))
		}
		return head + " done" + where + ": " + what + ". " + strings.Join(parts, "; ")
	case store.Waiting:
		if t.Secret != "" {
			return head + " waits for the secret " + t.Secret + where + ", which the user stores in kamar's app: " + what
		}
		return head + " asks the user" + where + ": " + oneLine(t.Question, 1500)
	case store.NotDone:
		return head + " not done" + where + ": " + why
	case store.NeedsHuman:
		return head + " needs a person" + where + ": " + why
	case store.Failed:
		return head + " failed" + where + ": " + why
	case store.Cancelled:
		return head + " cancelled" + where + ": " + what
	case store.Queued:
		if t.BackInQueue {
			return head + " queued again" + where + ": " + why
		}
	}
	return head + " " + t.State + where
}

// beforeFollowed says whether a task already stood as it does when the session followed what takes it in, and whether
// kamar gave the dates to tell. They are to the second: what changed in the same one counts as after, to miss nothing.
func beforeFollowed(t watched) (old, dated bool) {
	changed := t.Ended
	if backToQueue(t) {
		changed = t.QueuedAgain
	}
	since, err := time.Parse(time.RFC3339, t.FollowedSince)
	if err != nil {
		return false, false
	}
	at, err := time.Parse(time.RFC3339, changed)
	return err == nil && at.Before(since), err == nil
}

// backToQueue says whether kamar queued a task again on its own, as when the computer running it stopped answering.
func backToQueue(t watched) bool { return store.State(t.State) == store.Queued && t.BackInQueue }

// oneLine is text on a single line, cut to n characters.
func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// localCall runs the tools of this computer's kamar as the session.
func localCall(s *mcp.Server, session string) func(context.Context, string, map[string]any) (json.RawMessage, error) {
	return func(ctx context.Context, tool string, args map[string]any) (json.RawMessage, error) {
		raw, _ := json.Marshal(args)
		out, err := s.Call(mcp.WithSession(ctx, session), tool, raw)
		if err != nil {
			return nil, err
		}
		return json.Marshal(out)
	}
}

// remoteCall runs the tools of kamar's server, as kamar mcp does for the session.
func remoteCall(c remote.Client) func(context.Context, string, map[string]any) (json.RawMessage, error) {
	return func(ctx context.Context, tool string, args map[string]any) (json.RawMessage, error) {
		msg, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": tool, "arguments": args}})
		raw, err := c.MCP(ctx, msg)
		if err != nil {
			return nil, err
		}
		var res struct {
			Result *struct {
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
				IsError bool `json:"isError"`
			} `json:"result"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			return nil, fmt.Errorf("the server's answer: %w", err)
		}
		switch {
		case res.Error != nil:
			return nil, errors.New(res.Error.Message)
		case res.Result == nil || len(res.Result.Content) == 0:
			return nil, errors.New("the server's answer has no content")
		case res.Result.IsError:
			return nil, errors.New(res.Result.Content[0].Text)
		}
		return json.RawMessage(res.Result.Content[0].Text), nil
	}
}

// remoteChanges signals each time the server says something changed, and when it connects again after the
// connection dropped, since something may have changed meanwhile. It says on errs the first error of each series of
// attempts that could not connect.
func remoteChanges(ctx context.Context, c remote.Client, errs io.Writer) <-chan struct{} {
	changes := make(chan struct{}, 1)
	signal := func() {
		select {
		case changes <- struct{}{}:
		default:
		}
	}
	go func() {
		wait := time.Second
		failing := false
		for ctx.Err() == nil {
			start := time.Now()
			connected := false
			err := c.Events(ctx, func(kind string) {
				connected = true
				if kind == "changed" || kind == "hello" {
					signal()
				}
			})
			switch {
			case connected:
				failing = false
			case ctx.Err() == nil && !failing:
				failing = true
				fmt.Fprintln(errs, "kamar watch: cannot listen to the server's events: "+err.Error()+"; trying again")
			}
			if time.Since(start) > time.Minute {
				wait = time.Second
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			wait = min(wait*2, 30*time.Second)
		}
	}()
	return changes
}

// storeChanges signals each time this computer's store changes, looking every so often.
func storeChanges(ctx context.Context, s *store.Store, every time.Duration) <-chan struct{} {
	changes := make(chan struct{}, 1)
	go func() {
		last, _ := s.Version()
		tick := time.NewTicker(every)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			if v, err := s.Version(); err == nil && v != last {
				last = v
				select {
				case changes <- struct{}{}:
				default:
				}
			}
		}
	}()
	return changes
}
