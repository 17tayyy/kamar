package api

import (
	"context"
	"errors"
	"net/http"
	pathpkg "path"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/strange"
)

// upkeepView is how the brain stood when kamar last checked it: each note it found wrong, with what it found and what
// came of its fix, and how many fixes an agent may still draft today.
type upkeepView struct {
	At          *time.Time   `json:"at,omitempty"`
	Notes       int          `json:"notes"`
	Skipped     []string     `json:"skipped,omitempty"`
	Items       []upkeepNote `json:"items"`
	FixesLeft   int          `json:"fixes_left"`
	FixesPerDay int          `json:"fixes_per_day"`
	Off         bool         `json:"off"`
}

type upkeepNote struct {
	Path     string            `json:"path"`
	Name     string            `json:"name"`
	Shelf    string            `json:"shelf"`
	Stale    bool              `json:"stale"`
	Findings []upkeepFinding   `json:"findings"`
	Fix      *strange.BrainFix `json:"fix,omitempty"`
	// Waiting says the card with the note's fix still waits for the user.
	Waiting bool `json:"waiting,omitempty"`
}

type upkeepFinding struct {
	Severity string `json:"severity"`
	Ref      string `json:"ref"`
	Message  string `json:"message"`
	// Deploy says the note leaves work for a release or a push that came: the user's to do, not a fix.
	Deploy bool `json:"deploy,omitempty"`
}

func (s *Server) upkeep() (upkeepView, error) {
	bc := s.Strange.BrainChecked()
	cfg := s.Config.Get()
	v := upkeepView{Notes: bc.Notes, Skipped: bc.Skipped, Items: []upkeepNote{}, FixesLeft: s.Strange.FixesLeft(),
		FixesPerDay: cfg.Brain.Fixes(), Off: cfg.Brain.Off}
	if !bc.At.IsZero() {
		v.At = &bc.At
	}
	pending := map[string]bool{}
	if ps, err := s.Store.Proposals("", true, 100); err == nil {
		for _, p := range ps {
			pending[p.ID] = true
		}
	}
	at := map[string]int{}
	for _, f := range bc.Findings {
		i, ok := at[f.Note]
		if !ok {
			shelf, _ := memory.ShelfOf(f.Note)
			n := upkeepNote{Path: f.Note, Name: strings.TrimSuffix(pathpkg.Base(f.Note), ".md"), Shelf: shelf}
			if fix, ok := bc.Fixes[f.Note]; ok {
				n.Fix, n.Waiting = &fix, fix.Proposal != "" && pending[fix.Proposal]
			}
			v.Items = append(v.Items, n)
			i = len(v.Items) - 1
			at[f.Note] = i
		}
		v.Items[i].Stale = v.Items[i].Stale || f.Severity == "stale"
		v.Items[i].Findings = append(v.Items[i].Findings, upkeepFinding{Severity: string(f.Severity), Ref: f.Ref, Message: f.Message, Deploy: f.Deploy()})
	}
	slices.SortStableFunc(v.Items, func(a, b upkeepNote) int {
		if a.Stale != b.Stale {
			if a.Stale {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Path, b.Path)
	})
	return v, nil
}

func (s *Server) brainUpkeep(w http.ResponseWriter, r *http.Request) {
	v, err := s.upkeep()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, v)
}

// checkBrain checks the brain now, as the user asked.
func (s *Server) checkBrain(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	if _, err := s.Strange.CheckBrain(ctx); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	s.brainUpkeep(w, r)
}

// fixNote has an agent fix one note now, as the user asked, whatever the fixes left today.
func (s *Server) fixNote(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path string `json:"path"`
	}
	if err := read(r, &in); err != nil || in.Path == "" {
		fail(w, http.StatusBadRequest, errors.New("say which note in path"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Minute)
	defer cancel()
	p, _, err := s.Strange.FixBrain(ctx, 1, in.Path)
	switch {
	case errors.Is(err, strange.ErrNothingToFix):
		fail(w, http.StatusNotFound, errors.New("the last check found nothing wrong with that note"))
		return
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	v, _ := s.upkeep()
	out := map[string]any{"upkeep": v}
	if p.ID != "" {
		out["proposal"] = p.ID
	}
	for _, n := range v.Items {
		if n.Path == in.Path && n.Fix != nil {
			out["fix"] = n.Fix
		}
	}
	reply(w, http.StatusOK, out)
}
