package watch

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// After a task's pull request is open, kamar follows it: when its CI fails, the task's agent goes on with what
// failed, twice at most; when it conflicts with its base, or another merged into its base breaks it without conflicting,
// the agent brings it up to date, one pull request of each base at a time, and twice at most without settling it; and a
// pull request the user asked to merge when ready is marked ready once its checks pass and merged as soon as GitHub
// lets it.

// CIFixes is how many times a task's agent goes on with its pull request's failing CI before kamar leaves it to the
// user.
const CIFixes = 2

// BaseFixes is how many times in a row a task's agent goes on to bring its pull request up to date with its base without
// settling it before kamar leaves it to the user.
const BaseFixes = 2

// baseSettle is how long after its round ended done kamar waits for what the agent did to reach the pull request
// before it takes a conflict still there for the agent's not settling it: pushing can take up to 10 minutes.
const baseSettle = 15 * time.Minute

// BaseFix starts what kamar tells a task's agent to bring its pull request up to date with its base.
var BaseFix = reason.BaseConflicts.Text()

// AutoMerge is the flag that says a pull request is to be merged when ready, by how: merge, squash or rebase.
func AutoMerge(name string, number int) string { return fmt.Sprintf("automerge:%s#%d", name, number) }

// AskedAt is the flag that keeps the commit the user saw as they asked to merge a pull request once its checks pass. With
// another commit at its head, a check that fails or anything else GitHub does not let it in for, their mark comes off, and
// it waits for them again. With another commit the flag stays, and says so until they decide again.
func AskedAt(name string, number int) string { return fmt.Sprintf("automerge-at:%s#%d", name, number) }

// AskedInTurn is the flag that says the user asked to merge a pull request while it waited for its turn to catch up with
// its base: the commit they saw, which they knew was to change, and then roundBegan once the round that brings it up to
// date begins. The commit that round pushes takes the place in AskedAt of the one they saw, and no other does.
func AskedInTurn(name string, number int) string {
	return fmt.Sprintf("automerge-turn:%s#%d", name, number)
}

const roundBegan = " began"

// Stayed is the flag that keeps why a pull request to merge when ready did not go in: the commit it was at and one of the
// codes below. One the user asked to merge keeps it until they decide again, and one kamar marked until it can go in.
func Stayed(name string, number int) string {
	return fmt.Sprintf("automerge-stayed:%s#%d", name, number)
}

// Why a pull request to merge when ready stayed out.
const (
	StayedMoved     = "moved"     // another commit came, which the flag AskedAt says
	StayedChecks    = "checks"    // a check failed
	StayedStale     = "stale"     // its gates fail on its base as it is now
	StayedConflicts = "conflicts" // it conflicts with its base
	StayedReview    = "review"    // GitHub asks for a review
	StayedBehind    = "behind"    // GitHub wants it up to date with its base
	StayedBlocked   = "blocked"   // GitHub does not let it in for something else
)

// Readied is the flag that says a pull request was a draft until kamar marked it ready to merge it as the user asked.
func Readied(name string, number int) string {
	return fmt.Sprintf("automerge-readied:%s#%d", name, number)
}

// ReadiedAwaits is the value of Readied when GitHub waits for checks that this starts and has yet to list them.
const ReadiedAwaits = "awaits"

// Unasked takes off what the user asked of a pull request with AutoMerge.
func Unasked(s *store.Store, name string, number int) error {
	return errors.Join(s.SetFlag(AutoMerge(name, number), ""), s.SetFlag(AskedAt(name, number), ""), s.SetFlag(Stayed(name, number), ""),
		s.SetFlag(Readied(name, number), ""), s.SetFlag(AskedInTurn(name, number), ""))
}

