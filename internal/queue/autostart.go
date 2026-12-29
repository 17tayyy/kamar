package queue

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/store"
)

// Autostart has the factory work alone: it queues the automatic tasks of the backlog, in its order, as Store.Begin
// does, and makes the tasks of the issues of kamar's own that start on their own, once the switch of Settings is on, the tasks each goes after are in, its computer has a free slot and the
// plan allows it. An automatic task whose task before it ended without getting in goes back to manual.
type Autostart struct {
	Store    *store.Store
	Settings func() config.Autostart
	Pause    plan.Limits
	// Agents is how many tasks kamar's server runs at once.
	Agents int
	// Machine, when set, is where a task with no computer of its own runs, as kamar's settings say now; kamar's
	// server when it says nothing.
	Machine func() string
	// Overlaps, when set, is the other work on the files of a task it starts, to say as it does.
	Overlaps func(id string) []factory.Overlap
	// IssueTask, when set, is the task that carries an issue of kamar's own out, as kamar.yaml has its repository now.
	IssueTask func(store.OwnIssue) (store.Task, error)
	// HasRepo, when set, says whether a repository, by its source, is still one of kamar's: an issue of another cannot start.
	HasRepo func(source string) bool
	Every   time.Duration
	Say     func(string)
	now     func() time.Time
	wait    func(ctx context.Context, d time.Duration)
}

// Why a task of the backlog does not start now.
const (
	WaitsManual  = "manual"
	WaitsAfter   = "after"
	WaitsFailed  = "after_failed"
	WaitsOff     = "off"
	WaitsPaused  = "paused"
	WaitsPlan    = "plan"
	WaitsMachine = "machine_off"
	// WaitsUpdate is a computer that updates kamar, and takes no new tasks until it has.
	WaitsUpdate = "machine_updating"
	// WaitsResume is a computer the user paused, which starts no task until it is resumed.
	WaitsResume = "machine_paused"
	// WaitsRoom is a computer whose disk has no room for new work, which starts no task until it has it.
	WaitsRoom = "machine_no_room"
	WaitsSlot = "slot"
	// WaitsRepo is a computer that does not take the tasks of the repository, as Settings say.
	WaitsRepo = "machine_repo"
	// WaitsNoRepo is an issue nobody said the repository of, or of one that is no longer kamar's.
	WaitsNoRepo = "no_repo"
	WaitsOK     = "ok"
)

// WaitsForAny is what a task of the repository at source that any computer may run waits for while none of places can take
// it: that one updates, WaitsUpdate, paused or not; that one takes the repository, WaitsRepo, when one is on and does not;
// that one that takes it has room on its disk, WaitsRoom; that the user resumes one, WaitsResume; or that one is on,
// WaitsMachine. One that is on and cannot go on with a task that
// ranOn, unless anew, as Place.Follows says, has to update too.
func WaitsForAny(places []store.Place, source, ranOn string, anew bool) string {
	var other, paused, full bool
	for _, p := range places {
		switch takes := p.TakesAny(source); {
		case !p.AnyToo:
		case takes && (p.Updating || p.On && !p.Follows(ranOn, anew)):
			return WaitsUpdate
		case p.Paused:
			paused = true
		case takes && p.NoRoom:
			full = true
		case !takes && (p.On || p.Updating || p.NoRoom):
			other = true
		}
	}
	switch {
	case other:
		return WaitsRepo
	case full:
		return WaitsRoom
	case paused:
		return WaitsResume
	}
	return WaitsMachine
}

// Outlook is where a task of the backlog, or an open issue of kamar's own, stands to start: on which computer it would run, "" for kamar's server, and
// whether it starts now or what it waits for, with the tasks before it still not in and until when the plan holds.
type Outlook struct {
	Task string `json:"task,omitempty"`
	// Issue is the reference of an issue, which has no task yet. After has issues by their references too.
	Issue   string    `json:"issue,omitempty"`
	Auto    bool      `json:"auto"`
	Now     bool      `json:"now"`
	Machine string    `json:"machine"`
	Waits   string    `json:"waits,omitempty"`
	After   []string  `json:"after,omitempty"`
	Until   time.Time `json:"until,omitzero"`
	// Position is its place in the one order of the tasks and the issues, from 0.
	Position int `json:"-"`
}

