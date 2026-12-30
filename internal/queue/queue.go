// Package queue runs the tasks the store holds: one by hand, or as many at once as the limits allow.
package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/proc"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/secretproxy"
	"github.com/17tayyy/kamar/internal/store"
)

// Exec runs one task and records it. Publisher, when set, is how a done task that wants a pull request gets one: the
// publisher of the repository its source stands for. OnFinish, when set, hears of every task that ended, by its id,
// once it is recorded and published.
type Exec struct {
	Store *store.Store
	// Record, when set, is where how a task goes is recorded instead of the store, as on a computer that runs a task
	// for kamar's server.
	Record    Record
	Factory   factory.Factory
	Publisher func(ctx context.Context, source string) (factory.Publisher, error)
	OnFinish  func(ctx context.Context, id string)
	// OnStart, when set, hears of every task as it starts, by its id, away from the run.
	OnStart func(ctx context.Context, id string)
	// OnPlanned, when set, hears of every task whose planner made it ready for an agent, by its id, once it is recorded.
	OnPlanned func(ctx context.Context, id string)
	// IdentityFor, when set, may name who the commits of a task on a repository are by, instead of the factory's.
	IdentityFor func(source string) (repo.Identity, bool)
	// IssueFor, when set, is the task's text as its issue reads now, for its planner to read, before it runs.
	IssueFor func(ctx context.Context, t store.Task) string
	// NotesFor, when set, is what the user's brain says for a task, which its agents read, and the notes it names.
	NotesFor func(ctx context.Context, t store.Task) memory.Work
	// BrainFor, when set, is the brain the notes a task learns are judged against: its project's notes and those that
	// wait for the user, by path.
	BrainFor func(ctx context.Context, t store.Task) map[string]string
	// ShelvesFor, when set, are the shelves of the brain of a task's repository, whose notes in its brain reach its agent
	// on each file it reads or changes.
	ShelvesFor func(ctx context.Context, t store.Task) []string
	// PreferencesFor, when set, are the user's own notes, by path, which only the learning of a task weighs what it
	// learned against.
	PreferencesFor func(ctx context.Context, t store.Task) map[string]string
	// NoteWordsFor, when set, is what the user said of the notes they corrected among those the learning weighs, by path.
	NoteWordsFor func(ctx context.Context, t store.Task) map[string]string
	// DecisionsFor, when set, are the decision notes of a task's project, by path, which reach its agent and its
	// reviewer.
	DecisionsFor func(ctx context.Context, t store.Task) map[string]string
	// ShelfNotesFor, when set, are the notes of a task's shelves and the user's preferences, by path, which its agent hears of
	// on each file it reads or changes and searches, whatever kamar.yaml says of learning.
	ShelfNotesFor func(ctx context.Context, t store.Task) map[string]memory.NoteCopy
	// Steer lets the user talk to a task's agent while it implements: its run reads what they say without stopping.
	Steer bool
	// Settings, when set, are how the tasks of a repository run, as TaskOf gives them to the factory.
	Settings func(source string) config.TaskSettings
	// GatesFor, when set, is the gates a task's repository has now, which each round of a task without gates of its own
	// passes, and whether kamar.yaml has the repository; with none, a task passes the gates it was made with.
	GatesFor func(source string) ([]gates.Gate, bool)
	// SecretsFor, when set, is the secrets of a task's repository, which its run gets in its environment.
	SecretsFor func(source string) map[string]string
	// HostedFor, when set, is the secrets with hosts of a task's repository, which its run gets a marker of.
	HostedFor func(source string) []secretproxy.Secret
	// GitHubIssuesFor, when set, says whether the issues of a task's repository come from GitHub, where those its report
	// proposes are created.
	GitHubIssuesFor func(source string) bool
	// PullFor, when set, is what the agent of a task that reviews a pull request is given; without it, what the store has.
	PullFor func(ctx context.Context, t store.Task) *factory.PullAsk
	// CaptureFor, when set, reads a capture of a task by its id; without it, it is read from kamar's data here.
	CaptureFor func(ctx context.Context, task, id string) (io.ReadCloser, error)
	// Live, when set, is how often a running task's worktree is read for what it changes over its base, which is
	// recorded when it changed, and the most bytes of diffs that carries; none when every is 0.
	Live      func() (every time.Duration, limit int)
	stopEvery time.Duration
	// usage keeps the plan's usage the agents report as they run; a worker shares one among its tasks, and a run
	// without one has its own.
	usage *usageKeeper
}

