package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
)

// librarianView is the librarian: whether it runs, when next, whether it is at work now, and its runs of the last two
// weeks, newest first.
type librarianView struct {
	On      bool                   `json:"on"`
	At      string                 `json:"at"`
	Next    *time.Time             `json:"next,omitempty"`
	Working bool                   `json:"working"`
	Runs    []strange.LibrarianRun `json:"runs"`
}

func (s *Server) librarianNow() librarianView {
	cfg := s.Config.Get()
	v := librarianView{On: !cfg.Brain.Off && !cfg.Librarian.Off, At: cfg.Librarian.Time(), Working: s.shelving.Load(),
		Runs: strange.LibrarianRuns(s.Store, time.Now().Add(-14*24*time.Hour))}
	if next := s.Strange.LibrarianNext(); !next.IsZero() {
		v.Next = &next
	}
	if v.Runs == nil {
		v.Runs = []strange.LibrarianRun{}
	}
	return v
}

func (s *Server) librarian(w http.ResponseWriter, r *http.Request) {
	reply(w, http.StatusOK, s.librarianNow())
}

// runLibrarian has the librarian go through the brain now, as the user asked, and answers once it started.
func (s *Server) runLibrarian(w http.ResponseWriter, r *http.Request) {
	if !s.shelving.CompareAndSwap(false, true) {
		fail(w, http.StatusConflict, strange.ErrLibrarianBusy)
		return
	}
	base := s.ctx
	if base == nil {
		base = context.Background()
	}
	s.Hub.Publish(Event{Type: "changed"})
	go func() {
		defer s.shelving.Store(false)
		ctx, cancel := context.WithTimeout(base, time.Hour)
		defer cancel()
		if _, err := s.Strange.Librarian(ctx, store.ByHand); err != nil && !errors.Is(err, strange.ErrLibrarianBusy) {
			log.Printf("the librarian: %v", err)
		}
		s.Hub.Publish(Event{Type: "changed"})
	}()
	reply(w, http.StatusAccepted, s.librarianNow())
}

// undoLibrarian undoes what the librarian wrote in one of its runs, by when it ran.
func (s *Server) undoLibrarian(w http.ResponseWriter, r *http.Request) {
	var in struct {
		At time.Time `json:"at"`
	}
	if err := read(r, &in); err != nil || in.At.IsZero() {
		fail(w, http.StatusBadRequest, errors.New("say which run of the librarian in at"))
		return
	}
	_, err := s.Strange.UndoLibrarian(in.At, writer(r))
	switch {
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, err)
		return
	case err != nil:
		refused(w, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, s.librarianNow())
}