// waiter is a task of the backlog or an open issue of kamar's own, as pass takes both.
type waiter struct {
	task     *store.Task
	issue    *store.OwnIssue
	source   string
	title    string
	start    store.Start
	pulls    bool
	after    []string
	machine  string
	placed   bool
	position int
	created  time.Time
}

func (w waiter) name() string {
	if w.issue != nil {
		return w.issue.Ref
	}
	return w.task.ID
}

// waiters are the tasks of the backlog and the open issues, in their one order.
func waiters(backlog []store.Task, issues []store.OwnIssue, manual bool) []waiter {
	var out []waiter
	for i := range backlog {
		t := &backlog[i]
		out = append(out, waiter{task: t, source: t.Source, title: firstLine(t.Text), start: t.Start, pulls: t.Start.Alone(manual), after: t.After, machine: t.Machine,
			placed: t.Placed, position: t.Position, created: t.Created})
	}
	for k := range issues {
		if i := &issues[k]; i.State == store.IssueOpen {
			out = append(out, waiter{issue: i, source: i.Source, title: i.Title, start: i.Start, pulls: i.StartsAlone(manual), after: i.After, machine: i.Machine,
				placed: i.Placed, position: i.Position, created: i.Created})
		}
	}
	slices.SortStableFunc(out, func(a, b waiter) int {
		return cmp.Or(a.position-b.position, a.created.Compare(b.created))
	})
	return out
}

// demote and begin do to a waiter what the store does to a task or to an issue; begin returns the task that starts.
func (a *Autostart) demote(w waiter, d store.Demotion) (bool, error) {
	if w.issue != nil {
		return a.Store.DemoteOwnIssue(w.issue.Ref, d)
	}
	return a.Store.Demote(w.task.ID, d)
}

func (a *Autostart) begin(w waiter, machine string) (string, error) {
	if w.issue == nil {
		return w.task.ID, a.Store.Begin(w.task.ID, machine)
	}
	t := store.Task{Source: w.issue.Source, Text: factory.IssueTask(*w.issue, ""), WantsPR: true}
	if a.IssueTask != nil {
		var err error
		if t, err = a.IssueTask(*w.issue); err != nil {
			return "", err
		}
	}
	t.Machine, t.Placed = machine, true
	t, err := a.Store.StartOwnIssue(*w.issue, t)
	return t.ID, err
}

// Slot is how many tasks a computer runs at once and how many run or wait there now; the server is "".
type Slot struct {
	Machine string `json:"machine"`
	Slots   int    `json:"slots"`
	Taken   int    `json:"taken"`
	Online  bool   `json:"online"`
	// Updating says the computer takes no new tasks until it updates kamar.
	Updating bool `json:"updating,omitempty"`
	// Paused says the user paused it: it starts no task until it is resumed.
	Paused bool `json:"paused,omitempty"`
}

// Look is where the backlog stands to start, in its order, with the slots of each computer and until when the plan
// holds the queue, if it does.
type Look struct {
	Tasks []Outlook `json:"tasks"`
	// Issues are the open issues of kamar's own, which wait in one order with the tasks; Position is where each is in it.
	Issues []Outlook `json:"issues,omitempty"`
	// Own are all the issues of kamar's own, as they were read to say it.
	Own   []store.OwnIssue `json:"-"`
	Slots []Slot           `json:"slots"`
	Held  time.Time        `json:"held_until,omitzero"`
	Why   string           `json:"held_why,omitempty"`
}

// Look says where the backlog stands at now, without starting anything.
func (a *Autostart) Look(now time.Time) (Look, error) { return a.pass(now, true) }

// Pass starts what may start at now and demotes what has to, and says where the backlog stands after.
func (a *Autostart) Pass(now time.Time) (Look, error) { return a.pass(now, false) }