// Configure has e and its factory run and publish the tasks of each repository as settings says, read each time;
// identity, when set, is who the commits of a project's author are by, when it knows them.
func (e *Exec) Configure(settings func(source string) config.TaskSettings, identity func(author string) (repo.Identity, bool)) {
	e.Factory.Configure(func() config.TaskSettings { return settings("") })
	e.Settings = settings
	e.Live = func() (time.Duration, int) {
		s := settings("")
		return s.LiveEvery, s.LiveLimit
	}
	e.IdentityFor = func(source string) (repo.Identity, bool) {
		author := settings(source).Author
		if author == "" || identity == nil {
			return repo.Identity{}, false
		}
		return identity(author)
	}
}

// Record is where a task's run is recorded: its plan usage, how it ended, its pull request, and whether someone
// asked to stop it. The store is one.
type Record interface {
	SetUsage(u agent.Usage) error
	// Finish fails with ErrNotKept when the task is no longer that run's: nothing of it is published then.
	Finish(id string, state store.State, report json.RawMessage, failure string) error
	SetPR(id string, number int, url string) error
	// SetPRText keeps in a finished task's report what kamar wrote in its pull request outside its own sections,
	// unless the task runs again.
	SetPRText(id string, text string) error
	StopAsked(id string) (bool, error)
	// TakeMessages is what the user said to the task's agent since it last asked.
	TakeMessages(id string) ([]string, error)
	// Progress keeps the report so far of a task that still runs, for it to outlast a run that dies.
	Progress(id string, report json.RawMessage) error
	// SetPlanned makes what a running task asks the task its planner made of its issue.
	SetPlanned(id, text string) error
	// LiveChanges keeps what a running task's worktree changes now, as LiveChanges in JSON; with none, that it is still
	// what it last kept.
	LiveChanges(id string, changes json.RawMessage) error
}

func (e Exec) record() Record {
	if e.Record != nil {
		return e.Record
	}
	return e.Store
}

// ErrStopped is how a task ends when someone asks to stop it while it runs; a cause that wraps it says who did.
var ErrStopped = errors.New(reason.Stopped.Text())

// ErrPaused is how a run ends when the user paused the computer that runs it: its round in flight is left cut, and its
// task goes on there, in its session, once the computer is resumed.
var ErrPaused error = paused{}

type paused struct{}

func (paused) Error() string   { return "its computer was paused" }
func (paused) Unwrap() []error { return []error{ErrStopped, factory.ErrPaused} }

// ErrNotKept is why how a run ended was not recorded: someone did something with its task while kamar's server could not
// hear of the run, as cancel it or move it to another computer, or the task starts anew.
var ErrNotKept = errors.New("how the run ended was not kept")

// Run runs a task the store has marked running, records how it ended, the plan's usage and its report, and opens
// its pull request when it is done and wants one. A failure to publish stays on the task and is returned. When
// someone asks the store to stop the task, its agent is stopped and the task ends cancelled, with ErrStopped.
func (e Exec) Run(ctx context.Context, t store.Task, onEvent func(agent.Event)) (factory.Report, error) {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	go e.watchStop(ctx, t.ID, stop)
	if e.OnStart != nil {
		go func() {
			sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
			defer cancel()
			e.OnStart(sctx, t.ID)
		}()
	}
	r, err := e.run(ctx, t, onEvent)
	if e.OnFinish != nil && !e.movedOn(t.ID, err) {
		fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		e.OnFinish(fctx, t.ID)
		cancel()
	}
	return r, err
}

// movedOn says whether a task that stopped did so for the user to move it to another computer, so it has not ended.
func (e Exec) movedOn(id string, err error) bool {
	if e.Store == nil || !errors.Is(err, ErrStopped) {
		return false
	}
	t, gerr := e.Store.Glance(id)
	return gerr == nil && t.State == store.Queued
}

// job is what a run of a task goes by: the factory, the task as it takes it, and how often what its worktree changes is
// kept, with the most bytes of diffs that carries.
type job struct {
	factory   factory.Factory
	task      factory.Task
	liveEvery time.Duration
	liveLimit int
}

