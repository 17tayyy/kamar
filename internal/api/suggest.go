package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/repos"
)

// An agent reads a repository kamar follows and proposes how to ready its worktrees and what its changes must pass,
// for the user to accept, adjust or dismiss: when the repository is added, when the user asks, and once for each
// repository that has neither.

// suggestion is what the agent proposed for a repository, and where it stands.
type suggestion = repos.Suggestion

func (s *Server) suggestionOf(source string) (suggestion, bool) {
	return repos.SuggestionOf(s.Store, source)
}

func (s *Server) setSuggestion(source string, sg suggestion) {
	if err := repos.SetSuggestion(s.Store, source, sg); err != nil {
		log.Printf("keeping the suggestion for %s: %v", source, err)
	}
	s.Hub.Publish(Event{Type: "changed"})
}

// detect has the agent read a repository and keeps what it proposes; one at a time for each repository.
func (s *Server) detect(ctx context.Context, rp config.Repo) {
	if s.claimDetect(rp.Source) {
		s.readClaimed(ctx, rp)
	}
}

// claimDetect says a repository is being read from now on, unless it is already or no agent can.
func (s *Server) claimDetect(source string) bool {
	if s.Detector == nil {
		return false
	}
	s.mu.Lock()
	if s.detecting == nil {
		s.detecting = map[string]bool{}
	}
	if s.detecting[source] {
		s.mu.Unlock()
		return false
	}
	s.detecting[source] = true
	s.mu.Unlock()
	s.setSuggestion(source, suggestion{State: "detecting", At: time.Now().UTC()})
	return true
}

func (s *Server) readClaimed(ctx context.Context, rp config.Repo) {
	defer func() {
		s.mu.Lock()
		delete(s.detecting, rp.Source)
		s.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	got, err := s.Detector(ctx, rp.Source, rp.Base)
	if err != nil {
		sg := suggestion{State: "failed", Error: err.Error(), At: time.Now().UTC()}
		if why := agent.Unavailable(err); why != nil {
			sg.Error, sg.Blocked = why.Error(), true
		}
		s.setSuggestion(rp.Source, sg)
		return
	}
	s.setSuggestion(rp.Source, suggestion{State: "ready", Setup: got.Setup, Gates: got.Gates, Verify: got.Verify, Notes: got.Notes, At: time.Now().UTC()})
}

// DetectLater has the agent read a repository and propose for it, without waiting for it.
func (s *Server) DetectLater(rp config.Repo) { s.detectLater(rp) }

func (s *Server) detectLater(rp config.Repo) {
	base := s.ctx
	if base == nil {
		base = context.Background()
	}
	// It is said to be read before this answers, for who asked to see it at once.
	if s.claimDetect(rp.Source) {
		go s.readClaimed(base, rp)
	}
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
		// One left reading when kamar stopped is read again, and so is one Claude Code could not read, missing or
		// signed out, as the user may have fixed it since.
		sg, ok := s.suggestionOf(rp.Source)
		if ok && sg.State != "detecting" && !(sg.State == "failed" && sg.Blocked) || !ok && (rp.Setup != "" || len(rp.Gates) > 0) {
			continue
		}
		for s.OwnHeld() != "" {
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
	sg, err := repos.Decide(s.Config, s.Store, repos.Decision{Source: in.Source, Action: in.Action, Setup: in.Setup, Gates: in.Gates, Verify: in.Verify})
	switch {
	case errors.Is(err, repos.ErrNoSuggestion):
		reply(w, http.StatusNotFound, map[string]any{"error": err.Error(), "code": "no_proposal"})
		return
	case err != nil:
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"state": sg.State})
}

// suggestionLine is a proposal ready for the user, with the repository it is for.
type suggestionLine struct {
	suggestion
	Source string `json:"source"`
	Repo   string `json:"repo"`
}

// suggestions are the proposals waiting for the user, those being read, and those Claude Code could not read for
// lack of an install or a sign-in.
func (s *Server) suggestions(w http.ResponseWriter, r *http.Request) {
	out := []suggestionLine{}
	if s.Config != nil {
		for _, rp := range s.Config.Get().Repos {
			if sg, ok := s.suggestionOf(rp.Source); ok && (sg.Waits() || sg.State == "detecting") {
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