func (a *Autostart) pass(now time.Time, dry bool) (Look, error) {
	set := config.Autostart{}
	if a.Settings != nil {
		set = a.Settings()
	}
	look := Look{Tasks: []Outlook{}}
	backlog, err := a.Store.Backlog()
	if err != nil {
		return look, err
	}
	issues, err := a.Store.OwnIssues()
	if err != nil {
		return look, err
	}
	look.Own = issues
	byRef := map[string]store.OwnIssue{}
	for _, i := range issues {
		byRef[i.Ref] = i
	}
	taken, err := a.Store.Taken()
	if err != nil {
		return look, err
	}
	machines, err := a.Store.Machines()
	if err != nil {
		return look, err
	}
	free := map[string]int{"": max(a.Agents, 1) - taken[""]}
	online := map[string]bool{"": true}
	updating, resting, full := map[string]bool{}, map[string]bool{}, map[string]bool{}
	look.Slots = append(look.Slots, Slot{Machine: "", Slots: max(a.Agents, 1), Taken: taken[""], Online: true})
	if held, _, _, err := a.Store.ServerHeld(); err == nil && held {
		free[""] = 0
	}
	for _, m := range machines {
		if !m.Worker() {
			continue
		}
		updating[m.Name] = m.UpdatingNow(now)
		if _, resting[m.Name], err = a.Store.MachinePaused(m.Name, now); err != nil {
			return look, err
		}
		on := m.Online(now) || updating[m.Name]
		used := taken[m.Name]
		free[m.Name], online[m.Name] = m.Slots-used, on
		look.Slots = append(look.Slots, Slot{Machine: m.Name, Slots: m.Slots, Taken: used, Online: on, Updating: updating[m.Name], Paused: resting[m.Name]})
	}
	places, err := a.Store.Places(now)
	if err != nil {
		return look, err
	}
	// closed are those that are no fallback of another: paused, or with no room.
	closed := maps.Clone(resting)
	for _, p := range places {
		if m := p.Name; p.NoRoom {
			if m == store.ServerMachine {
				m = ""
			}
			full[m], closed[m], free[m] = true, true, 0
		}
	}
	// first is the computer that would take now a task of any of them from source, and whether any of those that take it
	// is on.
	first := func(source string) (name string, room, on bool) {
		for _, p := range places {
			m := p.Name
			if m == store.ServerMachine {
				m = ""
			}
			if !p.TakesAny(source) || !p.On {
				continue
			}
			on = true
			if free[m] > 0 {
				return m, true, true
			}
		}
		return "", false, on
	}
	takes := func(machine, source string) bool {
		for _, p := range places {
			if p.Name == store.MachineKey(machine) {
				return p.Takes(source)
			}
		}
		return true
	}
	waiting, err := a.Store.QueuedForAny()
	if err != nil {
		return look, err
	}
	for _, t := range waiting {
		if m, ok, _ := first(t.Source); ok {
			free[m]--
		}
	}
	if u, _, err := a.Store.Usage(); err == nil {
		look.Held, look.Why = a.Pause.Wait(u, now)
	}
	paused, _, _ := a.Store.Paused()
	known := map[string]store.Task{}
	for _, t := range backlog {
		known[t.ID] = t
	}
	for place, w := range waiters(backlog, issues, set.Manual) {
		o := Outlook{Auto: w.start == store.Auto, Machine: w.machine, Position: place}
		if w.issue != nil {
			o.Issue = w.issue.Ref
		} else {
			o.Task = w.task.ID
		}
		failed := ""
		var failedState store.State
		for _, id := range w.after {
			in, bad, state := false, false, store.Cancelled
			if ref, ok := store.OwnRef(id); ok {
				i, has := byRef[ref]
				in, bad = i.State == store.IssueDone, !has || i.State == store.IssueDropped
			} else {
				d, ok := known[id]
				if !ok {
					if d, err = a.Store.Glance(id); err == nil {
						known[id] = d
					}
				}
				in, bad = a.in(d, err == nil || ok)
				state = d.State
			}
			switch {
			case bad:
				if failed == "" {
					failed, failedState = id, state
				}
				o.After = append(o.After, id)
			case !in:
				o.After = append(o.After, id)
			}
		}
		switch {
		case failed != "" && w.start == store.Auto:
			o.Auto, o.Waits = false, WaitsFailed
			if !dry {
				if done, err := a.demote(w, store.Demotion{After: failed, State: failedState, At: now}); err != nil {
					return look, err
				} else if done {
					a.say("%s goes back to manual: %s, which it goes after, ended %s", w.name(), failed, strings.ReplaceAll(string(failedState), "_", " "))
				}
			}
		case failed != "":
			o.Waits = WaitsFailed
		case w.start == store.Ask:
			o.Waits = WaitsOK
		case !w.pulls:
			o.Waits = WaitsManual
		case len(o.After) > 0:
			o.Waits = WaitsAfter
		case w.issue != nil && !a.hasRepo(*w.issue):
			o.Waits = WaitsNoRepo
		}
		slot := ""
		if o.Waits == "" {
			machine := w.machine
			if machine == "" && !w.placed && a.Machine != nil {
				machine = a.Store.HomeOf(a.Machine(), w.source)
			}
			where, ok := a.where(machine, set.Fallback, online, closed)
			o.Machine = where
			slot = where
			room := free[where] > 0
			if where == store.AnyMachine {
				slot, room, ok = first(w.source)
			}
			switch {
			case !set.On:
				o.Waits = WaitsOff
			case paused:
				o.Waits = WaitsPaused
			case !look.Held.IsZero():
				o.Waits, o.Until = WaitsPlan, look.Held
			case !ok && where == store.AnyMachine:
				o.Waits = WaitsForAny(places, w.source, "", true)
			case !ok:
				o.Waits = WaitsMachine
			case where != store.AnyMachine && !takes(where, w.source):
				o.Waits = WaitsRepo
			case resting[where]:
				o.Waits = WaitsResume
			case full[where]:
				o.Waits = WaitsRoom
			case updating[where]:
				o.Waits = WaitsUpdate
			case !room:
				o.Waits = WaitsSlot
			default:
				o.Now = true
				free[slot]--
			}
		}
		if o.Now && !dry {
			if id, err := a.begin(w, o.Machine); err != nil {
				a.say("starting %s on its own: %v", w.name(), err)
				o.Now = false
				free[slot]++
			} else {
				a.say("%s starts on its own on %s: %s%s", w.name(), machineName(o.Machine), w.title, a.overlaps(id))
			}
		}
		if w.issue != nil {
			look.Issues = append(look.Issues, o)
		} else {
			look.Tasks = append(look.Tasks, o)
		}
	}
	return look, nil
}