// job is all the functions of e say of t, for its run.
func (e Exec) job(ctx context.Context, t store.Task) job {
	j := job{factory: e.Factory}
	if e.IdentityFor != nil {
		if id, ok := e.IdentityFor(t.Source); ok {
			j.factory.Identity = id
		}
	}
	if e.Live != nil {
		j.liveEvery, j.liveLimit = e.Live()
	}
	if e.IssueFor != nil && t.Plan {
		t.Text = e.IssueFor(ctx, t)
	}
	ft := TaskOf(t, e.settings(t.Source))
	if e.GitHubIssuesFor != nil {
		ft.GitHubIssues = e.GitHubIssuesFor(t.Source)
	}
	if e.GatesFor != nil {
		ft.GatesNow = func() []gates.Gate { return t.GatesNow(e.GatesFor) }
	}
	switch {
	case e.PullFor != nil:
		ft.Pull = e.PullFor(ctx, t)
	case t.Reviews != "":
		ft.Pull = PullAskOf(e.Store, t)
	}
	// The code of a pull request someone else opened runs with none of the project's secrets.
	if e.SecretsFor != nil && t.Reviews == "" {
		ft.Secrets = e.SecretsFor(t.Source)
	}
	if e.HostedFor != nil && t.Reviews == "" {
		ft.Hosted = e.HostedFor(t.Source)
	}
	if e.NotesFor != nil {
		w := e.NotesFor(ctx, t)
		ft.Notes, ft.NotePaths, ft.RepoName = w.Text, w.Paths, w.Repo
	}
	if e.ShelfNotesFor != nil {
		ft.ShelfNotes = e.ShelfNotesFor(ctx, t)
	}
	if e.BrainFor != nil {
		ft.Brain = e.BrainFor(ctx, t)
	}
	if e.ShelvesFor != nil {
		ft.Shelves = e.ShelvesFor(ctx, t)
	}
	if e.PreferencesFor != nil {
		ft.Preferences = e.PreferencesFor(ctx, t)
	}
	if e.NoteWordsFor != nil {
		ft.NoteWords = e.NoteWordsFor(ctx, t)
	}
	if e.DecisionsFor != nil {
		ft.Decisions = e.DecisionsFor(ctx, t)
	}
	if e.CaptureFor != nil {
		ft.OpenCapture = func(id string) (io.ReadCloser, error) { return e.CaptureFor(ctx, t.ID, id) }
	} else if len(t.Files) > 0 {
		ft.OpenCapture = func(id string) (io.ReadCloser, error) {
			return os.Open(filepath.Join(store.CapturesDir(e.Factory.Data), filepath.Base(id)))
		}
	}
	j.task = ft
	return j
}

// PullAskOf is what the agent of a task that reviews a pull request is given, as the store has it; nil when it has none.
func PullAskOf(s *store.Store, t store.Task) *factory.PullAsk {
	if s == nil || t.Reviews == "" {
		return nil
	}
	r, err := s.PullReviewOfTask(t.ID)
	if err != nil {
		return nil
	}
	var a factory.PullAsk
	if json.Unmarshal(r.Ask, &a) != nil {
		return nil
	}
	return &a
}

