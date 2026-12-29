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

// The pull requests of tasks that their base conflicts with, or breaks, catch up with it one at a time: the next one
// only once the one before is merged or closed, or its task stops short, since each merge would undo what the others
// did meanwhile. Each repository and base has its own turn, kept in the store.

// BaseTurn is the flag that keeps, by repository and base, whose turn it is to catch up, as a baseTurn.
func BaseTurn(name, base string) string { return "base-turn:" + name + "@" + base }

// baseWaits starts the flags that keep, by pull request, what it has to catch up with, as a lagging.
const baseWaits = "base-wait:"

// BaseWait is the flag that keeps what a pull request has to catch up with, from when kamar sees it until its task
// goes on or it no longer has to.
func BaseWait(name string, number int) string { return fmt.Sprintf("%s%s#%d", baseWaits, name, number) }

// BaseFirst is the flag that keeps when the user asked to merge a pull request that waited for its turn, which puts it
// first in the line until its round begins.
func BaseFirst(name string, number int) string { return fmt.Sprintf("base-first:%s#%d", name, number) }

// baseTurn is whose turn it is to catch up with a base: the number of the pull request that has it, none with 0, and
// those it goes back to, the last one passed first. These had it, up to date, when one the user asked to merge went
// before them.
type baseTurn struct {
	has  int
	owed []int
}

func (b baseTurn) String() string {
	if b.has == 0 && len(b.owed) == 0 {
		return ""
	}
	s := strconv.Itoa(b.has)
	for _, n := range b.owed {
		s += " " + strconv.Itoa(n)
	}
	return s
}

func turnOf(flag string) baseTurn {
	var b baseTurn
	for i, f := range strings.Fields(flag) {
		n, _ := strconv.Atoi(f)
		if i == 0 {
			b.has = n
		} else if n != 0 {
			b.owed = append(b.owed, n)
		}
	}
	return b
}

// without is b once a pull request has no turn, nor gets it back.
func (b baseTurn) without(number int) baseTurn {
	if b.has == number {
		b.has = 0
	}
	b.owed = slices.DeleteFunc(slices.Clone(b.owed), func(n int) bool { return n == number })
	return b
}

// What a round to bring a pull request up to date was for.
const (
	tryConflicts = "conflicts"
	tryBreaks    = "breaks"
)

// Waiting is how a pull request that its base conflicts with, or breaks without conflicting, waits for its turn to catch
// up: Turn is the pull request whose turn it is, and Behind the one just before it in the line.
type Waiting struct {
	Base   string `json:"base"`
	Breaks bool   `json:"breaks,omitempty"`
	Behind int    `json:"behind"`
	Turn   int    `json:"turn,omitempty"`
	// Computer is the one of the user's its task goes on on, when it is off: the others go before it until it is back.
	Computer string `json:"computer,omitempty"`
}

// lagging is a pull request that has to catch up, with what its task is told once its turn comes.
type lagging struct {
	Waiting
	Head string `json:"head"`
	// Tip is the base's head: as GitHub has it when they conflict, and the one the gates failed on when it breaks.
	Tip string `json:"tip"`
	// Unsure says GitHub is working out again whether it conflicts.
	Unsure bool `json:"unsure,omitempty"`
	// Reply is what the task is told when its base breaks it, and Since a moment just before a merge that did.
	Reply string    `json:"reply,omitempty"`
	Since time.Time `json:"since,omitzero"`
}

// WaitsTurn is how an open pull request of a task waits for its turn to catch up with its base, or nil when it does not.
func WaitsTurn(s *store.Store, p store.Pull) *Waiting {
	if p.TaskID == "" || !p.Pull.Open() {
		return nil
	}
	b, ok := behindOf(s, p.Repo, p.Pull.Number)
	if !ok || b.Behind == 0 || b.Base != p.Pull.Base {
		return nil
	}
	// A task the user had go on meanwhile is at work.
	if t, err := s.Glance(p.TaskID); err != nil || t.State != store.Done {
		return nil
	}
	return &b.Waiting
}

// GoFirst puts first in the line a pull request that waits for its turn, as when the user asks to merge it, and says
// whether it waited. A round that runs is not cut: it goes when that round ends.
func GoFirst(s *store.Store, name string, number int) (bool, error) {
	p, err := s.GetPull(name, number)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil || WaitsTurn(s, p) == nil {
		return false, err
	}
	return true, s.SetFlag(BaseFirst(name, number), time.Now().UTC().Format(time.RFC3339Nano))
}

