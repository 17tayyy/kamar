package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/17tayyy/kamar/internal/store"
)

// Proposals: what kamar proposes to the user and waits for their yes, such as the notes a task learned or the fix of
// a note that no longer holds.

type proposalView struct {
	ID           string       `json:"id"`
	Conversation string       `json:"conversation"`
	Why          string       `json:"why"`
	State        string       `json:"state"`
	ReplacedBy   string       `json:"replaced_by,omitempty"`
	Items        []store.Item `json:"items"`
	Created      time.Time    `json:"created"`
	Decided      *time.Time   `json:"decided,omitempty"`
}

func proposalOf(p store.Proposal) proposalView {
	v := proposalView{ID: p.ID, Conversation: p.Conversation, Why: p.Why, State: string(p.State), ReplacedBy: p.ReplacedBy,
		Items: p.Items, Created: p.Created}
	if v.Items == nil {
		v.Items = []store.Item{}
	}
	if !p.Decided.IsZero() {
		v.Decided = &p.Decided
	}
	return v
}

func (s *Server) proposals(w http.ResponseWriter, r *http.Request) {
	ps, err := s.Store.Proposals("", r.URL.Query().Get("all") == "", 100)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	out := []proposalView{}
	for _, p := range ps {
		out = append(out, proposalOf(p))
	}
	reply(w, http.StatusOK, out)
}

func (s *Server) proposal(w http.ResponseWriter, r *http.Request) {
	p, err := s.Store.GetProposal(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	reply(w, http.StatusOK, proposalOf(p))
}

func (s *Server) decide(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Keep  []int `json:"keep"`
		Start bool  `json:"start"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	ctx := store.WithStopper(r.Context(), store.Stop{By: store.StopByUser, Name: writer(r)})
	p, err := s.Strange.Decide(ctx, r.PathValue("id"), in.Keep, in.Start)
	switch {
	case errors.Is(err, store.ErrDecided):
		fail(w, http.StatusConflict, err)
	case err != nil:
		fail(w, http.StatusBadRequest, err)
	default:
		s.Hub.Publish(Event{Type: "changed"})
		reply(w, http.StatusOK, proposalOf(p))
	}
}