func (e Exec) run(ctx context.Context, t store.Task, onEvent func(agent.Event)) (factory.Report, error) {
	j := e.job(ctx, t)
	f, ft := j.factory, j.task
	t.Text = ft.Text
	// The plan's usage is kept as the agents report it, not only once the task ends, for what judges by it meanwhile.
	keep := e.usage
	if keep == nil {
		keep = newUsageKeeper(nil)
	}
	on := onEvent
	if on == nil {
		on = f.Runner.OnEvent
	}
	rec := e.record()
	onEvent = func(ev agent.Event) {
		keep.event(rec, ev)
		if on != nil {
			on(ev)
		}
	}
	ft.OnEvent = onEvent
	ft.Planned = func(text string) {
		t.Text = text
		if err := e.record().SetPlanned(t.ID, text); err != nil {
			return
		}
		if e.OnPlanned != nil {
			pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
			defer cancel()
			e.OnPlanned(pctx, t.ID)
		}
	}
	if e.Steer {
		ft.Inbox = func() []string {
			texts, _ := e.record().TakeMessages(t.ID)
			return texts
		}
	}
	// A task whose computer went off before it reported anything starts as a new one would, with what it is told: its
	// report is empty here, and null as a computer of the user's gets it.
	if t.Reply != "" && (len(t.Report) == 0 || string(t.Report) == "null") {
		ft.Reply = t.Reply
	} else if t.Reply != "" {
		var prior factory.Report
		if err := json.Unmarshal(t.Report, &prior); err != nil {
			err = fmt.Errorf("reading how the task went before: %w", err)
			return factory.Report{}, errors.Join(err, e.record().Finish(t.ID, store.Failed, t.Report, err.Error()))
		}
		ft.Reply, ft.Prior = t.Reply, &prior
	}
	// The queue hears at once that the plan is full, for nothing else to start meanwhile.
	ft.OnLimit = func(u agent.Usage) { _ = e.record().SetUsage(u) }
	p := startProgress(e.record(), t.ID)
	l := startLive(ctx, e.record(), t.ID, j.liveEvery, j.liveLimit, f.WithHarness(ft).Hidden())
	ft.Progress = func(r factory.Report) {
		l.at(r.Worktree)
		p.send(r)
	}
	var r factory.Report
	var err error
	if t.Reviews != "" && ft.Pull == nil {
		// Without what to review, it is never run as any other task.
		r, err = factory.Report{ID: t.ID, ReportOnly: true}, fmt.Errorf("kamar does not have what to review of %s", t.Reviews)
	} else {
		r, err = f.Run(ctx, ft)
	}
	// A failed push of the round before is behind: this round's branch is pushed anew.
	r.Unpushed = nil
	if err == nil && r.Publishable() {
		// Kept with the report, for its pull request and automerge to read: never only in a copy made to publish it.
		factory.CheckTests(ctx, &r)
	}
	l.stop()
	p.stop()
	// The plan's usage is read again with the next run; how the task ended is not, so it is recorded all the same.
	if u := r.Usage(); u.Status != "" {
		_ = e.record().SetUsage(u)
	}
	state, failure := store.NotDone, r.Why
	switch {
	case errors.Is(context.Cause(ctx), ErrStopped):
		err = context.Cause(ctx)
		state, failure = store.Cancelled, err.Error()
	case err != nil:
		state, failure = store.Failed, err.Error()
	case r.Question != "":
		state = store.Waiting
	case r.Done():
		state = store.Done
	case r.NeedsHuman:
		state = store.NeedsHuman
	}
	data, merr := json.Marshal(r)
	if merr != nil {
		return r, merr
	}
	if ferr := e.record().Finish(t.ID, state, data, failure); ferr != nil {
		return r, ferr
	}
	if err != nil || !r.Publishable() || !t.WantsPR {
		return r, err
	}
	// Once finished the task is no longer running, and a computer that runs it for kamar's server has its run
	// cancelled for that: publishing must not end with it.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), publishTimeout)
	defer cancel()
	if t.PRURL != "" {
		text, err := e.update(ctx, t, r)
		if err != nil {
			return e.unpublished(t.ID, r, state, data, failure, reason.UpdatingPull, err)
		}
		return e.keepPRText(t.ID, r, text)
	}
	_, text, err := e.publish(ctx, t, r)
	if err != nil {
		return e.unpublished(t.ID, r, state, data, failure, reason.Publishing, err)
	}
	return e.keepPRText(t.ID, r, text)
}

// unpublished records that publishing a finished task, or updating its pull request, which what says, failed with
// err. The task keeps its state, unless kamar could not push its branch: then its pull request lacks what the branch
// has, as the work of a round that rebased it, and the task needs a person, with why in its report.
func (e Exec) unpublished(id string, r factory.Report, state store.State, data json.RawMessage, failure string, what reason.Code, err error) (factory.Report, error) {
	why := what.With(err.Error())
	if errors.As(err, new(factory.PushFailed)) {
		state = store.NeedsHuman
		r.MarkUnpushed(why)
		var merr error
		if data, merr = json.Marshal(r); merr != nil {
			return r, merr
		}
	}
	if ferr := e.record().Finish(id, state, data, joinWhy(failure, why)); ferr != nil && !errors.Is(ferr, ErrNotKept) {
		return r, ferr
	}
	return r, fmt.Errorf("%s: %w", what.Text(), err)
}

// keepPRText keeps in a finished task's report what kamar wrote in its pull request outside its own sections, for the
// next round to know whether somebody edited it since. It touches only that, as the user may have had the task go on
// meanwhile, and nothing of a task that runs again.
func (e Exec) keepPRText(id string, r factory.Report, text string) (factory.Report, error) {
	if text == r.PRText {
		return r, nil
	}
	r.PRText = text
	return r, e.record().SetPRText(id, text)
}

// progress records the report so far of a running task away from its run, the latest only, so that a slow server
// does not hold its agents.
type progress struct {
	record Record
	id     string
	mu     sync.Mutex
	next   json.RawMessage
	wake   chan struct{}
	done   chan struct{}
}

func startProgress(record Record, id string) *progress {
	p := &progress{record: record, id: id, wake: make(chan struct{}, 1), done: make(chan struct{})}
	go func() {
		defer close(p.done)
		for range p.wake {
			p.mu.Lock()
			data := p.next
			p.next = nil
			p.mu.Unlock()
			if data != nil {
				_ = p.record.Progress(p.id, data)
			}
		}
	}()
	return p
}