// placedAs has b wait where was did, until the turn is given again.
func (b *lagging) placedAs(was lagging) {
	b.Behind, b.Turn, b.Computer = was.Behind, was.Turn, was.Computer
}

func behindOf(s *store.Store, name string, number int) (lagging, bool) {
	raw, _, _ := s.Flag(BaseWait(name, number))
	var b lagging
	return b, raw != "" && json.Unmarshal([]byte(raw), &b) == nil
}

// keepBehind keeps b as what a pull request has to catch up with, or that it has nothing to with nil. It writes only
// what changes, with turns held.
func (w *Watcher) keepBehind(name string, number int, b *lagging) error {
	raw := ""
	if b != nil {
		data, err := json.Marshal(b)
		if err != nil {
			return err
		}
		raw = string(data)
	}
	key := BaseWait(name, number)
	if was, _, err := w.Store.Flag(key); err != nil || was == raw {
		return err
	}
	return w.Store.SetFlag(key, raw)
}

// catchUp looks at how the open pull requests of tasks of a repository stand with their bases, and gives the turn of
// each base to catch up. It returns what went wrong with each, and goes on with the others.
func (w *Watcher) catchUp(ctx context.Context, r config.Repo, client github.Client, gr github.Repo, pulls []store.Pull, fixes bool) []string {
	name := gr.String()
	var errs []string
	open := map[string]bool{}
	bases := map[string]bool{}
	for _, p := range pulls {
		if !fixes || p.TaskID == "" {
			continue
		}
		open[strconv.Itoa(p.Pull.Number)] = true
		bases[p.Pull.Base] = true
		if err := w.lookAtBase(ctx, r, client, gr, p); err != nil {
			errs = append(errs, fmt.Sprintf("%s#%d: %v", name, p.Pull.Number, err))
		}
	}
	for _, prefix := range []string{baseWaits, "base-first:"} {
		kept, err := w.Store.FlagsWith(prefix + name + "#")
		if err != nil {
			return append(errs, err.Error())
		}
		for number := range kept {
			if !open[number] {
				if err := w.Store.SetFlag(prefix+name+"#"+number, ""); err != nil {
					errs = append(errs, err.Error())
				}
			}
		}
	}
	// A base with no pull request left has no turn either.
	turns, err := w.Store.FlagsWith(BaseTurn(name, ""))
	if err != nil {
		return append(errs, err.Error())
	}
	for base := range turns {
		bases[base] = true
	}
	for base := range bases {
		if err := w.giveTurn(ctx, r, client, gr, base); err != nil {
			errs = append(errs, fmt.Sprintf("%s, catching up with %s: %v", name, base, err))
		}
	}
	return errs
}

