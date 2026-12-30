package watch

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/busy"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/secretproxy"
	"github.com/17tayyy/kamar/internal/store"
)

// A pull request merged into a base can break another open on it without conflicting with it, as when it renames a
// function the other calls: GitHub still says the other merges clean, with the checks it ran before. So when one is
// merged, kamar runs the gates of each open pull request of a task that touches one of its files on the pull request
// merged into the base as it is now, which costs no agent. When they fail, the task's agent brings it up to date, as
// it does with a conflict, within the same BaseFixes tries, and automerge says its checks are stale; when they pass, nothing
// else. It does so in its turn, which it shares with those that conflict. The gates run apart from Follow, which goes on meanwhile: on kamar's server for a task that ran there, and on
// the computer that ran the task otherwise, which may be off for a while.

// BaseBroke starts what kamar tells a task's agent to bring its pull request up to date with a base that breaks it
// without conflicting. It must not start as BaseFix does: Stale gives those back when nothing conflicts, and these only
// when their pull request was merged or closed.
var BaseBroke = reason.BaseBroke.Text()

// BaseMoved is the flag that keeps, by repository, when the newest merge kamar has seen was merged: where an open pull
// request kamar has not looked at yet starts from.
func BaseMoved(name string) string { return "base-moved:" + name }

// BaseChecked is the flag that keeps, by pull request, when the newest merge it was checked against, or did not have
// to be, was merged. It moves only once its check ended, so that one that could not run is tried again.
func BaseChecked(name string, number int) string {
	return fmt.Sprintf("base-checked:%s#%d", name, number)
}

// BasePending is the flag that keeps, by pull request, when the newest merge it is to be checked against was merged,
// from when Follow finds the check until it ends: meanwhile kamar neither marks it to merge nor merges it, since its
// checks on GitHub ran before that merge.
func BasePending(name string, number int) string {
	return fmt.Sprintf("base-pending:%s#%d", name, number)
}

// MergeCheckAlert is the key of the alert that stops the check of a pull request on its moved base, which could not
// run again and again, until the user tries it again.
func MergeCheckAlert(name string, number int) string {
	return fmt.Sprintf("%s:%s#%d", store.AlertMergeCheck, name, number)
}

// NoComputerAlert is the key of the alert that says the check of a pull request waits for a computer kamar does not
// know, as one renamed or removed.
func NoComputerAlert(name string, number int) string {
	return fmt.Sprintf("%s:%s#%d", store.AlertNoComputer, name, number)
}

// StaleChecks is the flag that keeps the head of a pull request whose gates failed on it merged into its base as it is
// now: its checks are stale while it is its head.
func StaleChecks(name string, number int) string {
	return fmt.Sprintf("stale-checks:%s#%d", name, number)
}

// baseCheck is an open pull request of a task to check against the pull requests touched, merged into its base since
// it was last, up to the merge at upTo.
type baseCheck struct {
	repo    config.Repo
	client  github.Client
	gr      github.Repo
	pull    store.Pull
	touched []store.Pull
	upTo    time.Time
	fixes   bool
}