func (p *progress) send(r factory.Report) {
	data, err := json.Marshal(r)
	if err != nil {
		return
	}
	p.mu.Lock()
	p.next = data
	p.mu.Unlock()
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// stop waits for what is left to record, before the task's end is.
func (p *progress) stop() {
	close(p.wake)
	<-p.done
}

// publishTimeout is the most publishing a finished task, or updating its pull request, may take.
const publishTimeout = 10 * time.Minute

// watchStop stops the task's run, with ErrStopped, once someone asks the store to stop it, or with ErrPaused once its
// computer is paused.
func (e Exec) watchStop(ctx context.Context, id string, stop context.CancelCauseFunc) {
	every := e.stopEvery
	if every <= 0 {
		every = 2 * time.Second
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			asked, err := e.record().StopAsked(id)
			if errors.Is(err, ErrPaused) {
				stop(ErrPaused)
				return
			}
			if err == nil && asked {
				stop(ErrStopped)
				return
			}
		}
	}
}

// Publish opens the pull request of a done task, or of one that needs a person, that has none yet, as when publishing
// failed the first time. A task whose branch kamar could not push has it pushed again too, and its pull request
// brought up to date when it has one; once pushed, the task is again as it was before that push failed, done when it
// was. A task another computer ran is published there, where its worktree is: the store asks that computer to, and
// Publish returns store.Elsewhere.
func (e Exec) Publish(ctx context.Context, t store.Task) (github.Opened, error) {
	opened := github.Opened{Number: t.PRNumber, URL: t.PRURL}
	var r factory.Report
	if t.PRURL != "" {
		// A report that does not read has no push to take back.
		_ = json.Unmarshal(t.Report, &r)
	}
	switch {
	case t.State != store.Done && t.State != store.NeedsHuman:
		return github.Opened{}, fmt.Errorf("task %s is %s, not done", t.ID, t.State)
	case t.PRURL != "" && r.Unpushed == nil:
		return opened, nil
	case t.Machine != "" && e.Record == nil:
		if err := e.Store.AskPublish(t.ID); err != nil {
			return github.Opened{}, err
		}
		return github.Opened{}, store.Elsewhere{Machine: t.Machine}
	}
	if err := json.Unmarshal(t.Report, &r); err != nil {
		return github.Opened{}, fmt.Errorf("task %s: reading its report: %w", t.ID, err)
	}
	// The pull request is written as the report was before the push failed: neither marked as needing a person nor
	// saying why, for that.
	state, data := t.State, t.Report
	if r.Pushed() {
		if !r.NeedsHuman {
			state = store.Done
		}
		var err error
		if data, err = json.Marshal(r); err != nil {
			return github.Opened{}, err
		}
	}
	var text string
	var err error
	if t.PRURL != "" {
		text, err = e.update(ctx, t, r)
	} else {
		opened, text, err = e.publish(ctx, t, r)
	}
	if err != nil {
		return opened, err
	}
	if err := e.record().Finish(t.ID, state, data, r.Why); err != nil {
		return opened, err
	}
	_, err = e.keepPRText(t.ID, r, text)
	return opened, err
}

func (e Exec) publish(ctx context.Context, t store.Task, r factory.Report) (github.Opened, string, error) {
	if e.Publisher == nil {
		return github.Opened{}, "", errors.New("kamar has no way to publish here")
	}
	p, err := e.Publisher(ctx, t.Source)
	if err != nil {
		return github.Opened{}, "", err
	}
	pr, text, err := e.Factory.PublishText(ctx, r, TaskOf(t, e.settings(t.Source)), p)
	if err != nil {
		return pr, "", err
	}
	return pr, text, e.record().SetPR(t.ID, pr.Number, pr.URL)
}

// TaskOf is a task of the store as the factory takes it, to run it or to write its pull request, with the settings of its
// repository: what the store and the settings say of a task reaches the factory here alone.
func TaskOf(t store.Task, s config.TaskSettings) factory.Task {
	return factory.Task{ID: t.ID, Issue: t.Issue, Source: t.Source, Base: t.Base, Text: t.Text, Gates: t.Gates, Plan: t.Plan,
		ReportOnly: t.ReportOnly, Investigates: t.ReportOnly && t.Investigates != nil, Machine: store.MachineKey(t.Machine), Moved: t.Moved(),
		Setup: s.Setup, Verify: s.Verify, MCP: s.MCP, NoFixes: s.NoFixes, MarkedPublic: s.Public, OwnIssue: t.OwnIssue, Captures: t.Files}
}

func (e Exec) settings(source string) config.TaskSettings {
	if e.Settings == nil {
		return config.TaskSettings{}
	}
	return e.Settings(source)
}