// lookAtBase keeps whether GitHub says the pull request of a done task conflicts with its base, for giveTurn to have
// its agent bring it up to date in its turn. A task whose rounds did not settle it, BaseFixes of them or one that left
// the same conflict there, waits for the user instead.
func (w *Watcher) lookAtBase(ctx context.Context, r config.Repo, client github.Client, gr github.Repo, p store.Pull) error {
	name, number := gr.String(), p.Pull.Number
	keep := func(b *lagging) error {
		w.turns.Lock()
		defer w.turns.Unlock()
		if was, ok := behindOf(w.Store, name, number); ok && b != nil {
			b.placedAs(was)
		}
		return w.keepBehind(name, number, b)
	}
	was, waited := behindOf(w.Store, name, number)
	t, err := w.Store.Get(p.TaskID)
	if err == nil && t.State != store.Done && waited && was.Breaks {
		// It went on for something else: once it is done, it is broken still, or has a new commit to check.
		return nil
	}
	if err != nil || t.State != store.Done {
		return keep(nil)
	}
	var rep factory.Report
	if json.Unmarshal(t.Report, &rep) != nil || rep.Worktree.Dir == "" {
		// Its agent cannot go on with it.
		if err := w.release(name, p.Pull.Base, number); err != nil {
			return err
		}
		return keep(nil)
	}
	st, err := client.PullState(ctx, gr, number)
	if err != nil {
		return err
	}
	if st.Merged || st.State != "open" {
		if err := w.release(name, p.Pull.Base, number); err != nil {
			return err
		}
		return keep(nil)
	}
	key := baseFixFlag(t.ID)
	last, _, _ := w.Store.Flag(key)
	try := tryOf(last)
	// GitHub says mergeable false only for conflicts, and leaves it null while it works it out.
	if st.MergeableState != "dirty" && (st.Mergeable == nil || *st.Mergeable) {
		// A flag of before kamar kept what a round was for does not say it: with no commit since, it settled nothing.
		conflict := try.what == tryConflicts || try.what == "" && !strings.HasPrefix(try.pair, st.HeadSHA+" ")
		if st.Mergeable != nil && try.n > 0 && conflict {
			// It is settled, by the last round or by one the user had it go on for: a conflict another merge brings is a new
			// one.
			if err := w.Store.SetFlag(key, "0"); err != nil {
				return err
			}
		}
		switch {
		case !waited:
			return nil
		case was.Breaks && was.Head == st.HeadSHA && was.Base == p.Pull.Base:
			return nil
		case was.Breaks:
			if err := w.checkAgain(name, number, was.Since); err != nil {
				return err
			}
		case !was.Breaks && st.Mergeable == nil:
			was.Unsure, was.Head = true, st.HeadSHA
			return keep(&was)
		}
		return keep(nil)
	}
	// GitHub's base.sha may be the base's head at the pull request's last push, not now: it only tells pairs apart.
	at := st.HeadSHA + " " + st.BaseSHA
	if try.pair == at {
		// The task went on for this pair, so done again it ran the round kamar asked for: with no question, and nothing
		// pushed that settles it once pushing had time.
		if w.clock().Sub(t.Finished) < baseSettle {
			return keep(nil)
		}
		why := reason.ConflictsStill.Text("n", number, "base", p.Pull.Base)
		if err := w.Store.Hold(t.ID, why); err != nil {
			return err
		}
		w.say("%s#%d still conflicts with %s after its agent went on: task %s waits for you", repo.Name(t.Source), number, p.Pull.Base, t.ID)
		return keep(nil)
	}
	if try.n >= BaseFixes && !w.settled(ctx, r, gr, client.Token, number, st.HeadSHA, try) {
		why := reason.Conflicts.Text("n", number, "base", p.Pull.Base, "times", try.n)
		if err := w.Store.Hold(t.ID, why); err != nil {
			return err
		}
		// What the user has it go on for now is to settle this one: once it does, the count starts again.
		try.pair, try.what = at, tryConflicts
		try.tip, _, _ = w.baseNews(ctx, r, gr, client.Token, p, st.HeadSHA)
		if err := w.Store.SetFlag(key, try.String()); err != nil {
			return err
		}
		w.say("%s#%d conflicts with %s again: task %s waits for you", repo.Name(t.Source), number, p.Pull.Base, t.ID)
		return keep(nil)
	}
	return keep(&lagging{Waiting: Waiting{Base: p.Pull.Base}, Head: st.HeadSHA, Tip: st.BaseSHA})
}

// checkAgain has the gates of a pull request run again on it merged into its base, for the merges since then: what they
// failed on was of another commit, and until they run it does not merge.
func (w *Watcher) checkAgain(name string, number int, since time.Time) error {
	if since.IsZero() {
		return nil
	}
	at := since.UTC().Format(time.RFC3339Nano)
	if err := w.Store.SetFlag(BasePending(name, number), at); err != nil {
		return err
	}
	return w.Store.SetFlag(BaseChecked(name, number), at)
}

// settled says whether the last round a task went on for brought its pull request, now at head, up to date with the base
// it was told of, whatever came into the base since.
func (w *Watcher) settled(ctx context.Context, r config.Repo, gr github.Repo, token string, number int, head string, try baseTry) bool {
	if try.tip == "" || strings.HasPrefix(try.pair, head+" ") {
		return false
	}
	is := false
	dir := repo.CloneDir(w.Factory.Data, r.Source)
	repo.Locked(dir, func() {
		clone, err := repo.Sync(ctx, r.Source, dir, token)
		if err != nil {
			return
		}
		if !clone.Has(ctx, head) {
			_ = clone.Fetch(ctx, w.fetchURL(gr), token, fmt.Sprintf("+refs/pull/%d/head:refs/kamar/pull/%d", number, number))
		}
		if !clone.Has(ctx, head) || !clone.Has(ctx, try.tip) {
			return
		}
		if is = clone.Contains(ctx, head, try.tip); !is && try.what == tryConflicts {
			files, err := clone.Conflicts(ctx, head, try.tip)
			is = err == nil && len(files) == 0
		}
	})
	return is
}