// baseMoved finds, for each open pull request of a task in the repository, the pull requests merged into its base
// since it was last checked that touch one of its files. Those with none are checked already; the others it returns,
// for checkBases. The first time it only notes where the repository starts from.
func (w *Watcher) baseMoved(r config.Repo, client github.Client, gr github.Repo, fixes bool) ([]baseCheck, error) {
	name := gr.String()
	pulls, err := w.Store.Pulls(name, false, 1000)
	if err != nil {
		return nil, err
	}
	raw, _, _ := w.Store.Flag(BaseMoved(name))
	from, _ := time.Parse(time.RFC3339Nano, raw)
	var merged []store.Pull
	newest := from
	for _, p := range pulls {
		if p.Pull.Merged == nil {
			continue
		}
		merged = append(merged, p)
		if p.Pull.Merged.After(newest) {
			newest = p.Pull.Merged.UTC()
		}
	}
	if raw == "" {
		if newest.IsZero() {
			newest = w.clock().UTC()
		}
		return nil, w.Store.SetFlag(BaseMoved(name), newest.Format(time.RFC3339Nano))
	}
	slices.SortFunc(merged, func(a, b store.Pull) int { return a.Pull.Merged.Compare(*b.Pull.Merged) })
	// A check left to a computer for a pull request no longer open says nothing any more: it goes, and the computer
	// that runs it is told to stop.
	left, err := w.Store.MergeCheckTasks()
	if err != nil {
		return nil, err
	}
	alerts, err := w.Store.Alerts()
	if err != nil {
		return nil, err
	}
	raised := map[string]bool{}
	for _, a := range alerts {
		raised[a.Key] = true
	}
	var checks []baseCheck
	for _, p := range pulls {
		if p.TaskID != "" && !p.Pull.Open() && slices.Contains(left, p.TaskID) {
			if err := w.Store.DropMergeCheckOf(p.TaskID); err != nil {
				return nil, err
			}
		}
		if !p.Pull.Open() {
			// Nor does what it waited for: its alerts go.
			for _, key := range []string{MergeCheckAlert(name, p.Pull.Number), NoComputerAlert(name, p.Pull.Number)} {
				if raised[key] {
					if _, err := w.Store.ClearAlert(key); err != nil {
						return nil, err
					}
				}
			}
		}
		if p.TaskID != "" && p.Pull.Open() {
			if err := w.unstale(name, p); err != nil {
				return nil, err
			}
		}
		if p.TaskID == "" || !p.Pull.Open() || !(fixes || w.automerging(r, name, p)) {
			continue
		}
		key := BaseChecked(name, p.Pull.Number)
		was, _, _ := w.Store.Flag(key)
		since, err := time.Parse(time.RFC3339Nano, was)
		if err != nil {
			// A pull request kamar had not looked at starts where the repository did.
			since = from
		}
		var touched []store.Pull
		upTo := since
		for _, m := range merged {
			if !m.Pull.Merged.After(since) {
				continue
			}
			upTo = m.Pull.Merged.UTC()
			if m.Pull.Base == p.Pull.Base && overlap(m.Files, p.Files) {
				touched = append(touched, m)
			}
		}
		keep := upTo
		if len(touched) > 0 {
			checks = append(checks, baseCheck{repo: r, client: client, gr: gr, pull: p, touched: touched, upTo: upTo, fixes: fixes})
			// Until its check ends, it stays where it was, not where the repository moves on to, and waits to merge.
			keep = since
			if err := w.Store.SetFlag(BasePending(name, p.Pull.Number), upTo.Format(time.RFC3339Nano)); err != nil {
				return nil, err
			}
		}
		if was == "" || !keep.Equal(since) {
			if err := w.Store.SetFlag(key, keep.Format(time.RFC3339Nano)); err != nil {
				return nil, err
			}
		}
		if len(touched) == 0 {
			// A check that ended short of a merge that touches nothing of it left it waiting: it waits no more.
			if pending, _, _ := w.Store.Flag(BasePending(name, p.Pull.Number)); pending != "" {
				if err := w.Store.SetFlag(BasePending(name, p.Pull.Number), ""); err != nil {
					return nil, err
				}
			}
		}
	}
	if !newest.Equal(from) {
		if err := w.Store.SetFlag(BaseMoved(name), newest.Format(time.RFC3339Nano)); err != nil {
			return nil, err
		}
	}
	return checks, nil
}

// unstale takes the mark of stale checks off the pull request of a task with no gates to pass any more, as when its
// repository's were removed after they failed: no check would, and the pull request would wait to merge until its head
// changes.
func (w *Watcher) unstale(name string, p store.Pull) error {
	stale := StaleChecks(name, p.Pull.Number)
	if was, _, _ := w.Store.Flag(stale); was == "" {
		return nil
	}
	t, err := w.Store.Get(p.TaskID)
	if err != nil || len(t.GatesNow(w.Config.Get().GatesOf)) > 0 {
		// Of a task kamar no longer has, nothing says that its gates went.
		return nil
	}
	if err := w.Store.SetFlag(stale, ""); err != nil {
		return err
	}
	w.say("%s#%d's checks are no longer stale: it has no gates to pass now", name, p.Pull.Number)
	return nil
}