// update brings the pull request of a task that went on after it was opened up to date: it pushes the branch, once
// factory.CheckPatch finds no credential in it, and gives the pull request the title and kamar's sections of its text
// the task's report now calls for, when the publisher can, keeping what its agent or anyone else wrote in it, and
// returns what kamar wrote in it outside its sections.
func (e Exec) update(ctx context.Context, t store.Task, r factory.Report) (string, error) {
	if e.Publisher == nil {
		return r.PRText, errors.New("kamar has no way to publish here")
	}
	p, err := e.Publisher(ctx, t.Source)
	if err != nil {
		return r.PRText, err
	}
	task := TaskOf(t, e.settings(t.Source))
	public := factory.PublicOn(ctx, p, task.MarkedPublic)
	ed, ok := p.(interface {
		EditPR(ctx context.Context, number int, pr github.PR) error
	})
	if public && !r.Public {
		// The branch shows the task: its new commits stay here, but its pull request's title and text are rewritten
		// for anyone to read.
		if ok && t.PRNumber != 0 {
			if err := ed.EditPR(ctx, t.PRNumber, e.Factory.PullRequest(r, task, true)); err != nil {
				return r.PRText, err
			}
		}
		return r.PRText, factory.ErrMadePrivate
	}
	if err := factory.CheckPatch(ctx, &r); err != nil {
		return r.PRText, factory.PushFailed{Branch: r.Worktree.Branch, Err: err}
	}
	if err := p.Push(ctx, r.Worktree); err != nil {
		return r.PRText, factory.PushFailed{Branch: r.Worktree.Branch, Err: err}
	}
	return e.Factory.UpdatePR(ctx, r, task, t.PRNumber, public, p)
}

// Intake is where tasks come from besides kamar add, such as Linear: Poll queues the ones there are.
type Intake interface {
	Poll(ctx context.Context) (int, error)
}

// Worker takes queued tasks and runs up to Agents of them at once, polling Intake every PollEvery when it has one.
// Say, when set, gets a line on each task that starts or ends and on every pause; OnEvent gets every agent event
// with its task.
type Worker struct {
	Exec      Exec
	Agents    int
	Pause     plan.Limits
	Every     time.Duration
	Intake    Intake
	PollEvery time.Duration
	Say       func(string)
	OnEvent   func(task string, e agent.Event)
	// ReadUsage, when set, asks Claude Code where the plan stands without starting any task. While the queue waits for
	// the plan, the worker reads it every ReadEvery, 15 minutes unless set, and keeps it, so that a plan that starts
	// over sooner than kamar knew lets the queue go on.
	ReadUsage func(ctx context.Context) (agent.Usage, agent.Result, error)
	ReadEvery time.Duration
	// Blind, when set, says that kamar can no longer read the plan's usage, and so does not try to until the user says.
	Blind func() bool
	// Usage, when set, is the plan's usage the queue holds by, and when it was read: that of the account its tasks go
	// to. The store's usage of the tasks otherwise.
	Usage func() (agent.Usage, time.Time, error)
	// NoRoom, when set, says whether this computer's disk has no room for new work, by what it measures as it is asked.
	NoRoom func() bool
	// Stale, when set, says whether the next queued task no longer has to run, after giving it back.
	Stale func(ctx context.Context, t store.Task) bool
	// Restarted, when set, is the version kamar stopped to update itself to before it started again: the tasks it left
	// running say so.
	Restarted string
	now       func() time.Time
	wait      func(ctx context.Context, d time.Duration)
}

// DefaultReadEvery is how often the worker reads the plan's usage while the queue waits for the plan.
const DefaultReadEvery = 15 * time.Minute

