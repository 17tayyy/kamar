package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
)

// Proposals: what kamar proposes to the user and waits for their yes, such as the notes a task learned or the fix of
// a note that no longer holds.

type proposalView struct {
	ID           string       `json:"id"`
	Conversation string       `json:"conversation"`
	Task         string       `json:"task,omitempty"`
	Why          string       `json:"why"`
	State        string       `json:"state"`
	ReplacedBy   string       `json:"replaced_by,omitempty"`
	Items        []store.Item `json:"items"`
	Created      time.Time    `json:"created"`
	Decided      *time.Time   `json:"decided,omitempty"`
}

func proposalOf(p store.Proposal) proposalView {
	v := proposalView{ID: p.ID, Conversation: p.Conversation, Task: p.Task, Why: p.Why, State: string(p.State), ReplacedBy: p.ReplacedBy,
		Items: p.Items, Created: p.Created}
	if v.Items == nil {
		v.Items = []store.Item{}
	}
	if !p.Decided.IsZero() {
		v.Decided = &p.Decided
	}
	return v
}

// waitsForUser says whether a proposal that waits does so for the user, rather than for the reviewer of the notes.
func (s *Server) waitsForUser(p store.Proposal) bool { return strange.WaitsForUser(s.config(), p) }

// forUser is a proposal that waits for the user with what is theirs to decide.
func (s *Server) forUser(p store.Proposal) store.Proposal { return strange.ForUser(s.config(), p) }

func (s *Server) config() config.Config {
	if s.Config == nil {
		return config.Config{}
	}
	return s.Config.Get()
}

// proposals are the latest that wait for the user, or, with all, every one, those decided and those of the brain that
// wait for the reviewer of the notes among them.
func (s *Server) proposals(w http.ResponseWriter, r *http.Request) {
	all := r.URL.Query().Get("all") != ""
	limit := 100
	if !all {
		limit = 100000
	}
	ps, err := s.Store.Proposals("", !all, limit)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	out := []proposalView{}
	for _, p := range ps {
		if all {
			out = append(out, proposalOf(p))
		} else if s.waitsForUser(p) && len(out) < 100 {
			out = append(out, proposalOf(s.forUser(p)))
		}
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