// inLine is a pull request of a task in the line of its base.
type inLine struct {
	pull store.Pull
	task store.Task
	lagging
	// first is when the user asked to merge it, alone that kamar merges it with nobody asking once it is up to date,
	// approved that its reviewer approved it and since when.
	first    string
	alone    bool
	approved bool
	since    time.Time
	// off is that its task would go on on a computer of the user's that is off.
	off bool
}

// before orders the line: the ones the user asked to merge, the last asked first; the approved ones kamar merges by
// itself; the other approved ones, the first approved first; and the rest. Those whose computer is off go after all.
func (a inLine) before(b inLine) int {
	rank := func(l inLine) int {
		switch {
		case l.off:
			return 4
		case l.first != "":
			return 0
		case l.approved && l.alone:
			return 1
		case l.approved:
			return 2
		}
		return 3
	}
	return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(b.first, a.first), a.since.Compare(b.since), cmp.Compare(a.pull.Pull.Number, b.pull.Pull.Number))
}

// giveTurn has the agent of the pull request whose turn it is bring it up to date with the base, and keeps behind which
// one each of the others waits. The turn passes on once the pull request that has it is no longer open or its task
// stopped short, to one the user asked to merge once no round runs, or to one that can go on now while the computer
// its round waits for is off. One that was up to date when another the user asked for went before it gets it back.
func (w *Watcher) giveTurn(ctx context.Context, r config.Repo, client github.Client, gr github.Repo, base string) error {
	w.turns.Lock()
	defer w.turns.Unlock()
	name := gr.String()
	pulls, err := w.Store.OpenPulls(name)
	if err != nil {
		return err
	}
	raw, _, err := w.Store.Flag(BaseTurn(name, base))
	if err != nil {
		return err
	}
	kept := turnOf(raw)
	had := kept.has
	machines, err := w.Store.Machines()
	if err != nil {
		return err
	}
	turn, atWork, running := 0, false, 0
	// Those that could have the turn back, and whether each is at work.
	could := map[int]bool{}
	queued := map[int]inLine{}
	var line []inLine
	for _, p := range pulls {
		if p.TaskID == "" || p.Pull.Base != base {
			continue
		}
		t, err := w.Store.Glance(p.TaskID)
		if err != nil {
			continue
		}
		busy := t.State == store.Queued || t.State == store.Running
		if busy || t.State == store.Done && !w.didNothing(p, t) {
			if p.Pull.Number == had {
				turn, atWork = had, busy
			} else if slices.Contains(kept.owed, p.Pull.Number) {
				could[p.Pull.Number] = busy
			}
		}
		if p.Pull.Number == had && t.State != store.Queued {
			// Its round began: what the user asked for is done. One still in the queue may be taken back.
			if first, _, _ := w.Store.Flag(BaseFirst(name, had)); first != "" {
				if err := w.Store.SetFlag(BaseFirst(name, had), ""); err != nil {
					return err
				}
			}
		}
		if t.State == store.Queued && w.off(machines, t) {
			queued[p.Pull.Number] = inLine{pull: p, task: t}
		}
		if busy && running == 0 && (reason.Tells(t.Reply, reason.BaseConflicts) || reason.Tells(t.Reply, reason.BaseBroke)) {
			running = p.Pull.Number
		}
		if b, ok := behindOf(w.Store, name, p.Pull.Number); ok && t.State == store.Done && b.Base == base {
			// When its reviewer approved it is only in its whole report.
			if t, err = w.Store.Get(p.TaskID); err != nil {
				return err
			}
			line = append(line, w.placeOf(r, name, p, t, b, w.off(machines, t)))
		}
	}
	if turn == 0 && running != 0 {
		// One that went on before kamar kept turns, or as it stopped.
		turn, atWork = running, true
	}
	slices.SortFunc(line, inLine.before)
	if l, ok := queued[turn]; ok && len(line) > 0 && !line[0].off {
		b, passes, err := w.takeBack(name, l)
		if err != nil {
			return err
		}
		if passes {
			turn, atWork = 0, false
		}
		if b != nil {
			t, err := w.Store.Get(l.task.ID)
			if err != nil {
				return err
			}
			line = append(line, w.placeOf(r, name, l.pull, t, *b, true))
			slices.SortFunc(line, inLine.before)
		}
	}
	waits := func(number int) bool {
		return slices.ContainsFunc(line, func(l inLine) bool { return l.pull.Pull.Number == number })
	}
	var owed []int
	for _, n := range kept.owed {
		busy, ok := could[n]
		_, stuck := queued[n]
		switch {
		case !ok || n == turn || waits(n):
			// It is closed, stopped short, or has to catch up again.
		case turn == 0 && !stuck:
			turn, atWork = n, busy
		default:
			owed = append(owed, n)
		}
	}
	if !atWork && len(line) > 0 {
		next := nextOf(line, turn)
		if next.task.ID != "" && !w.unsure(name, next) {
			if err := w.goOnWithBase(ctx, r, client, gr, next); err != nil {
				return err
			}
			if turn != 0 && !waits(turn) {
				owed = append([]int{turn}, owed...)
			}
			turn = next.pull.Pull.Number
			if err := w.keepBehind(name, turn, nil); err != nil {
				return err
			}
		}
	}
	if now := (baseTurn{turn, owed}).String(); now != raw {
		if err := w.Store.SetFlag(BaseTurn(name, base), now); err != nil {
			return err
		}
	}
	before := turn
	for _, l := range line {
		number := l.pull.Pull.Number
		if number == turn {
			continue
		}
		if turn != 0 && (l.first == "" || l.off) {
			// Those that get the turn back go before it.
			for _, n := range owed {
				if _, stuck := queued[n]; !stuck {
					before = n
				}
			}
			owed = nil
		}
		waited := l.Behind != 0
		l.Behind, l.Turn, l.Computer = before, turn, ""
		if l.off {
			l.Computer = l.task.NextMachine()
		}
		if err := w.keepBehind(name, number, &l.lagging); err != nil {
			return err
		}
		if !waited && before != 0 {
			how := "conflicts with"
			if l.Breaks {
				how = "is broken by"
			}
			w.say("%s#%d %s %s and waits for its turn to catch up, behind #%d: task %s goes on then", name, number, how, base, before, l.task.ID)
		}
		before = number
	}
	return nil
}