// checkBases runs the checks one after the other, on its own, so that following the pull requests does not wait for
// their gates, and only when the checks of an earlier look ended: the next look finds again those it did not run. A
// check that ends moves its pull request's BaseChecked up to the merge it was asked for, which may be older than the
// look's when it ran on another computer, and lets it merge when no newer merge waits to be checked; one that fails,
// or that has to wait for its task, does not. A check that fails again and again, as Streak says, raises an alert and
// is not tried again until the user does so from the Inbox; meanwhile its pull request waits to merge.
func (w *Watcher) checkBases(ctx context.Context, checks []baseCheck) {
	if len(checks) == 0 || !w.checking.TryLock() {
		return
	}
	w.checks.Add(1)
	done := w.Work.Start(busy.Merge)
	go func() {
		defer w.checks.Done()
		defer done()
		defer w.checking.Unlock()
		defer w.turnsAfter(ctx, checks)
		for _, c := range checks {
			if ctx.Err() != nil {
				return
			}
			name := c.gr.String()
			key := MergeCheckAlert(name, c.pull.Pull.Number)
			if a, err := w.Store.AlertOf(key); err != nil || a != nil {
				continue
			}
			upTo, ended, err := w.checkMerged(ctx, c.repo, c.client, c.gr, c.pull, c.touched, c.upTo, c.fixes)
			if err != nil {
				if ctx.Err() == nil {
					w.checkFailed(name, c.pull, err)
				}
				continue
			}
			if !ended {
				continue
			}
			w.streak().Clear(key)
			if err := w.Store.SetFlag(BaseChecked(name, c.pull.Pull.Number), upTo.Format(time.RFC3339Nano)); err != nil {
				w.say("keeping that %s#%d was checked on its moved base: %v", name, c.pull.Pull.Number, err)
				continue
			}
			// A merge after the one checked waits for a check of its own, which the next look asks for.
			raw, _, _ := w.Store.Flag(BasePending(name, c.pull.Pull.Number))
			if pending, err := time.Parse(time.RFC3339Nano, raw); err == nil && pending.After(upTo) {
				continue
			}
			if err := w.Store.SetFlag(BasePending(name, c.pull.Pull.Number), ""); err != nil {
				w.say("keeping that %s#%d was checked on its moved base: %v", name, c.pull.Pull.Number, err)
			}
		}
	}()
}

// turnsAfter gives the turns of the bases of the pull requests checked, once all their checks ended: the first in the
// line may be the last one checked.
func (w *Watcher) turnsAfter(ctx context.Context, checks []baseCheck) {
	given := map[string]bool{}
	for _, c := range checks {
		name, base := c.gr.String(), c.pull.Pull.Base
		if !c.fixes || given[name+"@"+base] || ctx.Err() != nil {
			continue
		}
		given[name+"@"+base] = true
		if err := w.giveTurn(ctx, c.repo, c.client, c.gr, base); err != nil {
			w.say("%s, catching up with %s: %v", name, base, err)
		}
	}
}

// checkFailed says that the check of a task's pull request on its moved base failed with err, to try again, and counts
// it: one that failed too many times in a row raises its alert, which stops it until the user tries it again.
func (w *Watcher) checkFailed(name string, p store.Pull, err error) {
	key := MergeCheckAlert(name, p.Pull.Number)
	now := w.clock()
	times, since, due := w.streak().Fail(key, now)
	if !due {
		w.say("checking %s#%d on its moved base, to try again: %v", name, p.Pull.Number, err)
		return
	}
	w.streak().Clear(key)
	a := store.Alert{Key: key, Kind: store.AlertMergeCheck, Ref: p.TaskID, Name: fmt.Sprintf("%s#%d", name, p.Pull.Number), Repo: name,
		Fix: "retry", Why: clip(err.Error(), 1000), Times: times, Since: since, At: now}
	if rerr := w.Store.RaiseAlert(a); rerr != nil {
		w.say("checking %s#%d on its moved base: %v; keeping that it failed too many times: %v", name, p.Pull.Number, err, rerr)
		return
	}
	w.say("checking %s#%d on its moved base failed %d times in a row: kamar stops trying it, and it waits to merge, until you see to it in its app: %v",
		name, p.Pull.Number, times, err)
}

