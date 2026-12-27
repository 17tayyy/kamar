package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/17tayyy/kamar/internal/busy"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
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
	// Report is the task whose report proposes its issues, and ReportOf what that task was asked for.
	Report   string `json:"report,omitempty"`
	ReportOf string `json:"report_of,omitempty"`
}

// shown is a proposal as its own page shows it, with the report it comes from.
func (s *Server) shown(p store.Proposal) proposalView {
	v := proposalOf(p)
	for _, it := range p.Items {
		if it.Kind != store.ItemIssue || it.Target == "" {
			continue
		}
		if t, err := s.Store.Glance(it.Target); err == nil {
			v.Report, v.ReportOf = t.ID, firstLine(t.Text, 120)
		}
		break
	}
	return v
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

// waitsForUser says whether a proposal that waits does so for the user, rather than for the reviewer of the notes.
func (s *Server) waitsForUser(p store.Proposal) bool {
	var c config.Config
	if s.Config != nil {
		c = s.Config.Get()
	}
	return strange.WaitsForUser(c, p)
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
		if all || s.waitsForUser(p) && len(out) < 100 {
			out = append(out, proposalOf(p))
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
	reply(w, http.StatusOK, s.shown(p))
}

// createIssues creates the issues of a decided proposal that wait for it. With soon it gives the proposal as it is and
// creates them apart from the request: nothing shown over it holds until the last one is there.
func (s *Server) createIssues(ctx context.Context, p store.Proposal, soon bool) (store.Proposal, error) {
	if !soon {
		return s.Strange.CreateIssues(context.WithoutCancel(ctx), p)
	}
	done := s.Work.Start(busy.Publish)
	s.turns.Add(1)
	go func() {
		defer s.turns.Done()
		defer done()
		if _, err := s.Strange.CreateIssues(s.ctx, p); err != nil {
			log.Printf("proposal %s: creating its issues: %v", p.ID, err)
		}
		s.Hub.Publish(Event{Type: "changed"})
	}()
	return p, nil
}

// retryProposal creates again the issues of a proposal that were not created.
func (s *Server) retryProposal(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items []int `json:"items"`
		Soon  bool  `json:"soon"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	p, err := s.Strange.WaitAgain(r.PathValue("id"), in.Items)
	if err == nil {
		p, err = s.createIssues(r.Context(), p, in.Soon)
	}
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, s.shown(p))
}

func (s *Server) decide(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Keep  []int `json:"keep"`
		Start bool  `json:"start"`
		Soon  bool  `json:"soon"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	ctx := store.WithStopper(r.Context(), store.Stop{By: store.StopByUser, Name: writer(r)})
	p, err := s.Strange.Settle(ctx, r.PathValue("id"), in.Keep, in.Start)
	if err == nil {
		p, err = s.createIssues(ctx, p, in.Soon)
	}
	switch {
	case errors.Is(err, store.ErrDecided):
		fail(w, http.StatusConflict, err)
	case err != nil:
		fail(w, http.StatusBadRequest, err)
	default:
		s.Hub.Publish(Event{Type: "changed"})
		reply(w, http.StatusOK, s.shown(p))
	}
}