// nextOf is the one of a sorted line that goes on now that no round runs, none when the one with the turn is up to date:
// the first of the line when nobody has the turn, when the user asked to merge it, or when the computer of the one with
// the turn is off and its own is not.
func nextOf(line []inLine, turn int) inLine {
	i := slices.IndexFunc(line, func(l inLine) bool { return l.pull.Pull.Number == turn })
	first := line[0]
	switch {
	case turn == 0, !first.off && (first.first != "" || i >= 0 && line[i].off):
		return first
	case i >= 0:
		return line[i]
	}
	return inLine{}
}

// off says whether a task would go on on a computer of the user's that is off, or that kamar does not know. One that
// updates kamar is back soon.
func (w *Watcher) off(machines []store.Machine, t store.Task) bool {
	on := t.NextMachine()
	if on == "" || on == store.AnyMachine {
		return false
	}
	now := w.clock()
	return !slices.ContainsFunc(machines, func(m store.Machine) bool { return m.Name == on && m.Worker() && (m.Online(now) || m.UpdatingNow(now)) })
}

// takeBack takes the turn from a pull request whose task waits in the queue for a computer that is off. The round kamar
// asked for is taken back with its try, and it keeps and returns what the pull request has to catch up with, to wait in
// the line again; one the user asked for stays in the queue. It says whether the turn passes on: not when the round began
// meanwhile.
func (w *Watcher) takeBack(name string, l inLine) (*lagging, bool, error) {
	p, t := l.pull, l.task
	breaks := reason.Tells(t.Reply, reason.BaseBroke)
	if !breaks && !reason.Tells(t.Reply, reason.BaseConflicts) {
		return nil, true, nil
	}
	key := baseFixFlag(t.ID)
	last, _, _ := w.Store.Flag(key)
	try := tryOf(last)
	head, tip, _ := strings.Cut(try.pair, " ")
	if try.finished.IsZero() || head == "" {
		// Queued before kamar kept when it had ended.
		return nil, true, nil
	}
	b := lagging{Waiting: Waiting{Base: p.Pull.Base, Breaks: breaks}, Head: head, Tip: tip}
	if breaks {
		// Which merge broke it is no longer kept: any since it was opened may have.
		b.Reply, b.Since = t.Reply, p.Pull.Created
	}
	// Kept before the task is done again: with the round gone, nothing else says that its base breaks it.
	if err := w.keepBehind(name, p.Pull.Number, &b); err != nil {
		return nil, false, err
	}
	// No round ran for that head and base.
	try.n, try.pair = max(try.n-1, 0), "- -"
	if err := w.Store.SetFlag(key, try.String()); err != nil {
		return nil, false, err
	}
	// Nor does it keep the turn: with its task done, it would seem to have run its round. While the task is queued with
	// nobody's turn kept, it has it.
	turn := BaseTurn(name, p.Pull.Base)
	had, _, err := w.Store.Flag(turn)
	if err != nil {
		return nil, false, err
	}
	if err := w.Store.SetFlag(turn, turnOf(had).without(p.Pull.Number).String()); err != nil {
		return nil, false, err
	}
	back, err := w.Store.TakeBack(t.ID, t.Reply, try.finished)
	if err != nil || !back {
		return nil, false, errors.Join(err, w.Store.SetFlag(turn, had), w.Store.SetFlag(key, last), w.keepBehind(name, p.Pull.Number, nil))
	}
	asked := AskedInTurn(name, p.Pull.Number)
	if at, _, _ := w.Store.Flag(asked); at != "" {
		if err := w.Store.SetFlag(asked, strings.TrimSuffix(at, roundBegan)); err != nil {
			return nil, false, err
		}
	}
	w.say("%s#%d's task %s waits for %s, which is off: its turn to catch up with %s passes on", name, p.Pull.Number, t.ID, t.Machine, p.Pull.Base)
	return &b, true, nil
}