func (w *Watcher) streak() *store.Streak {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.Streak == nil {
		w.Streak = store.DefaultStreak()
	}
	return w.Streak
}

// Wait waits for the checks of pull requests on their moved base that are running, as before closing the store.
func (w *Watcher) Wait() { w.checks.Wait() }

// overlap says whether two pull requests touch one same file, by its path now or before it was renamed.
func overlap(a, b []github.File) bool {
	paths := map[string]bool{}
	for _, f := range a {
		paths[f.Path] = true
		if f.Previous != "" {
			paths[f.Previous] = true
		}
	}
	for _, f := range b {
		if paths[f.Path] || f.Previous != "" && paths[f.Previous] {
			return true
		}
	}
	return false
}

// checkMerged runs the gates a task's pull request has to pass now, as Task.GatesNow has them, on its head merged into
// its base as it is now, after the pull requests touched merged into it. When they fail, its checks are stale and, with
// fixes and the task done, it waits for its turn to have its agent bring it up to date, once for each head and base,
// within the BaseFixes tries conflicts count for too, after which the task waits for the user. A check whose setup or gates the kernel killed for
// memory did not fit, and leaves the pull request unchecked, with no stale checks nor round. The check runs where the
// task ran, as checkElsewhere has it for a task of another computer. A task that ended otherwise, as one that waits for
// the user, is checked with no round. It says whether the check ended, and up to which merge into the base, upTo unless
// the check ran on another computer for an older one: not while the task is queued or runs, nor when the task ran or
// the pull request moved on while the gates ran, since what they found is of a head that may no longer be its.
func (w *Watcher) checkMerged(ctx context.Context, r config.Repo, client github.Client, gr github.Repo, p store.Pull, touched []store.Pull,
	upTo time.Time, fixes bool) (time.Time, bool, error) {
	t, err := w.Store.Get(p.TaskID)
	gs := t.GatesNow(w.Config.Get().GatesOf)
	if err != nil || len(gs) == 0 {
		// A check left to a computer for a task kamar no longer has, or with no gates, says nothing.
		return upTo, true, w.Store.DropMergeCheckOf(p.TaskID)
	}
	if t.State == store.Queued || t.State == store.Running {
		// The task's own round brings the pull request up to date, on the computer a check would run on too.
		return upTo, false, w.Store.DropMergeCheckOf(t.ID)
	}
	var rep factory.Report
	round := fixes && t.State == store.Done && json.Unmarshal(t.Report, &rep) == nil && rep.Worktree.Dir != ""
	name := gr.String()
	before := w.goneOn(t.ID)
	var secrets map[string]string
	if w.Secrets != nil {
		secrets = w.Secrets(r.Source)
	}
	var hosted []secretproxy.Secret
	if w.Hosted != nil {
		hosted = w.Hosted(r.Source)
	}
	ask := factory.MergeCheck{Source: r.Source, FetchURL: w.fetchURL(gr), Token: client.Token,
		Number: p.Pull.Number, Base: p.Pull.Base, Head: p.Pull.HeadSHA, Gates: gs, Setup: r.Setup, Secrets: secrets, Hosted: hosted}
	var res factory.MergeChecked
	if t.Machine != "" {
		var ended bool
		if res, upTo, ended, err = w.checkElsewhere(name, p, t, before, ask, upTo); err != nil || !ended {
			return upTo, false, err
		}
		touched = slices.DeleteFunc(slices.Clone(touched), func(m store.Pull) bool { return m.Pull.Merged.After(upTo) })
	} else if w.NoRoom != nil && w.NoRoom() {
		// The next look asks for it again, until there is room.
		return upTo, false, nil
	} else {
		check := w.Factory.CheckMerged
		if w.checkMerge != nil {
			check = w.checkMerge
		}
		if res, err = check(ctx, ask); err != nil {
			return upTo, false, err
		}
	}
	if err := w.Store.RaiseLeaks(t.ID, res.Leaks); err != nil {
		return upTo, false, err
	}
	if !w.unmoved(name, p, t, before) {
		return upTo, false, nil
	}
	if len(res.Conflicts) > 0 {
		// GitHub says so, and lookAtBase has the task bring it up to date in its turn.
		return upTo, true, nil
	}
	if oom := res.OutOfMemory(); len(oom) > 0 {
		// What the kernel killed for memory failed for want of room, not for what the pull request does: it is not
		// checked, its checks stay as they were and its task does not go on. It ends, so that the next merge that
		// touches it, not the next look, tries again.
		w.say("%s#%d could not be checked merged into %s as it is now (%s), after %s: %s did not fit in the memory limit of the tasks' processes, and the kernel killed it",
			name, p.Pull.Number, p.Pull.Base, short(res.Tip), numbers(touched), strings.Join(oom, ", "))
		return upTo, true, nil
	}
	stale := StaleChecks(name, p.Pull.Number)
	if res.Passed() {
		if err := w.brokenBy(name, p, nil); err != nil {
			return upTo, false, err
		}
		if was, _, _ := w.Store.Flag(stale); was != "" {
			if err := w.Store.SetFlag(stale, ""); err != nil {
				return upTo, false, err
			}
		}
		w.say("%s#%d still passes its gates merged into %s as it is now (%s), after %s", name, p.Pull.Number, p.Pull.Base, short(res.Tip), numbers(touched))
		return upTo, true, nil
	}
	if err := w.Store.SetFlag(stale, p.Pull.HeadSHA); err != nil {
		return upTo, false, err
	}
	w.say("%s#%d's checks are stale: its gates fail on it merged into %s as it is now (%s), after %s", name, p.Pull.Number, p.Pull.Base, short(res.Tip), numbers(touched))
	if method, _, _ := w.Store.Flag(AutoMerge(name, p.Pull.Number)); method != "" {
		if mark := w.markedAt(name, p.Pull.Number); mark != "" {
			if err := w.unmark(name, p.Pull.Number); err != nil {
				return upTo, false, err
			}
			w.say("%s#%d no longer merges by itself: %s", name, p.Pull.Number, Missing{Code: MissChecks, Detail: "stale"})
		} else {
			w.say("%s#%d waits to be merged as asked: %s", name, p.Pull.Number, Missing{Code: MissChecks, Detail: "stale"})
		}
	}
	if !round {
		return upTo, true, nil
	}
	key := baseFixFlag(t.ID)
	last, _, _ := w.Store.Flag(key)
	try := tryOf(last)
	at := p.Pull.HeadSHA + " " + res.Tip
	if try.pair == at {
		return upTo, true, nil
	}
	if try.n >= BaseFixes && !w.settled(ctx, r, gr, client.Token, p.Pull.Number, p.Pull.HeadSHA, try) {
		why := reason.FailsMerged.Text("n", p.Pull.Number, "base", p.Pull.Base, "times", try.n)
		if err := w.Store.Hold(t.ID, why); err != nil {
			return upTo, false, err
		}
		// What the user has it go on for now is to fix this one: once it does, the count starts again.
		try.pair, try.tip, try.what = at, res.Tip, tryBreaks
		if err := w.Store.SetFlag(key, try.String()); err != nil {
			return upTo, false, err
		}
		w.say("%s#%d fails its gates merged into %s again: task %s waits for you", name, p.Pull.Number, p.Pull.Base, t.ID)
		return upTo, true, nil
	}
	// Its agent brings it up to date in its turn, which checkBases gives once the checks end.
	broken := lagging{Waiting: Waiting{Base: p.Pull.Base, Breaks: true}, Head: p.Pull.HeadSHA, Tip: res.Tip, Reply: baseBrokeReply(p, touched, res)}
	if len(touched) > 0 {
		broken.Since = touched[0].Pull.Merged.Add(-time.Nanosecond)
	}
	return upTo, true, w.brokenBy(name, p, &broken)
}