// overlaps says the other work on the files of a task that just started, "" when there is none.
func (a *Autostart) overlaps(id string) string {
	if a.Overlaps == nil {
		return ""
	}
	var out []string
	for _, o := range a.Overlaps(id) {
		out = append(out, o.String())
	}
	if len(out) == 0 {
		return ""
	}
	return "; other work touches the files it names or changed already: " + strings.Join(out, "; ")
}

// StartsAlone says whether the factory working alone starts t, a task of the backlog, on its own once what holds it now
// passes, as pass decides: the switch is on, the factory pulls it (automatic, or manual while it takes manual tasks
// too, never one that waits for the user's OK), and each task it goes after is in or on its way in: queued, running,
// waiting for the user's answer, which kamar watch waits for too, or in the backlog and started on its own in turn.
// One that goes after a task that never gets in, that needs a person, that is done with its pull request waiting for
// someone to merge it, or that only the user starts, waits for the user: nothing kamar does moves it. What only holds
// it for a while, as the paused queue, the plan, a computer that is off or busy, does not change it.
func (a *Autostart) StartsAlone(t store.Task) bool {
	set := config.Autostart{}
	if a.Settings != nil {
		set = a.Settings()
	}
	if !set.On {
		return false
	}
	return a.alone(set, t, map[string]bool{})
}

// IssueStartsAlone is StartsAlone for an open issue of kamar's own.
func (a *Autostart) IssueStartsAlone(i store.OwnIssue) bool {
	set := config.Autostart{}
	if a.Settings != nil {
		set = a.Settings()
	}
	return set.On && a.issueAlone(set, i, map[string]bool{})
}

// alone is StartsAlone with the switch on, remembering in known what it found of each task, and false while it looks
// at one: the store refuses tasks that go after each other in a circle, and should one slip through, none of it
// starts on its own.
func (a *Autostart) alone(set config.Autostart, t store.Task, known map[string]bool) bool {
	if v, ok := known[t.ID]; ok {
		return v
	}
	known[t.ID] = false
	if t.State != store.Backlog || !t.Start.Alone(set.Manual) {
		return false
	}
	known[t.ID] = a.getIn(set, t.After, known)
	return known[t.ID]
}