// didNothing says whether the round a done task ran to fix what its base broke ended with nothing pushed, once pushing
// had time: nothing says its pull request is up to date, and the others do not wait for it.
func (w *Watcher) didNothing(p store.Pull, t store.Task) bool {
	last, _, _ := w.Store.Flag(baseFixFlag(t.ID))
	try := tryOf(last)
	return try.what == tryBreaks && strings.HasPrefix(try.pair, p.Pull.HeadSHA+" ") && w.clock().Sub(t.Finished) >= baseSettle
}

// unsure says whether what a pull request has to catch up with is being looked at again: GitHub works out whether it
// conflicts, or its gates are about to run here on its base as it is now. Its turn waits for that.
func (w *Watcher) unsure(name string, l inLine) bool {
	if !l.Breaks || l.task.Machine != "" {
		return l.Unsure
	}
	number := l.pull.Pull.Number
	if pending, _, _ := w.Store.Flag(BasePending(name, number)); pending == "" {
		return false
	}
	a, err := w.Store.AlertOf(MergeCheckAlert(name, number))
	return err == nil && a == nil
}

// placeOf is a pull request with what orders it in the line.
func (w *Watcher) placeOf(r config.Repo, name string, p store.Pull, t store.Task, b lagging, off bool) inLine {
	l := inLine{pull: p, task: t, lagging: b, since: t.Finished, off: off}
	l.first, _, _ = w.Store.Flag(BaseFirst(name, p.Pull.Number))
	var rep factory.Report
	if json.Unmarshal(t.Outlined(), &rep) == nil {
		last := rep.Last()
		l.approved = last.Review != nil && last.Review.Approved() && len(last.Review.Open()) == 0 && len(last.Left) == 0
		for _, rd := range rep.Rounds {
			if rd.Review != nil && rd.Review.Approved() && !rd.Review.At.IsZero() {
				l.since = rd.Review.At
				break
			}
		}
	}
	method, _, _ := w.Store.Flag(AutoMerge(name, p.Pull.Number))
	mark, _, _ := w.Store.Flag(ByKamar(name, p.Pull.Number))
	l.alone = method != "" || r.MergesSafe() && mark != Declined && w.automerging(r, name, p) &&
		!slices.ContainsFunc(Assess(w.Store, r, p).Missing, func(m Missing) bool {
			// What bringing it up to date changes: its commit, and what was read of it.
			return m.Code != MissHead && m.Code != MissChecks && m != Missing{Code: MissBrief, Detail: "stale"}
		})
	return l
}