// checkElsewhere leaves the check of the pull request of a task that ran on another of the user's computers to that
// computer, which runs it in one of its slots, with its own clone and memory limit, once it asks for work: while it is
// off, the check waits for it, and so does the pull request to merge. It says whether the check ended, with how it went
// and the merge into the base, upTo when it asked, it was asked for: merges after it are checked apart. When it could
// not run, it says why, for the next look to ask again. A check that ended for a head, a task or a round of the task
// that are no longer as they are now says nothing of them: it asks for another.
func (w *Watcher) checkElsewhere(name string, p store.Pull, t store.Task, gone int, ask factory.MergeCheck, upTo time.Time) (factory.MergeChecked, time.Time, bool, error) {
	var res factory.MergeChecked
	mark := fmt.Sprintf("%s#%d %s %s %s %d", name, p.Pull.Number, p.Pull.HeadSHA, t.State, t.Finished.UTC().Format(time.RFC3339Nano), gone)
	c, ok, err := w.Store.MergeCheckOf(t.ID)
	if err != nil {
		return res, upTo, false, err
	}
	if ok && c.Mark == mark && c.Machine == t.Machine {
		if !c.Done {
			w.sayOldWorker(name, p, t)
			return res, upTo, false, w.noComputer(name, p, t)
		}
		if err := w.Store.DropMergeCheck(c.ID); err != nil {
			return res, upTo, false, err
		}
		if c.Failure != "" {
			return res, upTo, false, fmt.Errorf("%s could not run it: %s", t.Machine, c.Failure)
		}
		if err := json.Unmarshal(c.Result, &res); err != nil {
			return res, upTo, false, fmt.Errorf("reading how %s's check went: %w", t.Machine, err)
		}
		return res, c.UpTo, true, nil
	}
	// What the computer gets to fetch with and the secrets go with the check when it takes it, not in the store.
	ask.Token, ask.Secrets, ask.Hosted = "", nil, nil
	data, err := json.Marshal(ask)
	if err != nil {
		return res, upTo, false, err
	}
	if _, err := w.Store.AskMergeCheck(t.ID, t.Machine, data, mark, upTo); err != nil {
		return res, upTo, false, err
	}
	w.say("%s#%d is to be checked merged into %s as it is now on %s, where task %s ran, once it asks for work", name, p.Pull.Number, p.Pull.Base, t.Machine, t.ID)
	w.sayOldWorker(name, p, t)
	return res, upTo, false, w.noComputer(name, p, t)
}