// Run works until ctx ends, then lets the running tasks stop and returns. Tasks left running by a kamar that stopped
// are marked failed first.
func (w *Worker) Run(ctx context.Context) error {
	why := reason.Restarted.Text()
	if w.Restarted != "" {
		why = reason.Updated.Text("version", w.Restarted)
	}
	if err := w.onceItFits(ctx, func() error {
		if err := w.Exec.Store.SetServerSlots(max(w.Agents, 1)); err != nil {
			return err
		}
		if err := KeepLimits(w.Exec.Store, w.Pause); err != nil {
			return err
		}
		n, err := w.Exec.Store.Abandon(why, proc.Alive)
		if err == nil && n > 0 {
			w.say("%d tasks left running by a kamar that stopped are marked failed", n)
		}
		return err
	}); err != nil {
		return err
	}
	w.Exec.usage = newUsageKeeper(w.clock)
	slots := make(chan struct{}, max(w.Agents, 1))
	var wg sync.WaitGroup
	defer wg.Wait()
	paused, polled, tried, next := time.Time{}, time.Time{}, time.Time{}, time.Time{}
	held, kept, crammed, unwritten := false, false, false, false
	// The next reading is only said while the plan holds the queue and this worker will make it.
	if left, _, err := w.Exec.Store.Flag(plan.NextRead); err == nil && left != "" {
		_ = w.Exec.Store.SetFlag(plan.NextRead, "")
	}
	forget := func() {
		if !next.IsZero() {
			_ = w.Exec.Store.SetFlag(plan.NextRead, "")
			next = time.Time{}
		}
	}
	defer forget()
	for ctx.Err() == nil {
		if w.Intake != nil && w.clock().Sub(polled) >= w.pollEvery() {
			polled = w.clock()
			if _, err := w.Intake.Poll(ctx); err != nil && ctx.Err() == nil {
				w.say("taking issues: %v", err)
			}
		}
		if p, _, err := w.Exec.Store.Paused(); err == nil && p {
			forget()
			if !held {
				w.say("the queue is paused: no task starts until it is resumed")
				held = true
			}
			w.sleep(ctx, w.holdEvery())
			continue
		} else if held {
			w.say("the queue goes on")
			held = false
		}
		if on, _, why, err := w.Exec.Store.ServerHeld(); err == nil && on {
			forget()
			if !kept {
				w.say("kamar's server starts no task of its own for now, while the user's computers go on: %s", why)
				kept = true
			}
			w.sleep(ctx, w.holdEvery())
			continue
		} else if kept {
			w.say("kamar's server starts its tasks again")
			kept = false
		}
		if w.noRoom() {
			forget()
			if !crammed {
				w.say("the disk of kamar's server has no room: it starts no task of its own until it has, while the user's computers go on")
				crammed = true
			}
			w.sleep(ctx, w.holdEvery())
			continue
		} else if crammed {
			w.say("the disk of kamar's server has room again: it starts its tasks")
			crammed = false
		}
		if until, why, read := w.hold(); !until.IsZero() {
			if !until.Equal(paused) {
				w.say("paused until %s: %s", until.Local().Format("Mon 15:04"), why)
				paused = until
			}
			wait := min(until.Sub(w.clock()), w.holdEvery())
			if w.ReadUsage == nil || w.Blind != nil && w.Blind() {
				forget()
			} else {
				if at := later(read, tried).Add(w.readEvery()); !at.Equal(next) {
					next = at
					_ = w.Exec.Store.SetFlag(plan.NextRead, next.UTC().Format(time.RFC3339))
				}
				if !w.clock().Before(next) {
					tried = w.clock()
					w.readUsage(ctx)
					continue
				}
				wait = min(wait, next.Sub(w.clock()))
			}
			w.sleep(ctx, wait)
			continue
		}
		forget()
		if !paused.IsZero() {
			w.say("the plan no longer holds the queue: it goes on")
		}
		paused = time.Time{}
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return nil
		}
		// A pause of the queue, a hold of the server, a full disk or the plan's limit that began while the worker waited for a
		// slot counts before it takes a task: it gives the slot back and the next turn says why it waits.
		if p, _, err := w.Exec.Store.Paused(); err == nil && p {
			<-slots
			continue
		}
		if on, _, _, err := w.Exec.Store.ServerHeld(); err == nil && on || w.noRoom() {
			<-slots
			continue
		}
		if until, _, _ := w.hold(); !until.IsZero() {
			<-slots
			continue
		}
		if w.Stale != nil {
			if t, ok, err := w.Exec.Store.Next(""); err == nil && ok && w.Stale(ctx, t) {
				<-slots
				continue
			}
		}
		t, ok, err := w.Exec.Store.Claim()
		if err != nil || !ok {
			<-slots
			if err != nil && !store.IsFull(err) {
				return err
			}
			if err != nil && !unwritten {
				w.say("no task starts until kamar's database can be written, as its disk is full: %v", err)
			}
			unwritten = err != nil
			w.sleep(ctx, w.every())
			continue
		}
		unwritten = false
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			w.run(ctx, t)
		}()
	}
	return nil
}

func (w *Worker) noRoom() bool { return w.NoRoom != nil && w.NoRoom() }

// onceItFits does what writes to the database, and again while its disk has no room for it, until ctx ends.
func (w *Worker) onceItFits(ctx context.Context, do func() error) error {
	for said := false; ; said = true {
		err := do()
		if err == nil || !store.IsFull(err) || ctx.Err() != nil {
			return err
		}
		if !said {
			w.say("the queue waits for room on the disk of kamar's database: %v", err)
		}
		w.sleep(ctx, w.every())
	}
}