// hasRepo says whether an issue has a repository for its task to start in.
func (a *Autostart) hasRepo(i store.OwnIssue) bool {
	return i.Source != "" && (a.HasRepo == nil || a.HasRepo(i.Source))
}

func (a *Autostart) issueAlone(set config.Autostart, i store.OwnIssue, known map[string]bool) bool {
	if v, ok := known[i.Ref]; ok {
		return v
	}
	known[i.Ref] = false
	if i.State != store.IssueOpen || !a.hasRepo(i) || !i.StartsAlone(set.Manual) {
		return false
	}
	known[i.Ref] = a.getIn(set, i.After, known)
	return known[i.Ref]
}

// getIn says whether each task and issue of after is in or on its way in with nobody's help.
func (a *Autostart) getIn(set config.Autostart, after []string, known map[string]bool) bool {
	for _, id := range after {
		if ref, ok := store.OwnRef(id); ok {
			i, err := a.Store.GetOwnIssue(ref)
			switch {
			case err != nil:
				return false
			case i.State == store.IssueDone:
				continue
			case i.State == store.IssueOpen:
				if !a.issueAlone(set, i, known) {
					return false
				}
				continue
			case i.State != store.IssueRunning:
				return false
			}
			id = i.Task
		}
		d, err := a.Store.Glance(id)
		if in, _ := a.in(d, err == nil); in {
			continue
		}
		switch d.State {
		case store.Queued, store.Running, store.Waiting:
		case store.Backlog:
			if !a.alone(set, d, known) {
				return false
			}
		default:
			// Never in, needing a person, or done with its pull request open: it waits for someone.
			return false
		}
	}
	return true
}

// in says whether a task another goes after is in: done, with its pull request merged or with none to open; and bad
// whether it never will be, as one that was cancelled, failed, ended not done, was removed or whose pull request was
// closed without merging.
func (a *Autostart) in(t store.Task, found bool) (in, bad bool) {
	if !found {
		return false, true
	}
	switch t.State {
	case store.Cancelled, store.Failed, store.NotDone:
		return false, true
	case store.Done:
	default:
		return false, false
	}
	if t.PRURL == "" {
		return !t.WantsPR, false
	}
	gr, ok := github.ParseRemote(strings.SplitN(t.PRURL, "/pull/", 2)[0])
	if !ok {
		return false, false
	}
	p, err := a.Store.GetPull(gr.String(), t.PRNumber)
	switch {
	case err != nil:
		return false, false
	case p.Pull.Merged != nil:
		return true, false
	case p.Pull.State == "closed":
		return false, true
	}
	return false, false
}

// where is the computer a task for machine runs on, and whether it is on: its own, or the fallback while it is off. A
// task for one the user paused, on or off, waits for it, and goes to no fallback; nor is a paused one a fallback.
// One that is on with no room on its disk goes as a paused one.
func (a *Autostart) where(machine, fallback string, online, resting map[string]bool) (string, bool) {
	if online[machine] || resting[machine] || machine == store.AnyMachine {
		return machine, true
	}
	switch {
	case fallback == config.FallbackServer:
		return "", true
	case fallback != "" && (online[fallback] && !resting[fallback] || fallback == store.AnyMachine):
		return fallback, true
	}
	return machine, false
}

// Run passes every Every, 5s unless set, until ctx ends.
func (a *Autostart) Run(ctx context.Context) {
	for ctx.Err() == nil {
		if _, err := a.Pass(a.clock()); err != nil && ctx.Err() == nil {
			a.say("starting tasks on their own: %v", err)
		}
		a.sleep(ctx, a.every())
	}
}

func (a *Autostart) every() time.Duration {
	if a.Every > 0 {
		return a.Every
	}
	return 5 * time.Second
}

func (a *Autostart) clock() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

func (a *Autostart) sleep(ctx context.Context, d time.Duration) {
	if a.wait != nil {
		a.wait(ctx, d)
		return
	}
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

func (a *Autostart) say(format string, args ...any) {
	if a.Say != nil {
		a.Say(fmt.Sprintf(format, args...))
	}
}

func machineName(m string) string {
	switch m {
	case "":
		return "kamar's server"
	case store.AnyMachine:
		return "the first computer that can take it"
	}
	return m
}