// noComputer raises, for the user to see in the Inbox, that the check of the pull request of a task waits for the
// computer the task ran on when kamar knows no computer of that name, as when it was renamed or removed: it would wait
// forever. A computer that is only off is known, and the check waits for it with no alert. The alert goes once a
// computer of that name is known again.
func (w *Watcher) noComputer(name string, p store.Pull, t store.Task) error {
	key := NoComputerAlert(name, p.Pull.Number)
	ms, err := w.Store.Machines()
	if err != nil {
		return err
	}
	was, err := w.Store.AlertOf(key)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(ms, func(m store.Machine) bool { return m.Name == t.Machine }) {
		if was != nil {
			_, err = w.Store.ClearAlert(key)
		}
		return err
	}
	if was != nil && was.Machine == t.Machine {
		return nil
	}
	now := w.clock()
	why := fmt.Sprintf("%s#%d waits to be checked merged into %s on %s, where task %s ran, and kamar knows no computer called so", name,
		p.Pull.Number, p.Pull.Base, t.Machine, t.ID)
	a := store.Alert{Key: key, Kind: store.AlertNoComputer, Ref: t.ID, Name: fmt.Sprintf("%s#%d", name, p.Pull.Number), Repo: name,
		Machine: t.Machine, Fix: "computer", Why: why, Times: 1, Since: now, At: now}
	if err := w.Store.RaiseAlert(a); err != nil {
		return err
	}
	w.say("%s: it waits, and so does its merge, until a computer of that name asks for work", why)
	return nil
}

