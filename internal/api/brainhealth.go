package api

import (
	"context"
	"log"
	"net/http"
	pathpkg "path"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/strange"
)

const (
	// fixedFor is how far back the page says what kamar put right in the brain.
	fixedFor = 7 * 24 * time.Hour
	// checkMost is how long a check of the brain the user asked for may take.
	checkMost = 10 * time.Minute
)

// brainHealth is how the brain stands and how kamar keeps it in order, all of it whatever project is chosen.
type brainHealth struct {
	// Off says that kamar does not check it on its own, and At when it last did, or the user had it do so.
	Off bool       `json:"off,omitempty"`
	At  *time.Time `json:"at,omitempty"`
	// Checking says that it checks it now, as the user asked, and Failed why the last time they did it could not,
	// while no other check ended since.
	Checking bool   `json:"checking,omitempty"`
	Failed   string `json:"failed,omitempty"`
	// Notes are those of the brain that are not archived, and Sound those of them the last check found nothing in.
	Notes     int           `json:"notes"`
	Sound     int           `json:"sound"`
	Fixed     []fixedNote   `json:"fixed"`
	Librarian librarianView `json:"librarian"`
	// IdleWeeks are how many a note goes unused before the librarian archives it.
	IdleWeeks int         `json:"idle_weeks"`
	Skills    []skillView `json:"skills"`
}

// checkFailure is why a check the user asked for could not end, and when.
type checkFailure struct {
	why string
	at  time.Time
}

// fixedNote is a note a check found something wrong in and a later one no longer did, with all it was, the latest first.
type fixedNote struct {
	brainPlace
	Path  string    `json:"path"`
	Title string    `json:"title"`
	Kind  string    `json:"kind,omitempty"`
	At    time.Time `json:"at"`
	Was   []noteWas `json:"was"`
}

type noteWas struct {
	Ref     string `json:"ref"`
	Message string `json:"message"`
}

func (s *Server) getBrainHealth(w http.ResponseWriter, r *http.Request) {
	v, err := s.brainHealth(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, v)
}

func (s *Server) brainHealth(ctx context.Context) (brainHealth, error) {
	r, err := s.brainReads(ctx)
	if err != nil {
		return brainHealth{}, err
	}
	bc, cfg := s.Strange.BrainChecked(), s.Config.Get()
	v := brainHealth{Off: cfg.Brain.Off, Checking: s.checking.Load(), Notes: len(r.live.notes), Fixed: s.fixedNotes(r, bc),
		Librarian: s.librarianNow(), IdleWeeks: cfg.Librarian.Idle(), Skills: skillsIn(r.sn)}
	if !bc.At.IsZero() {
		v.At = &bc.At
	}
	// Any other check that ended since, such as those kamar does on its own, leaves it behind.
	if f := s.checkFailed.Load(); f != nil && !v.Checking && f.at.After(bc.At) {
		v.Failed = f.why
	}
	wrong := map[string]bool{}
	for _, f := range bc.Findings {
		wrong[f.Note] = true
	}
	for _, k := range r.live.notes {
		if !wrong[k.path] {
			v.Sound++
		}
	}
	return v, nil
}

// fixedNotes are the notes kamar put right lately, the last one first.
func (s *Server) fixedNotes(r *brainReads, bc strange.BrainCheck) []fixedNote {
	out, at := []fixedNote{}, map[string]int{}
	since := s.now().Add(-fixedFor)
	for _, f := range bc.Fixed {
		if f.At.Before(since) {
			continue
		}
		i, ok := at[f.Note]
		if !ok {
			shelf, _ := memory.ShelfOf(f.Note)
			n := fixedNote{brainPlace: r.placeOf(shelf, ""), Path: f.Note, Title: strings.TrimSuffix(pathpkg.Base(f.Note), ".md")}
			if k := r.notes[f.Note]; k != nil {
				n.Title, n.Kind = k.title, k.kind
			}
			i, at[f.Note] = len(out), len(out)
			out = append(out, n)
		}
		n := &out[i]
		n.Was = append(n.Was, noteWas{Ref: f.Ref, Message: f.Message})
		if f.At.After(n.At) {
			n.At = f.At
		}
	}
	slices.SortStableFunc(out, func(a, b fixedNote) int { return b.At.Compare(a.At) })
	return out
}

// checkNow has kamar check the brain, as the user asked in its page, and answers once it started.
func (s *Server) checkNow(w http.ResponseWriter, r *http.Request) {
	s.startCheck()
	s.getBrainHealth(w, r)
}

// startCheck has kamar check the brain now, as the user asked, whoever goes on looking. One at a time.
func (s *Server) startCheck() {
	if !s.checking.CompareAndSwap(false, true) {
		return
	}
	base := s.ctx
	if base == nil {
		base = context.Background()
	}
	s.rereads.Add(1)
	go func() {
		defer s.rereads.Done()
		ctx, cancel := context.WithTimeout(base, checkMost)
		defer cancel()
		var failed *checkFailure
		if _, err := s.Strange.CheckBrain(ctx); err != nil && base.Err() == nil {
			log.Printf("checking the brain: %v", err)
			// By the clock the checks have, to compare it with theirs.
			failed = &checkFailure{why: err.Error(), at: time.Now()}
		}
		s.checkFailed.Store(failed)
		s.checking.Store(false)
		s.Hub.Publish(Event{Type: "changed"})
	}()
	s.Hub.Publish(Event{Type: "changed"})
}
