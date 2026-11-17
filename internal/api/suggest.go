package api

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/repo"
)

// An agent reads a repository kamar follows and proposes how to ready its worktrees and what its changes must pass,
// for the user to accept, adjust or dismiss: when the repository is added, when the user asks, and once for each
// repository that has neither.

// suggestion is what the agent proposed for a repository, and where it stands.
type suggestion struct {
	State  string              `json:"state"` // detecting, ready, failed, dismissed or applied
	Setup  string              `json:"setup,omitempty"`
	Gates  []factory.SetupGate `json:"gates,omitempty"`
	Verify string              `json:"verify,omitempty"`
	Notes  string              `json:"notes,omitempty"`
	Error  string              `json:"error,omitempty"`
	At     time.Time           `json:"at"`
}

func suggestKey(source string) string { return "suggest:" + source }

func (s *Server) suggestionOf(source string) (suggestion, bool) {
	raw, _, err := s.Store.Flag(suggestKey(source))
	var sg suggestion
	if err != nil || raw == "" || json.Unmarshal([]byte(raw), &sg) != nil {
		return sg, false
	}
	return sg, true
}

func (s *Server) setSuggestion(source string, sg suggestion) {
	raw, _ := json.Marshal(sg)
	if err := s.Store.SetFlag(suggestKey(source), string(raw)); err != nil {
		log.Printf("keeping the suggestion for %s: %v", source, err)
	}
	s.Hub.Publish(Event{Type: "changed"})
}

// detect has the agent read a repository and keeps what it proposes; one at a time for each repository.
func (s *Server) detect(ctx context.Context, rp config.Repo) {
	if s.Detector == nil {
		return
	}
	s.mu.Lock()
	if s.detecting == nil {
		s.detecting = map[string]bool{}
	}
	if s.detecting[rp.Source] {
		s.mu.Unlock()
		return
	}
	s.detecting[rp.Source] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.detecting, rp.Source)
		s.mu.Unlock()
	}()
	s.setSuggestion(rp.Source, suggestion{State: "detecting", At: time.Now().UTC()})
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	got, err := s.Detector(ctx, rp.Source, rp.Base)
	if err != nil {
		s.setSuggestion(rp.Source, suggestion{State: "failed", Error: err.Error(), At: time.Now().UTC()})
		return
	}
	s.setSuggestion(rp.Source, suggestion{State: "ready", Setup: got.Setup, Gates: got.Gates, Verify: got.Verify, Notes: got.Notes, At: time.Now().UTC()})
}

func (s *Server) detectLater(rp config.Repo) {
	base := s.ctx
	if base == nil {
		base = context.Background()
	}
	go s.detect(base, rp)
}

// DetectMissing has the agent propose, one after another, for each repository with no setup and no gates that it
// never proposed for, while the Claude plan has room.
func (s *Server) DetectMissing(ctx context.Context) {
	if s.Detector == nil || s.Config == nil {
		return
	}
	for _, rp := range s.Config.Get().Repos {
		if ctx.Err() != nil {
			return
		}
		// One left reading when kamar stopped is read again.
		sg, ok := s.suggestionOf(rp.Source)
		if ok && sg.State != "detecting" || !ok && (rp.Setup != "" || len(rp.Gates) > 0) {
			continue
		}
		for s.Holding != nil && s.Holding() {
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Minute):
			}
		}
		s.detect(ctx, rp)
	}
}

func (s *Server) repoNamed(source string) (config.Repo, bool) {
	if s.Config == nil {
		return config.Repo{}, false
	}
	i := slices.IndexFunc(s.Config.Get().Repos, func(rp config.Repo) bool { return rp.Source == source })
	if i < 0 {
		return config.Repo{}, false
	}
	return s.Config.Get().Repos[i], true
}

// detectRepo has the agent read a repository again, when the user asks.
func (s *Server) detectRepo(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Source string `json:"source"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	rp, ok := s.repoNamed(in.Source)
	if !ok {
		fail(w, http.StatusNotFound, errors.New("kamar does not follow that repository"))
		return
	}
	if s.Detector == nil {
		fail(w, http.StatusServiceUnavailable, errors.New("this kamar runs no agents"))
		return
	}
	s.detectLater(rp)
	reply(w, http.StatusAccepted, map[string]any{"state": "detecting"})
}

// decideSuggestion applies what the agent proposed, as the user left it, or dismisses it.
func (s *Server) decideSuggestion(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Source string   `json:"source"`
		Action string   `json:"action"`
		Setup  *string  `json:"setup"`
		Gates  []string `json:"gates"`
		Verify *string  `json:"verify"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	sg, ok := s.suggestionOf(in.Source)
	if !ok || sg.State != "ready" {
		fail(w, http.StatusNotFound, errors.New("there is no proposal for that repository"))
		return
	}
	switch in.Action {
	case "dismiss":
		sg.State = "dismissed"
		s.setSuggestion(in.Source, sg)
		reply(w, http.StatusOK, map[string]any{"state": sg.State})
	case "accept":
		setup, verify := sg.Setup, sg.Verify
		if in.Setup != nil {
			setup = strings.TrimSpace(*in.Setup)
		}
		if in.Verify != nil {
			verify = strings.TrimSpace(*in.Verify)
		}
		gates := in.Gates
		if gates == nil {
			for _, g := range sg.Gates {
				gates = append(gates, g.Spec())
			}
		}
		if err := s.Config.Update(func(c *config.Config) error {
			i := slices.IndexFunc(c.Repos, func(rp config.Repo) bool { return rp.Source == in.Source })
			if i < 0 {
				return errors.New("kamar no longer follows that repository")
			}
			c.Repos[i].Setup, c.Repos[i].Verify = setup, verify
			c.Repos[i].Gates = nil
			for _, g := range gates {
				if g = strings.TrimSpace(g); g != "" {
					c.Repos[i].Gates = append(c.Repos[i].Gates, g)
				}
			}
			return nil
		}); err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		sg.State = "applied"
		s.setSuggestion(in.Source, sg)
		reply(w, http.StatusOK, map[string]any{"state": sg.State})
	default:
		fail(w, http.StatusBadRequest, errors.New("accept or dismiss"))
	}
}

// suggestionLine is a proposal ready for the user, with the repository it is for.
type suggestionLine struct {
	suggestion
	Source string `json:"source"`
	Repo   string `json:"repo"`
}

// suggestions are the proposals waiting for the user.
func (s *Server) suggestions(w http.ResponseWriter, r *http.Request) {
	out := []suggestionLine{}
	if s.Config != nil {
		for _, rp := range s.Config.Get().Repos {
			if sg, ok := s.suggestionOf(rp.Source); ok && (sg.State == "ready" || sg.State == "detecting") {
				name := repo.Name(rp.Source)
				if s.Tools != nil {
					name = s.Tools.RepoOf(r.Context(), rp.Source)
				}
				out = append(out, suggestionLine{suggestion: sg, Source: rp.Source, Repo: name})
			}
		}
	}
	reply(w, http.StatusOK, out)
}