// Unread is what to log of the decisions the agent of a task asked with since began that kamar could not take, a line
// each, with why.
func Unread(id string, r factory.Report, began time.Time) []string {
	var out []string
	for _, rd := range r.Rounds {
		if rd.UnreadWhy != "" && !rd.Started.Before(began) {
			out = append(out, fmt.Sprintf("%s asked in round %d with a decision kamar could not take: %s", id, rd.Number, rd.UnreadWhy))
		}
	}
	return out
}

func (w *Worker) run(ctx context.Context, t store.Task) {
	w.say("%s started: %s", t.ID, firstLine(t.Text))
	// A kamar that stops leaves the round in flight cut, for its agent to go on from where it was.
	parent := ctx
	ctx, cut := context.WithCancelCause(context.WithoutCancel(parent))
	defer cut(nil)
	defer context.AfterFunc(parent, func() { cut(factory.ErrCut) })()
	var onEvent func(agent.Event)
	if w.OnEvent != nil {
		onEvent = func(e agent.Event) { w.OnEvent(t.ID, e) }
	}
	began := time.Now()
	r, err := w.Exec.Run(ctx, t, onEvent)
	for _, l := range Unread(t.ID, r, began) {
		w.say("%s", l)
	}
	switch {
	case errors.Is(err, ErrStopped):
		w.say("%s stopped on request", t.ID)
	case err != nil:
		w.say("%s failed: %v", t.ID, err)
	case r.Done():
		w.say("%s done in %s", t.ID, plural(len(r.Rounds), "round"))
	case r.Question != "":
		w.say("%s asks the user: %s", t.ID, firstLine(r.Question))
	case r.NeedsHuman:
		w.say("%s needs a human: %s", t.ID, r.Why)
	default:
		w.say("%s not done: %s", t.ID, r.Why)
	}
}

// paused says until when the queue waits for the plan, and why; zero while it may take tasks.
func (w *Worker) paused() (time.Time, string) {
	until, why, _ := w.hold()
	return until, why
}

// hold is paused, with when the usage that holds the queue was read.
func (w *Worker) hold() (time.Time, string, time.Time) {
	usage := w.Exec.Store.Usage
	if w.Usage != nil {
		usage = w.Usage
	}
	u, read, err := usage()
	if err != nil {
		return time.Time{}, "", time.Time{}
	}
	until, why := w.Pause.Wait(u, w.clock())
	return until, why, read
}

// readUsage asks Claude Code where the plan stands and keeps it, and what reading it cost, apart from any task.
func (w *Worker) readUsage(ctx context.Context) {
	u, res, err := w.ReadUsage(ctx)
	if res.Subtype != "" || res.CostUSD > 0 {
		if rerr := w.Exec.Store.AddUsageRead(store.UsageRead{At: w.clock(), USD: res.CostUSD, Tokens: res.Tokens,
			Seconds: int64(res.Duration.Seconds())}); rerr != nil {
			w.say("keeping what reading the plan's usage cost: %v", rerr)
		}
	}
	if err != nil {
		if ctx.Err() == nil {
			w.say("reading the plan's usage: %v", err)
		}
		return
	}
	if err := w.Exec.Store.SetUsageAt(u, w.clock()); err != nil {
		w.say("keeping the plan's usage: %v", err)
		return
	}
	w.say("the plan's usage, read again: %s", u)
}

func (w *Worker) readEvery() time.Duration {
	if w.ReadEvery > 0 {
		return w.ReadEvery
	}
	return DefaultReadEvery
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func (w *Worker) sleep(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	if w.wait != nil {
		w.wait(ctx, d)
		return
	}
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

func (w *Worker) holdEvery() time.Duration {
	return min(w.every(), 2*time.Second)
}

func (w *Worker) pollEvery() time.Duration {
	if w.PollEvery > 0 {
		return w.PollEvery
	}
	return 2 * time.Minute
}

func (w *Worker) every() time.Duration {
	if w.Every > 0 {
		return w.Every
	}
	return 2 * time.Second
}

func (w *Worker) clock() time.Time {
	if w.now != nil {
		return w.now()
	}
	return time.Now()
}

func (w *Worker) say(format string, args ...any) {
	if w.Say != nil {
		w.Say(fmt.Sprintf(format, args...))
	}
}

func joinWhy(why, more string) string {
	if why == "" {
		return more
	}
	return why + "; " + more
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

func firstLine(s string) string {
	for i, r := range s {
		if r == '\n' {
			return s[:i]
		}
	}
	return s
}