// Follow looks at the open pull requests of kamar's tasks and the ones to merge when ready.
func (w *Watcher) Follow(ctx context.Context) error {
	// First, for what follows to know what each reviewer approved and accepted.
	if err := w.SettleBriefs(); err != nil {
		return err
	}
	var errs []string
	if err := w.staleBaseFixes(ctx); err != nil {
		errs = append(errs, err.Error())
	}
	if err := w.settledBaseFixes(ctx); err != nil {
		errs = append(errs, err.Error())
	}
	if err := w.settledByMerge(ctx); err != nil {
		errs = append(errs, err.Error())
	}
	fixes := w.Config.Get().FixesCI()
	var moved []baseCheck
	defer func() { w.checkBases(ctx, moved) }()
	for _, r := range w.Config.Get().Repos {
		gr, client, err := w.GitHub(ctx, r.Source)
		if err != nil {
			continue
		}
		name := gr.String()
		if checks, err := w.baseMoved(r, client, gr, fixes); err != nil {
			errs = append(errs, err.Error())
		} else {
			moved = append(moved, checks...)
		}
		pulls, err := w.Store.Pulls(name, true, 200)
		if err != nil {
			return err
		}
		for _, p := range pulls {
			// Before catching up again, which may begin another round.
			if err := w.roundEnded(ctx, client, gr, p); err != nil {
				errs = append(errs, fmt.Sprintf("%s#%d: %v", name, p.Pull.Number, err))
			}
		}
		errs = append(errs, w.catchUp(ctx, r, client, gr, pulls, fixes)...)
		for _, p := range pulls {
			method, _, _ := w.Store.Flag(AutoMerge(name, p.Pull.Number))
			if method != "" {
				if method, err = w.stillAsked(ctx, client, gr, p, method); err != nil {
					errs = append(errs, fmt.Sprintf("%s#%d: %v", name, p.Pull.Number, err))
					continue
				}
			}
			auto := w.automerging(r, name, p)
			if (p.TaskID == "" || !(fixes || auto)) && method == "" {
				continue
			}
			checks, err := client.Checks(ctx, gr, p.Pull.HeadSHA)
			if err != nil {
				// Without the Checks permission GitHub says 403 each time: say it once, not every few minutes.
				if !strings.Contains(err.Error(), ": 403 ") || !w.toldForbidden(name) {
					errs = append(errs, fmt.Sprintf("%s#%d: %v", name, p.Pull.Number, err))
				}
				if auto {
					if _, err := w.automerge(r, name, p, method, nil, false); err != nil {
						errs = append(errs, fmt.Sprintf("%s#%d: %v", name, p.Pull.Number, err))
					}
				}
				continue
			}
			if auto {
				if method, err = w.automerge(r, name, p, method, checks, true); err != nil {
					errs = append(errs, fmt.Sprintf("%s#%d: %v", name, p.Pull.Number, err))
					continue
				}
			} else if err := KeepChecks(w.Store, name, p.Pull.Number, CheckedOf(p.Pull.HeadSHA, checks)); err != nil {
				errs = append(errs, fmt.Sprintf("%s#%d: %v", name, p.Pull.Number, err))
			}
			pending, failed := false, []github.Check{}
			for _, c := range checks {
				switch {
				case c.Status != "completed":
					pending = true
				case c.Failed():
					failed = append(failed, c)
				}
			}
			if at, _, _ := w.Store.Flag(AskedAt(name, p.Pull.Number)); at != "" && method != "" && len(failed) > 0 {
				if err := w.stays(ctx, client, gr, p.Pull.Number, p.Pull.HeadSHA, StayedChecks, failed[0].Name+" failed"); err != nil {
					errs = append(errs, fmt.Sprintf("%s#%d: %v", name, p.Pull.Number, err))
					continue
				}
			}
			switch {
			case pending:
			case len(failed) > 0:
				// One that has to catch up with its base does that first, in its turn, and its checks run again on what it
				// pushes then.
				_, waits := behindOf(w.Store, name, p.Pull.Number)
				if fixes && p.TaskID != "" && !waits {
					if err := w.fixCI(ctx, client, gr, p, failed); err != nil {
						errs = append(errs, fmt.Sprintf("%s#%d: %v", name, p.Pull.Number, err))
					}
				}
			case method != "":
				if err := w.mergeWhenReady(ctx, client, gr, p, method, checks); err != nil {
					errs = append(errs, fmt.Sprintf("%s#%d: %v", name, p.Pull.Number, err))
				}
			}
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("following pull requests: %s", strings.Join(errs, "; "))
	}
	return nil
}

// ciFixFlag keeps how many times a task went on with its failed CI and the head it last did for, and ciNotRunFlag the
// head and the checks of a CI that could not start.
func ciFixFlag(id string) string    { return "cifix:" + id }
func ciNotRunFlag(id string) string { return "cinotrun:" + id }

// ciTries reads the flag of ciFixFlag: how many times the task went on, and whether it may again for the CI at head.
func ciTries(flag, head string) (int, bool) {
	tries, sha, _ := strings.Cut(flag, " ")
	n, _ := strconv.Atoi(tries)
	return n, sha != head && n < CIFixes
}

// fixCI has a done task's agent go on with what failed in its pull request's CI, once for each head and CIFixes times
// at most. Follow leaves out one that waits for its turn to catch up with its base.
func (w *Watcher) fixCI(ctx context.Context, client github.Client, gr github.Repo, p store.Pull, failed []github.Check) error {
	t, err := w.Store.Get(p.TaskID)
	if err != nil || t.State != store.Done {
		return nil
	}
	var rep factory.Report
	if json.Unmarshal(t.Report, &rep) != nil || rep.Worktree.Dir == "" {
		return nil
	}
	key := ciFixFlag(t.ID)
	last, _, _ := w.Store.Flag(key)
	n, left := ciTries(last, p.Pull.HeadSHA)
	if !left {
		return nil
	}
	// A rerun gives its checks new ids: the same failed checks on the same head were classified already.
	ids := []string{p.Pull.HeadSHA}
	for _, c := range failed {
		ids = append(ids, strconv.FormatInt(c.ID, 10))
	}
	told := ciNotRunFlag(t.ID)
	seen := strings.Join(ids, " ")
	if was, _, _ := w.Store.Flag(told); was == seen {
		return nil
	}
	notes := map[int64][]github.Annotation{}
	var real []github.Check
	why := ""
	for _, c := range failed {
		if c.ID != 0 {
			if ns, err := client.Annotations(ctx, gr, c.ID); err == nil {
				notes[c.ID] = ns
			}
		}
		if r := NotStarted(c, notes[c.ID]); r != "" {
			why = cmp.Or(why, r)
			continue
		}
		real = append(real, c)
	}
	if len(real) == 0 {
		was, _, _ := w.Store.Flag(told)
		if err := w.Store.SetFlag(told, seen); err != nil {
			return err
		}
		if sha, _, _ := strings.Cut(was, " "); sha == p.Pull.HeadSHA {
			return nil
		}
		w.say("%s's CI could not run on #%d (commit %s), so task %s does not go on: %s", repo.Name(t.Source), p.Pull.Number, short(p.Pull.HeadSHA), t.ID, why)
		return nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s #%d failed on commit %s. Fix what fails, commit and stop; kamar pushes it.\n", reason.CIFailed.Text(), p.Pull.Number, short(p.Pull.HeadSHA))
	for i, c := range real {
		if i == 5 {
			break
		}
		fmt.Fprintf(&b, "\n- %s (%s) %s\n", c.Name, c.Conclusion, c.URL)
		if c.Summary != "" {
			b.WriteString("  " + strings.ReplaceAll(clip(c.Summary, 1500), "\n", "\n  ") + "\n")
		}
		for j, a := range notes[c.ID] {
			if j == 20 {
				break
			}
			fmt.Fprintf(&b, "  %s:%d [%s] %s\n", a.Path, a.Line, a.Level, clip(strings.TrimSpace(a.Message), 400))
		}
	}
	if err := w.Store.GoOnForKamar(t.ID, b.String()); err != nil {
		return err
	}
	if err := w.Store.SetFlag(key, fmt.Sprintf("%d %s", n+1, p.Pull.HeadSHA)); err != nil {
		return err
	}
	w.say("%s's CI failed: task %s goes on to fix it (%d of %d)", repo.Name(t.Source), t.ID, n+1, CIFixes)
	return nil
}

// conflictReply is what kamar tells a task's agent whose pull request, at head, conflicts with its base, with the base's
// head when kamar's clone could say it.
func (w *Watcher) conflictReply(ctx context.Context, r config.Repo, client github.Client, gr github.Repo, p store.Pull, head string) (string, string) {
	tip, files, came := w.baseNews(ctx, r, gr, client.Token, p, head)
	base := p.Pull.Base
	var b strings.Builder
	moved := ""
	if tip != "" {
		moved = " to " + short(tip)
	}
	fmt.Fprintf(&b, "%s #%d, %s, moved on%s and the pull request conflicts with it on commit %s: GitHub cannot merge it, and its CI does not run.\n",
		BaseFix, p.Pull.Number, base, moved, short(head))
	if len(came) > 0 {
		fmt.Fprintf(&b, "\nWhat came into %s since your branch left it:\n", base)
		for _, c := range came {
			fmt.Fprintf(&b, "- %s %s\n", c.SHA, c.Subject)
		}
	}
	if len(files) > 0 {
		b.WriteString("\nThe files that conflict:\n")
		for _, f := range files {
			fmt.Fprintf(&b, "- %s\n", f)
		}
	}
	fmt.Fprintf(&b, "\nMerge %s into your branch with git merge origin/%s: kamar fetched it before this round, and you may have no "+
		"access of your own to fetch it. Then resolve the conflicts keeping what both sides "+
		"meant, run your gates again, commit the merge and stop; kamar pushes it. Do not rebase: the pull request's commits stay. "+
		"If you cannot resolve them, say why and ask the user.\n", base, base)
	return b.String(), tip
}

// Stale says whether a queued task that is to bring its pull request up to date no longer has to, because its pull
// request was merged or closed or, when it was to settle a conflict, no longer conflicts with its base, and then gives
// it back: done again as it ended before, with no round nor going on kept. When GitHub does not say, the task runs as
// it was to.
func (w *Watcher) Stale(ctx context.Context, t store.Task) bool {
	conflict := reason.Tells(t.Reply, reason.BaseConflicts)
	if t.State != store.Queued || !conflict && !reason.Tells(t.Reply, reason.BaseBroke) || t.PRNumber == 0 {
		return false
	}
	gr, client, err := w.GitHub(ctx, t.Source)
	if err != nil {
		return false
	}
	st, err := client.PullState(ctx, gr, t.PRNumber)
	if err != nil {
		w.say("reading #%d of task %s before it brings it up to date: %v", t.PRNumber, t.ID, err)
		return false
	}
	why := ""
	switch {
	case st.Merged:
		why = "was merged"
	case st.State != "open":
		why = "was closed"
	case conflict && st.Mergeable != nil && *st.Mergeable && st.MergeableState != "dirty":
		why = "no longer conflicts with its base"
	default:
		return false
	}
	key := baseFixFlag(t.ID)
	last, _, _ := w.Store.Flag(key)
	try := tryOf(last)
	finished := try.finished
	if finished.IsZero() {
		// Queued before kamar kept when it had ended: the time it went on is the closest it knows.
		finished = t.Created
		if rs, err := w.Store.RepliesOf(t.ID); err == nil && len(rs) > 0 {
			finished = rs[len(rs)-1].At
		}
	}
	back, err := w.Store.TakeBack(t.ID, t.Reply, finished)
	if err != nil {
		w.say("giving task %s back as done: %v", t.ID, err)
		return false
	}
	if !back {
		return false
	}
	// It did not go on, so it keeps its tries, and a conflict that comes again is a new one.
	left := max(try.n-1, 0)
	if st.State == "open" {
		// With no conflict left, those before are settled too.
		left = 0
	}
	_ = w.Store.SetFlag(key, strconv.Itoa(left))
	w.say("%s#%d %s before task %s brought it up to date: the task is done again, as it was", repo.Name(t.Source), t.PRNumber, why, t.ID)
	return true
}

// staleBaseFixes gives back the queued tasks to bring their pull requests up to date, with a base they conflict with or
// that breaks them, whose pull requests no longer need it, without waiting for their turn.
func (w *Watcher) staleBaseFixes(ctx context.Context) error {
	var errs []error
	for _, prefix := range []string{BaseFix, BaseBroke} {
		ts, err := w.Store.QueuedWith(prefix)
		for _, t := range ts {
			w.Stale(ctx, t)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// Settle closes as done a task whose round to settle its pull request's conflict with its base ended short, needing a
// person, asking, not done or failed, as when kamar could not push what it did, because the pull request was merged
// while it ran: what the round changed has nowhere to go, nobody has to look at it, and the tasks that go after it go
// on. A round that fixed what its base broke is not done so: the base may be broken, and leaveBroken says it. It asks GitHub
// when what kamar keeps of the pull request does not say it was merged, and reports whether it closed it.
func (w *Watcher) Settle(ctx context.Context, id string) bool {
	t, err := w.Store.Get(id)
	if err != nil {
		return false
	}
	return w.settle(ctx, t, true)
}

// settledBaseFixes closes as done, as Settle does, the tasks whose round to bring their pull request up to date ended
// short while the pull request was merged, as what kamar keeps of the pull request says.
func (w *Watcher) settledBaseFixes(ctx context.Context) error {
	var errs []error
	for _, prefix := range []string{BaseFix, BaseBroke} {
		ts, err := w.Store.EndedShortWith(prefix)
		for _, t := range ts {
			w.settleListed(ctx, t)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// settledByMerge closes as done the tasks that needed a person and whose pull request was merged since, as what kamar
// keeps of the pull request says: whoever merged it saw to them.
func (w *Watcher) settledByMerge(ctx context.Context) error {
	ts, err := w.Store.NeedingPersonWithPull()
	for _, t := range ts {
		w.settleListed(ctx, t)
	}
	return err
}

// settleListed is settle on a task of a list, whose whole report it reads only once its pull request was merged.
func (w *Watcher) settleListed(ctx context.Context, t store.Task) {
	gr, ok := github.ParseRemote(strings.SplitN(t.PRURL, "/pull/", 2)[0])
	if !ok {
		return
	}
	if p, err := w.Store.GetPull(gr.String(), t.PRNumber); err != nil || p.Pull.Merged == nil {
		return
	}
	if t, err := w.Store.Get(t.ID); err == nil {
		w.settle(ctx, t, false)
	}
}

// settle is Settle on t; ask says whether to ask GitHub when the store does not know the pull request was merged.
func (w *Watcher) settle(ctx context.Context, t store.Task, ask bool) bool {
	switch t.State {
	case store.Waiting, store.NeedsHuman, store.NotDone, store.Failed:
	default:
		return false
	}
	if t.PRNumber == 0 || t.PRURL == "" {
		return false
	}
	var r factory.Report
	if json.Unmarshal(t.Report, &r) != nil {
		return false
	}
	// The last round something was told started the run that ended so: only one to bring the pull request up to date.
	told := ""
	for _, rd := range r.Rounds {
		if rd.Told != "" {
			told = rd.Told
		}
	}
	base := reason.Tells(told, reason.BaseConflicts) || reason.Tells(told, reason.BaseBroke)
	if !base && t.State != store.NeedsHuman {
		return false
	}
	gr, ok := github.ParseRemote(strings.SplitN(t.PRURL, "/pull/", 2)[0])
	if !ok {
		return false
	}
	merged := false
	p, err := w.Store.GetPull(gr.String(), t.PRNumber)
	if err == nil && p.Pull.Merged != nil {
		merged = true
	} else if ask && base {
		if gr, client, err := w.GitHub(ctx, t.Source); err == nil {
			if st, err := client.PullState(ctx, gr, t.PRNumber); err == nil {
				merged = st.Merged
			} else {
				w.say("reading #%d of task %s after it brought it up to date: %v", t.PRNumber, t.ID, err)
			}
		}
	}
	if !merged {
		return false
	}
	if !base {
		// What the user asked for as it merged, or after, is in nothing that merged: the task still waits for them.
		asked, err := w.Store.AskedLast([]string{t.ID})
		if err != nil || !WentIn(t, p, asked[t.ID]) {
			return false
		}
	}
	if reason.Tells(told, reason.BaseBroke) {
		w.leaveBroken(t, r)
		return false
	}
	// A conflict a merged pull request no longer has: what the round changed is left out, with the person a failed push asked for, and any question or why it stopped.
	r.Pushed()
	r.NeedsHuman, r.Question, r.Why = false, "", ""
	data, err := json.Marshal(r)
	if err != nil {
		return false
	}
	done, err := w.Store.Settle(t.ID, t.State, data)
	if err != nil {
		w.say("closing task %s as done: %v", t.ID, err)
		return false
	}
	if done && !base {
		w.say("%s#%d was merged while task %s needed a person: the task is done", repo.Name(t.Source), t.PRNumber, t.ID)
	} else if done {
		w.say("%s#%d was merged while task %s brought it up to date: the task is done, and what its round changed is left out",
			repo.Name(t.Source), t.PRNumber, t.ID)
	}
	return done
}

// leaveBroken leaves to the user a task whose round fixed what its base broke in its pull request, merged while it
// ran: its gates failed on the pull request merged into the base, so the base may be broken now, and what the round
// did is in no pull request. The task is not done, and what goes after it waits; it says so once.
func (w *Watcher) leaveBroken(t store.Task, r factory.Report) {
	base := t.Base
	if gr, ok := github.ParseRemote(strings.SplitN(t.PRURL, "/pull/", 2)[0]); ok {
		if p, err := w.Store.GetPull(gr.String(), t.PRNumber); err == nil {
			base = cmp.Or(p.Pull.Base, base)
		}
	}
	base = cmp.Or(base, "its base")
	where := "in its worktree"
	if r.Worktree.Branch != "" {
		where = "on branch " + r.Worktree.Branch
	}
	why := reason.BaseBroken.With(fmt.Sprintf("%s may be broken now, and what the round did, %s, is in no pull request", base, where), "n", t.PRNumber, "base", base)
	if t.State == store.NeedsHuman && reason.CodeOf(t.Error) == reason.BaseBroken {
		return
	}
	// The failed push is behind: the pull request is merged, and pushing to it again would not reach the base.
	r.Pushed()
	r.NeedsHuman, r.Question, r.Why = true, "", why
	data, err := json.Marshal(r)
	if err != nil {
		return
	}
	left, err := w.Store.Leave(t.ID, t.State, data, why)
	if err != nil {
		w.say("leaving task %s to you: %v", t.ID, err)
		return
	}
	if left {
		w.say("%s#%d was merged while task %s fixed what %s broke in it: %s may be broken, and the fix is in no pull request: task %s waits for you",
			repo.Name(t.Source), t.PRNumber, t.ID, base, base, t.ID)
	}
}

// baseNews is what kamar's clone of the repository, fetched now, knows of a pull request that conflicts with its base:
// the base's head, the files that conflict and the commits that came into the base since its branch left it. Without
// the clone, it is nothing.
func (w *Watcher) baseNews(ctx context.Context, r config.Repo, gr github.Repo, token string, p store.Pull, head string) (string, []string, []repo.Commit) {
	var tip string
	var files []string
	var came []repo.Commit
	dir := repo.CloneDir(w.Factory.Data, r.Source)
	repo.Locked(dir, func() {
		clone, err := repo.Sync(ctx, r.Source, dir, token)
		if err != nil {
			return
		}
		if !clone.Has(ctx, head) {
			_ = clone.Fetch(ctx, w.fetchURL(gr), token, fmt.Sprintf("+refs/pull/%d/head:refs/kamar/pull/%d", p.Pull.Number, p.Pull.Number))
		}
		if tip, err = clone.Resolve(ctx, "origin/"+p.Pull.Base); err != nil || !clone.Has(ctx, head) {
			return
		}
		files, _ = clone.Conflicts(ctx, head, tip)
		came, _ = clone.Commits(ctx, head, tip, "", 20)
	})
	if len(files) > 30 {
		files = append(files[:30], "…")
	}
	return tip, files, came
}

// NotStarted is the line where GitHub said it did not start a check's job for the account's billing (failed payments,
// a spending limit or no Actions minutes left), or "" when the check ran: then its failure is the code's. Only GitHub's
// own sentences count, not loose words a job that ran could print.
func NotStarted(c github.Check, notes []github.Annotation) string {
	texts := []string{c.Summary}
	for _, a := range notes {
		texts = append(texts, a.Message)
	}
	for _, text := range texts {
		for _, line := range strings.Split(text, "\n") {
			l := strings.ToLower(line)
			if strings.Contains(l, "job was not started") ||
				strings.Contains(l, "used all of your included") && strings.Contains(l, "minutes") {
				return strings.TrimSpace(line)
			}
		}
	}
	return ""
}

// stillAsked is how the user wants a pull request merged once ready, and empty once its head is not the commit they saw as
// they asked: nobody has seen the one there is now.
func (w *Watcher) stillAsked(ctx context.Context, client github.Client, gr github.Repo, p store.Pull, method string) (string, error) {
	at, _, _ := w.Store.Flag(AskedAt(gr.String(), p.Pull.Number))
	if at == "" || at == p.Pull.HeadSHA {
		return method, nil
	}
	// What kamar keeps may be of before they asked.
	st, err := client.PullState(ctx, gr, p.Pull.Number)
	if err != nil || at == st.HeadSHA {
		return "", err
	}
	if is, err := w.ofRound(gr.String(), p, st.HeadSHA); err != nil || is {
		return "", err
	}
	return "", w.moved(ctx, client, gr, p.Pull.Number)
}

// roundEnded looks, for a pull request the user asked to merge while it waited for its turn, whether the round to bring
// it up to date pushed its commit: what they asked is of that one then.
func (w *Watcher) roundEnded(ctx context.Context, client github.Client, gr github.Repo, p store.Pull) error {
	in, _, err := w.Store.Flag(AskedInTurn(gr.String(), p.Pull.Number))
	if err != nil || !strings.HasSuffix(in, roundBegan) {
		return err
	}
	st, err := client.PullState(ctx, gr, p.Pull.Number)
	if err != nil {
		return err
	}
	_, err = w.ofRound(gr.String(), p, st.HeadSHA)
	return err
}

// ofRound says whether head is the commit that the round to bring a pull request up to date pushed, for one the user
// asked to merge while it waited for its turn, and has what they asked be of it: the last one of its task's branch, when
// that round is the last thing its task was told. Kamar pushes once the task is done.
func (w *Watcher) ofRound(name string, p store.Pull, head string) (bool, error) {
	number := p.Pull.Number
	in, _, err := w.Store.Flag(AskedInTurn(name, number))
	if err != nil || p.TaskID == "" {
		return false, err
	}
	at, began := strings.CutSuffix(in, roundBegan)
	if asked, _, _ := w.Store.Flag(AskedAt(name, number)); !began || asked != at || head == at {
		return false, nil
	}
	t, err := w.Store.Get(p.TaskID)
	if err != nil || t.State != store.Done {
		return false, err
	}
	var rep factory.Report
	if json.Unmarshal(t.Report, &rep) != nil || len(rep.Log) == 0 || rep.Log[len(rep.Log)-1].SHA != head {
		return false, nil
	}
	if !toCatchUp(rep.Rounds) {
		return false, nil
	}
	return true, errors.Join(w.Store.SetFlag(AskedInTurn(name, number), head), w.Store.SetFlag(AskedAt(name, number), head))
}

// toCatchUp says whether the last thing these rounds were told is to bring the pull request up to date with its base. One
// that goes on after its computer stopped, was paused or was changed may say only that, and the one before what for.
func toCatchUp(rounds []factory.Round) bool {
	for _, rd := range slices.Backward(rounds) {
		if asked := store.AskedIn(rd.Told); len(asked) > 0 {
			return !slices.ContainsFunc(asked, func(part string) bool {
				return !reason.Tells(part, reason.BaseConflicts) && !reason.Tells(part, reason.BaseBroke)
			})
		}
	}
	return false
}

// inTurn says whether a pull request the user asked to merge while it waited for its turn still has to catch up with its
// base at head: it waits for its turn, or the round to bring it up to date runs or has just ended.
func (w *Watcher) inTurn(name string, p store.Pull, head string) bool {
	in, _, _ := w.Store.Flag(AskedInTurn(name, p.Pull.Number))
	at, began := strings.CutSuffix(in, roundBegan)
	if at != head || p.TaskID == "" {
		return false
	}
	t, err := w.Store.Glance(p.TaskID)
	if err != nil {
		return false
	}
	if _, waits := behindOf(w.Store, name, p.Pull.Number); waits && t.State == store.Done {
		return true
	}
	last, _, _ := w.Store.Flag(baseFixFlag(p.TaskID))
	if !began || !strings.HasPrefix(tryOf(last).pair, head+" ") {
		return false
	}
	return t.State == store.Queued || t.State == store.Running || t.State == store.Done && w.clock().Sub(t.Finished) < baseSettle
}

// moved takes off the mark of a pull request that got another commit since the user asked to merge it.
func (w *Watcher) moved(ctx context.Context, client github.Client, gr github.Repo, number int) error {
	if err := DraftAgain(ctx, w.Store, client, gr, number); err != nil {
		return err
	}
	w.say("%s#%d is not merged as asked: another commit came since", gr, number)
	return errors.Join(w.Store.SetFlag(AutoMerge(gr.String(), number), ""), w.Store.SetFlag(AskedInTurn(gr.String(), number), ""),
		w.Store.SetFlag(BaseFirst(gr.String(), number), ""))
}

// stays takes off the mark of a pull request that cannot go in as the user asked, and keeps why.
func (w *Watcher) stays(ctx context.Context, client github.Client, gr github.Repo, number int, sha, why, detail string) error {
	if err := DraftAgain(ctx, w.Store, client, gr, number); err != nil {
		return err
	}
	name := gr.String()
	w.say("%s#%d is not merged as asked: %s", name, number, detail)
	return errors.Join(Unasked(w.Store, name, number), w.Store.SetFlag(BaseFirst(name, number), ""), w.Store.SetFlag(Stayed(name, number), sha+" "+why))
}

// DraftAgain makes a draft again of a pull request that kamar marked ready to merge it, now that it is not to be merged
// so. It goes before its mark comes off: when GitHub does not answer nothing changes, and it can be done again.
func DraftAgain(ctx context.Context, s *store.Store, client github.Client, gr github.Repo, number int) error {
	readied, _, err := s.Flag(Readied(gr.String(), number))
	if err != nil || readied == "" {
		return err
	}
	st, err := client.PullState(ctx, gr, number)
	if err != nil {
		return err
	}
	if st.State == "open" && !st.Merged && !st.Draft {
		if err := client.Draft(ctx, gr, number, st.NodeID); err != nil {
			return err
		}
	}
	return s.SetFlag(Readied(gr.String(), number), "")
}

// blockedFor is how long GitHub may say a pull request is blocked after its checks end, until it counts them.
const blockedFor = 2 * time.Minute

// keptOut is why a pull request to merge when ready cannot go in now that its checks passed, with what to say of it;
// nothing when it can, or GitHub has yet to say.
// awaits says GitHub has yet to list the checks it waits for.
func (w *Watcher) keptOut(ctx context.Context, client github.Client, st github.State, base string, checks []github.Check, awaits bool) (why, detail string) {
	if st.Mergeable != nil && !*st.Mergeable || st.MergeableState == "dirty" {
		return StayedConflicts, "it conflicts with its base"
	}
	if base == "stale" {
		return StayedStale, "its gates fail on it merged into its base as it is now"
	}
	if review, err := client.ReviewDecision(ctx, st.NodeID); err == nil && (review == "REVIEW_REQUIRED" || review == "CHANGES_REQUESTED") {
		return StayedReview, "GitHub asks for a review that approves it"
	}
	switch {
	case st.Draft:
	case st.MergeableState == "behind":
		return StayedBehind, "it is behind its base"
	case st.MergeableState == "blocked" && !awaits && !slices.ContainsFunc(checks, func(c github.Check) bool { return time.Since(c.At) < blockedFor }):
		return StayedBlocked, "GitHub says it is blocked"
	}
	return "", ""
}

// mergeWhenReady marks a draft ready once its checks pass, and merges it when GitHub says nothing blocks it. What the
// user asked to merge and cannot go in stays out, with why.
func (w *Watcher) mergeWhenReady(ctx context.Context, client github.Client, gr github.Repo, p store.Pull, method string, checks []github.Check) error {
	st, err := client.PullState(ctx, gr, p.Pull.Number)
	if err != nil {
		return err
	}
	if st.Merged || st.State != "open" {
		return Unasked(w.Store, gr.String(), p.Pull.Number)
	}
	asked, _, _ := w.Store.Flag(AskedAt(gr.String(), p.Pull.Number))
	if asked != "" && asked != st.HeadSHA {
		if is, err := w.ofRound(gr.String(), p, st.HeadSHA); err != nil || is {
			return err
		}
		return w.moved(ctx, client, gr, p.Pull.Number)
	}
	if asked != "" && w.inTurn(gr.String(), p, st.HeadSHA) {
		return nil
	}
	base := baseState(w.Store, store.Pull{Repo: gr.String(), Pull: github.Pull{Number: p.Pull.Number, HeadSHA: st.HeadSHA}})
	readied, at, _ := w.Store.Flag(Readied(gr.String(), p.Pull.Number))
	why, detail := w.keptOut(ctx, client, st, base, checks, readied == ReadiedAwaits && time.Since(at) < blockedFor)
	if asked != "" && why != "" {
		return w.stays(ctx, client, gr, p.Pull.Number, st.HeadSHA, why, detail)
	}
	// Any other mark stays on, and says why it waits until GitHub lets it in.
	if why != "" {
		why = st.HeadSHA + " " + why
	}
	if was, _, _ := w.Store.Flag(Stayed(gr.String(), p.Pull.Number)); was != why {
		if err := w.Store.SetFlag(Stayed(gr.String(), p.Pull.Number), why); err != nil {
			return err
		}
	}
	if p.Pull.Draft || st.Draft {
		if err := client.Ready(ctx, gr, p.Pull.Number); err != nil || asked == "" || !st.Draft {
			return err
		}
		return w.Store.SetFlag(Readied(gr.String(), p.Pull.Number), "yes")
	}
	switch st.MergeableState {
	case "clean", "unstable", "has_hooks":
	default:
		// Blocked by a review, behind its base or with conflicts, or GitHub has yet to say: kamar waits, and the pull
		// request's page says why.
		return nil
	}
	if at := w.markedAt(gr.String(), p.Pull.Number); at != "" && at != st.HeadSHA {
		// Kamar merges on its own only the commit it judged.
		return nil
	}
	if base != "" {
		// Its checks passed on a base that has moved since: its gates fail on the base as it is now, or kamar has yet to
		// run them so.
		return nil
	}
	if err := client.Merge(ctx, gr, p.Pull.Number, method, st.HeadSHA); err != nil {
		// Another merge into its base at that moment is no reason: it goes in the next time.
		if asked != "" && strings.Contains(err.Error(), ": 405 ") && !strings.Contains(err.Error(), "Base branch was modified") {
			return w.stays(ctx, client, gr, p.Pull.Number, st.HeadSHA, StayedBlocked, err.Error())
		}
		return err
	}
	if err := w.merged(gr.String(), p); err != nil {
		return err
	}
	return Unasked(w.Store, gr.String(), p.Pull.Number)
}

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// toldForbidden says whether kamar already said GitHub keeps it from reading a repository's checks, and from now on
// it has.
func (w *Watcher) toldForbidden(name string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.forbidden == nil {
		w.forbidden = map[string]bool{}
	}
	told := w.forbidden[name]
	w.forbidden[name] = true
	return told
}
