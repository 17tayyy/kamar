package strange

import (
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/store"
)

// ReviewerAlert is the key of the alert that stops the reviewer of the notes once it failed again and again.
const ReviewerAlert = store.AlertNotesReviewer

// restFirst is how long the reviewer of the notes waits after a run of its fails, twice as long after each one more in
// a row, up to restMost, until it judges a change or drops the one it waited for.
const (
	restFirst = 10 * time.Minute
	restMost  = 4 * time.Hour
)

// The failures that raise ReviewerAlert, each on its own, once there are several in a row with a verdict on no change in
// between: the runs that failed whatever their change, and the changes dropped as ones it could not judge. A run of one
// change that gets no verdict is in neither until the change is dropped, as the change may be why.
const (
	runsFailed     = ReviewerAlert + " runs"
	changesDropped = ReviewerAlert + " dropped"
)

// rest is how the reviewer of the notes waits after its runs that fail. A restart forgets it, as it does a Streak.
type rest struct {
	mu     sync.Mutex
	streak *store.Streak
	// times is how many runs failed in a row, whatever why, and since when.
	times int
	since time.Time
	wait  time.Duration
	until time.Time
}

// clear forgets every failure.
func (r *rest) clear() {
	r.streak, r.times, r.wait, r.until = store.DefaultStreak(), 0, 0, time.Time{}
}

// failed counts a failure of what, one of those that raise the alert, and says whether they are too many in a row.
func (r *rest) failed(what string, now time.Time) bool {
	if r.streak == nil {
		r.streak = store.DefaultStreak()
	}
	_, _, due := r.streak.Fail(what, now)
	return due
}

// errPlanFull is a run the plan's limit stopped, which is no failure of the reviewer's.
var errPlanFull = errors.New("the plan's limit stopped the agent")

// errNoAnswer and errNoVerdict are a run that ended, even once told to close, with no answer or with a verdict on none
// of its changes. When it had only one, the change may be why.
var (
	errNoAnswer  = errors.New("the agent gave no answer")
	errNoVerdict = errors.New("the agent gave no verdict")
)

func unanswered(err error) bool { return errors.Is(err, errNoAnswer) || errors.Is(err, errNoVerdict) }

// unjudgedRuns is how many runs of its own, with no verdict, a change gets before kamar drops it.
const unjudgedRuns = 3

// failures are the runs of the reviewer of the notes that failed with a change that waits, and how many of them were of
// that change alone and gave it no verdict.
type failures struct{ runs, unjudged int }

// reviewerRests says whether the reviewer of the notes must not run now: it waits after a run that failed, or it failed
// so many times in a row that kamar stopped it until the user has it try again.
func (s *Strange) reviewerRests() bool {
	if a, err := s.Store.AlertOf(ReviewerAlert); err != nil || a != nil {
		return true
	}
	s.rest.mu.Lock()
	defer s.rest.mu.Unlock()
	return s.clock().Before(s.rest.until)
}

// reviewerRan keeps how a run of the reviewer of the notes on so many changes went, err being nil when it judged any:
// after a failure the next one waits longer each time, and after too many in a row, as Streak says, an alert stops it.
// After one the plan's limit stopped it waits a little, and Held says the rest, by the plan of the account the next one
// would run with.
func (s *Strange) reviewerRan(err error, changes int) {
	r := &s.rest
	r.mu.Lock()
	defer r.mu.Unlock()
	if err == nil {
		r.clear()
		return
	}
	now := s.clock()
	if errors.Is(err, errPlanFull) {
		r.until = now.Add(restFirst)
		return
	}
	if r.times == 0 {
		r.since = now
	}
	r.times++
	if (changes > 1 || !unanswered(err)) && r.failed(runsFailed, now) && s.stopReviewer(err.Error(), now) {
		return
	}
	r.wait = min(max(2*r.wait, restFirst), restMost)
	r.until = now.Add(r.wait)
	log.Printf("the reviewer of the notes failed %d times in a row: it tries again in %s", r.times, r.wait)
}

// reviewerDropped counts a change kamar drops as the reviewer of the notes could not judge it, err being how its last
// run ended. The waits were for that change, so the next one goes at once and has its own; but when it could judge none
// of several in a row the changes are not why, and an alert stops it.
func (s *Strange) reviewerDropped(err error) {
	r := &s.rest
	r.mu.Lock()
	defer r.mu.Unlock()
	r.wait, r.until = 0, time.Time{}
	if now := s.clock(); r.failed(changesDropped, now) {
		s.stopReviewer(fmt.Sprintf("it could judge none of the last changes, each dropped after %d runs of its own; the last one: %v",
			unjudgedRuns, err), now)
	}
}

// stopReviewer raises the alert that stops the reviewer of the notes, and says whether it could. It is called with
// s.rest locked.
func (s *Strange) stopReviewer(why string, now time.Time) bool {
	r := &s.rest
	if err := s.Store.RaiseAlert(store.Alert{Key: ReviewerAlert, Kind: store.AlertNotesReviewer, Name: "the reviewer of the notes",
		Fix: "retry", Why: clip(why, 1000), Times: r.times, Since: r.since, At: now}); err != nil {
		log.Printf("raising the alert of the reviewer of the notes: %v", err)
		return false
	}
	log.Printf("the reviewer of the notes failed %d times in a row: kamar stops it until the user has it try again", r.times)
	r.clear()
	return true
}

// reviewerOff forgets the failures of the reviewer of the notes and its alert, as the user turned it off: it starts
// afresh once they turn it on.
func (s *Strange) reviewerOff() error {
	s.reviewerRan(nil, 0)
	if _, err := s.Store.ClearAlert(ReviewerAlert); err != nil {
		return fmt.Errorf("clearing the alert of the reviewer of the notes: %w", err)
	}
	return nil
}
