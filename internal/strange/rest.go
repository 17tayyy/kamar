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
// a row, up to restMost.
const (
	restFirst = 10 * time.Minute
	restMost  = 4 * time.Hour
)

// rest is how the reviewer of the notes waits after its runs that fail. A restart forgets it, as it does a Streak.
type rest struct {
	mu     sync.Mutex
	streak *store.Streak
	wait   time.Duration
	until  time.Time
}

// errPlanFull is a run the plan's limit stopped, which is no failure of the reviewer's.
var errPlanFull = errors.New("the plan's limit stopped the agent")

// errNoAnswer and errNoVerdict are a run that ended, even once told to close, with no answer or with a verdict on none
// of its changes. When it had only one, the change may be why.
var (
	errNoAnswer  = errors.New("the agent gave no answer")
	errNoVerdict = errors.New("the agent gave no verdict")
)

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

// reviewerRan keeps how a run of the reviewer of the notes went, err being nil when it answered: after a failure the
// next one waits longer each time, and after too many in a row, as Streak says, an alert stops it. After one the plan's
// limit stopped it waits a little, and Held says the rest, by the plan of the account the next one would run with.
func (s *Strange) reviewerRan(err error) {
	r := &s.rest
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.streak == nil {
		r.streak = store.DefaultStreak()
	}
	if err == nil {
		r.streak.Clear(ReviewerAlert)
		r.wait, r.until = 0, time.Time{}
		return
	}
	now := s.clock()
	if errors.Is(err, errPlanFull) {
		r.until = now.Add(restFirst)
		return
	}
	times, since, due := r.streak.Fail(ReviewerAlert, now)
	if due {
		aerr := s.Store.RaiseAlert(store.Alert{Key: ReviewerAlert, Kind: store.AlertNotesReviewer, Name: "the reviewer of the notes",
			Fix: "retry", Why: clip(err.Error(), 1000), Times: times, Since: since, At: now})
		if aerr == nil {
			r.streak.Clear(ReviewerAlert)
			r.wait, r.until = 0, time.Time{}
			log.Printf("the reviewer of the notes failed %d times in a row: kamar stops it until the user has it try again", times)
			return
		}
		log.Printf("raising the alert of the reviewer of the notes: %v", aerr)
	}
	r.wait = min(max(2*r.wait, restFirst), restMost)
	r.until = now.Add(r.wait)
	log.Printf("the reviewer of the notes failed %d times in a row: it tries again in %s", times, r.wait)
}

// reviewerGoesOn ends the wait after a failure, as the change it failed on no longer waits. The failure still counts for
// the alert, until the reviewer judges another.
func (s *Strange) reviewerGoesOn() {
	s.rest.mu.Lock()
	defer s.rest.mu.Unlock()
	s.rest.until = time.Time{}
}

// reviewerOff forgets the failures of the reviewer of the notes and its alert, as the user turned it off: it starts
// afresh once they turn it on.
func (s *Strange) reviewerOff() error {
	s.reviewerRan(nil)
	if _, err := s.Store.ClearAlert(ReviewerAlert); err != nil {
		return fmt.Errorf("clearing the alert of the reviewer of the notes: %w", err)
	}
	return nil
}
