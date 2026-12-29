package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/store"
)

const (
	// slowReady is how long readying a task for a computer takes before kamar says in its log what took so long.
	slowReady = 5 * time.Second
	// answerWait is how long a request for work waits for its task to be readied, less than the minute its computer waits
	// for the answer. Up to a quarter of it goes to seeing whether the task still has to run.
	answerWait = 40 * time.Second
	// readyLimit is how long readying a task may take in all: what is not there by then, the task goes without.
	readyLimit = 5 * time.Minute
	// readyKept is how long a task kamar readied stays ready for the computer that asks again.
	readyKept = 10 * time.Minute
)

// nextIsStale says whether the next task of the computer called machine no longer has to run, as Stale gives it back.
// GitHub is who knows: one it says nothing of within most, or what is left for the answer, runs as it was to. What asks
// it may go on past its context, so it is not waited for.
func (s *Server) nextIsStale(ctx context.Context, machine string, left, most time.Duration) bool {
	if s.Stale == nil || left <= 0 {
		return false
	}
	t, ok, err := s.Store.Next(machine)
	if err != nil || !ok {
		return false
	}
	asking, cancel := context.WithTimeout(ctx, min(left, most))
	defer cancel()
	stale := make(chan bool, 1)
	go func() { stale <- s.Stale(asking, t) }()
	select {
	case is := <-stale:
		return is
	case <-asking.Done():
		if ctx.Err() == nil {
			log.Printf("nothing said in %s whether task %s still has to run: it runs as it was to", min(left, most).Round(time.Millisecond), t.ID)
		}
		return false
	}
}

// readying is a task being readied for a computer, or ready once done is closed: it outlives the request that asked for
// it, so that one that takes longer than its computer waits is there for the next request instead of starting over.
type readying struct {
	asked string
	done  chan struct{}
	task  ClaimedTask
	ended time.Time
}

// readied is a task a computer is to run as it gets it, once it is ready; false when it is not by the time the request
// has to answer, or its computer left.
func (s *Server) readied(ctx context.Context, t store.Task, wait time.Duration) (ClaimedTask, bool) {
	asked := askedOf(t)
	s.mu.Lock()
	p := s.readyings[t.ID]
	if p == nil || p.asked != asked {
		p = &readying{asked: asked, done: make(chan struct{})}
		if s.readyings == nil {
			s.readyings = map[string]*readying{}
		}
		s.readyings[t.ID] = p
		base := s.ctx
		if base == nil {
			base = context.Background()
		}
		s.turns.Add(1)
		go func() {
			defer s.turns.Done()
			limit := readyLimit
			if s.ReadyLimit > 0 {
				limit = s.ReadyLimit
			}
			ctx, cancel := context.WithTimeout(base, limit)
			defer cancel()
			ct := s.getReady(ctx, t)
			s.mu.Lock()
			p.task, p.ended = ct, time.Now()
			s.mu.Unlock()
			close(p.done)
		}()
	}
	s.mu.Unlock()
	late := time.NewTimer(max(wait, time.Second/10))
	defer late.Stop()
	select {
	case <-p.done:
	case <-late.C:
		return ClaimedTask{}, false
	case <-ctx.Done():
		return ClaimedTask{}, false
	}
	ct := p.task
	// Its text may be its issue's, read as it was readied; the rest of the task is as it is handed now.
	t.Text = ct.Task.Text
	ct.Task = t
	// Its secrets as they are now: one given hosts since it was readied goes apart, for no agent to get its value.
	ct.Secrets, ct.Hosted = nil, nil
	if t.Reviews == "" {
		// The code of a pull request someone else opened runs with none of them.
		ct.Secrets, ct.Hosted = s.runSecrets(t.Source)
	}
	return ct, true
}

// askedOf is what of a task what its agents read is made from: once it changed, the task is readied anew.
func askedOf(t store.Task) string {
	asked, _ := json.Marshal([]any{t.Source, t.Base, t.Text, t.Issue, t.IssueRead, t.Plan, t.Reply, t.Gates, t.ReportOnly, t.Chat, t.OwnIssue, t.Files})
	return string(asked)
}

// forgetReadied drops what was readied of the tasks their computer has, as these ids say, and of those no computer asked
// for in a while.
func (s *Server) forgetReadied(has ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range has {
		delete(s.readyings, id)
	}
	for id, p := range s.readyings {
		if !p.ended.IsZero() && time.Since(p.ended) > readyKept {
			delete(s.readyings, id)
		}
	}
}

// getReady is a task a computer is to run as it gets it, with what its agents read of the user's brain and what they run
// with. It says in the log how long each part took when it took long, as the computer waits for it.
func (s *Server) getReady(ctx context.Context, t store.Task) ClaimedTask {
	began, waited := time.Now(), s.Store.Waited()
	last, took := began, []string{}
	lap := func(what string) {
		now := time.Now()
		took = append(took, fmt.Sprintf("%s %s", what, now.Sub(last).Round(time.Millisecond)))
		last = now
	}
	if s.IssueFor != nil && t.Plan {
		t.Text = s.IssueFor(ctx, t)
		lap("its issue")
	}
	ct := s.claimed(ctx, t)
	lap("its token and setup")
	if s.NotesFor != nil {
		w := s.NotesFor(ctx, t)
		ct.Notes, ct.NotePaths, ct.NotesRepo = w.Text, w.Paths, w.Repo
		lap("its notes")
	}
	if s.BrainFor != nil && (ct.Learn || t.Plan) {
		ct.Brain = s.BrainFor(ctx, t)
	}
	if s.PreferencesFor != nil && ct.Learn {
		ct.Preferences = s.PreferencesFor(ctx, t)
	}
	if s.NoteWordsFor != nil && ct.Learn {
		ct.NoteWords = s.NoteWordsFor(ctx, t)
	}
	if s.DecisionsFor != nil {
		ct.Decisions = s.DecisionsFor(ctx, t)
	}
	if s.ShelfNotesFor != nil {
		ct.ShelfNotes = s.ShelfNotesFor(ctx, t)
	}
	if s.ShelvesFor != nil && (ct.Brain != nil || ct.Decisions != nil || ct.ShelfNotes != nil) {
		ct.Shelves = s.ShelvesFor(ctx, t)
	}
	lap("the rest of the brain")
	if whole := time.Since(began); whole > slowReady {
		log.Printf("readying task %s for its computer took %s: %s; all that asked the database waited %s for it meanwhile", t.ID,
			whole.Round(time.Millisecond), strings.Join(took, ", "), (s.Store.Waited() - waited).Round(time.Millisecond))
	}
	return ct
}