// sayOldWorker says, once for each task and computer, that the check of the task's pull request waits for kamar on
// that computer to be updated, when the kamar worker there runs no checks.
func (w *Watcher) sayOldWorker(name string, p store.Pull, t store.Task) {
	version, _, _ := w.Store.Flag(store.OldWorker(t.Machine))
	key := t.ID + " " + t.Machine
	w.mu.Lock()
	if w.oldWorkers == nil {
		w.oldWorkers = map[string]bool{}
	}
	told := w.oldWorkers[key]
	w.oldWorkers[key] = version != ""
	w.mu.Unlock()
	if version != "" && !told {
		w.say("%s#%d's check waits for kamar on %s to be updated: kamar %s there runs no checks of pull requests", name, p.Pull.Number, t.Machine, version)
	}
}

// unmoved says whether, as the gates ran, neither the task ran nor its pull request moved on: the task is in the same
// state, ended at the same time and went on as many times, gone being how many it had before, and the pull request is
// open with the same head as when the check started.
func (w *Watcher) unmoved(name string, p store.Pull, t store.Task, gone int) bool {
	now, err := w.Store.Get(t.ID)
	if err != nil || now.State != t.State || !now.Finished.Equal(t.Finished) || w.goneOn(t.ID) != gone {
		return false
	}
	pr, err := w.Store.GetPull(name, p.Pull.Number)
	return err == nil && pr.Pull.Open() && pr.Pull.HeadSHA == p.Pull.HeadSHA
}

// goneOn is how many times a task went on, by the user or by kamar, or -1 when the store does not say.
func (w *Watcher) goneOn(id string) int {
	rs, err := w.Store.RepliesOf(id)
	if err != nil {
		return -1
	}
	return len(rs)
}

// baseBrokeReply is what kamar tells a task's agent whose pull request fails its gates merged into its base.
func baseBrokeReply(p store.Pull, touched []store.Pull, res factory.MergeChecked) string {
	base := p.Pull.Base
	var b strings.Builder
	fmt.Fprintf(&b, "%s: #%d, %s, moved on to %s, and your pull request, on commit %s, fails its gates merged into it. GitHub sees no conflict, "+
		"but the checks it ran on the pull request ran before.\n", BaseBroke, p.Pull.Number, base, short(res.Tip), short(p.Pull.HeadSHA))
	fmt.Fprintf(&b, "\nWhat came into %s and touches the files of your pull request:\n", base)
	for _, m := range touched {
		fmt.Fprintf(&b, "- #%d %s\n", m.Pull.Number, m.Pull.Title)
	}
	b.WriteString("\nWhat failed on the merge:\n")
	failed := res.Gates
	if res.Setup != nil && !res.Setup.OK {
		failed = append([]gates.Outcome{*res.Setup}, failed...)
	}
	for _, o := range failed {
		if o.OK {
			continue
		}
		fmt.Fprintf(&b, "- %s (exit %d)\n", o.Gate.Name, o.ExitCode)
		if out := strings.TrimSpace(o.Output); out != "" {
			b.WriteString("  " + strings.ReplaceAll(clipEnd(out, 1500), "\n", "\n  ") + "\n")
		}
	}
	fmt.Fprintf(&b, "\nMerge %s into your branch with git merge origin/%s: kamar fetched it before this round, and you may have no "+
		"access of your own to fetch it. Then fix what breaks keeping what both sides "+
		"meant, run your gates again, commit and stop; kamar pushes it. Do not rebase: the pull request's commits stay. "+
		"If you cannot fix it, say why and ask the user.\n", base, base)
	return b.String()
}

// numbers names pull requests by their numbers, as #9 and #10.
func numbers(ps []store.Pull) string {
	var ns []string
	for _, p := range ps {
		ns = append(ns, fmt.Sprintf("#%d", p.Pull.Number))
	}
	return strings.Join(ns, ", ")
}

// clipEnd keeps the last n bytes of s, where a gate says what failed.
func clipEnd(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}
