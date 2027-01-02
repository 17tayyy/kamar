package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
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
	Task         string       `json:"task,omitempty"`
	Why          string       `json:"why"`
	State        string       `json:"state"`
	ReplacedBy   string       `json:"replaced_by,omitempty"`
	Items        []store.Item `json:"items"`
	Created      time.Time    `json:"created"`
	Decided      *time.Time   `json:"decided,omitempty"`
	// Missed is when an issue of an approved one was last not created, until none is missing: it waits for the user again.
	Missed *time.Time `json:"missed,omitempty"`
	// Report is the task whose report proposes its issues, or that learned what it has, and ReportOf what it was asked for.
	Report   string `json:"report,omitempty"`
	ReportOf string `json:"report_of,omitempty"`
}

// shown is a proposal as its own page shows it, with the report it comes from and without what is not the user's to
// decide, which comes last.
func (s *Server) shown(p store.Proposal) proposalView {
	p.Items = slices.DeleteFunc(slices.Clone(s.forUser(p).Items), func(it store.Item) bool { return it.Outcome == strange.LeftToReviewer })
	v := proposalOf(p)
	from := p.Task
	if i := slices.IndexFunc(p.Items, func(it store.Item) bool { return it.Reported && it.Target != "" }); i >= 0 {
		from = p.Items[i].Target
	}
	if from == "" {
		return v
	}
	if t, err := s.Store.Glance(from); err == nil {
		v.Report, v.ReportOf = t.ID, firstLine(t.Text, 120)
	}
	return v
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
	if !p.Missed.IsZero() {
		v.Missed = &p.Missed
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
	const most = 100
	var ps []store.Proposal
	var err error
	if r.URL.Query().Get("all") != "" {
		ps, err = s.Store.Proposals("", false, most)
	} else {
		ps, err = strange.Waiting(s.Store, s.config())
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	out := []proposalView{}
	for _, p := range ps[:min(len(ps), most)] {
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

// leaveProposal takes a proposal off what waits for the user with its missing issues left uncreated, unless another device
// has kamar create them now.
func (s *Server) leaveProposal(w http.ResponseWriter, r *http.Request) {
	p, err := s.Strange.LeaveIssues(r.Context(), r.PathValue("id"))
	switch {
	case errors.Is(err, store.ErrTrying):
		reply(w, http.StatusConflict, map[string]any{"error": err.Error(), "code": "trying"})
	case errors.Is(err, store.ErrDecided):
		fail(w, http.StatusConflict, err)
	case err != nil:
		fail(w, http.StatusBadRequest, err)
	default:
		s.Hub.Publish(Event{Type: "changed"})
		reply(w, http.StatusOK, s.shown(p))
	}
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