// goOnWithBase has a done task's agent bring its pull request up to date, and counts the try, from none when the round
// before settled what it was for.
func (w *Watcher) goOnWithBase(ctx context.Context, r config.Repo, client github.Client, gr github.Repo, l inLine) error {
	p, t := l.pull, l.task
	key := baseFixFlag(t.ID)
	last, _, _ := w.Store.Flag(key)
	try := tryOf(last)
	n := try.n
	if n > 0 && w.settled(ctx, r, gr, client.Token, p.Pull.Number, l.Head, try) {
		n = 0
	}
	next := baseTry{n: n + 1, pair: l.Head + " " + l.Tip, finished: t.Finished, tip: l.Tip, what: tryBreaks}
	reply := l.Reply
	how := "fails its gates merged into"
	if !l.Breaks {
		next.what, how = tryConflicts, "conflicts with"
		reply, next.tip = w.conflictReply(ctx, r, client, gr, p, l.Head)
	}
	if err := w.Store.GoOnForKamar(t.ID, reply); err != nil {
		return err
	}
	// Going on empties when the task ended: if its pull request settles before it runs, it gets it back.
	if err := w.Store.SetFlag(key, next.String()); err != nil {
		return err
	}
	asked := AskedInTurn(p.Repo, p.Pull.Number)
	if at, _, _ := w.Store.Flag(asked); at != "" && at == l.Head {
		if err := w.Store.SetFlag(asked, at+roundBegan); err != nil {
			return err
		}
	}
	w.say("%s#%d %s %s: task %s goes on to bring it up to date (%d of %d)", repo.Name(t.Source), p.Pull.Number, how, p.Pull.Base, t.ID, n+1, BaseFixes)
	return nil
}

// release takes the turn of a base from a pull request, when it has it or was to get it back.
func (w *Watcher) release(name, base string, number int) error {
	w.turns.Lock()
	defer w.turns.Unlock()
	had, _, err := w.Store.Flag(BaseTurn(name, base))
	if err != nil {
		return err
	}
	if left := turnOf(had).without(number).String(); left != had {
		return w.Store.SetFlag(BaseTurn(name, base), left)
	}
	return nil
}

// brokenBy keeps, once the gates of a pull request ran on it merged into its base, that the base breaks it, with b, or
// that it does not, with nil: then a round that was to fix it did, and what breaks it next is new.
func (w *Watcher) brokenBy(name string, p store.Pull, b *lagging) error {
	w.turns.Lock()
	defer w.turns.Unlock()
	was, waited := behindOf(w.Store, name, p.Pull.Number)
	if b != nil {
		b.placedAs(was)
		return w.keepBehind(name, p.Pull.Number, b)
	}
	key := baseFixFlag(p.TaskID)
	last, _, _ := w.Store.Flag(key)
	if tryOf(last).n > 0 {
		if err := w.Store.SetFlag(key, "0"); err != nil {
			return err
		}
	}
	if waited && was.Breaks {
		return w.keepBehind(name, p.Pull.Number, nil)
	}
	return nil
}

func baseFixFlag(id string) string { return "basefix:" + id }

// baseTry is the basefix flag: how many times the task went on to bring its pull request up to date without settling it,
// the head and base it last did for, when the task had ended before it went on that time, the base's head it was told
// to merge, and whether for a conflict or for what the base broke. A flag of before kamar kept the last two has neither.
type baseTry struct {
	n        int
	pair     string
	finished time.Time
	tip      string
	what     string
}

func (b baseTry) String() string {
	return fmt.Sprintf("%d %s %s %s %s", b.n, b.pair, b.finished.UTC().Format(time.RFC3339), cmp.Or(b.tip, "-"), b.what)
}

func tryOf(flag string) baseTry {
	var b baseTry
	f := strings.Fields(flag)
	if len(f) > 0 {
		b.n, _ = strconv.Atoi(f[0])
	}
	if len(f) > 2 {
		b.pair = f[1] + " " + f[2]
	}
	if len(f) > 3 {
		b.finished, _ = time.Parse(time.RFC3339, f[3])
	}
	if len(f) > 5 {
		b.what = f[5]
		if f[4] != "-" {
			b.tip = f[4]
		}
	}
	return b
}
