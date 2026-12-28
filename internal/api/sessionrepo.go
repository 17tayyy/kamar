package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
)

// SessionRepo is what kamar knows of the repository a Claude Code session of the user's opens in: its name, the
// command that readies a new worktree of it, its gates, and its secrets, which only the user's computers get; and, for
// any repository, how many notes each message of the user brings.
type SessionRepo struct {
	Version string            `json:"version"`
	Repo    string            `json:"repo"`
	Setup   string            `json:"setup,omitempty"`
	Gates   []string          `json:"gates"`
	Secrets map[string]string `json:"secrets,omitempty"`
	// Hosted are the names of those with hosts, which a task's agent is not to get this way.
	Hosted []string `json:"hosted,omitempty"`
	// PromptNotes is how many notes each message of the user brings to the session, from what score and how close to
	// the best one, as kamar.yaml says.
	PromptNotes config.PromptNotes `json:"prompt_notes"`
}

// sessionRepo answers for the repository whose git remote a session's folder has, when it is one of kamar's; an
// empty repo when it is not. Its secrets go only to a device that runs as one of the user's computers, never to a
// phone or a browser.
func (s *Server) sessionRepo(w http.ResponseWriter, r *http.Request) {
	d := r.Context().Value(deviceKey{}).(store.Device)
	_ = s.Store.TouchMachine(d.ID)
	notes := s.Config.Get().PromptNotes
	gr, ok := github.ParseRemote(strings.TrimSpace(r.URL.Query().Get("remote")))
	if !ok || s.Tools == nil {
		reply(w, http.StatusOK, SessionRepo{Version: s.Version, Gates: []string{}, PromptNotes: notes})
		return
	}
	rp, err := s.Tools.Configured(r.Context(), gr.String())
	if err != nil {
		reply(w, http.StatusOK, SessionRepo{Version: s.Version, Gates: []string{}, PromptNotes: notes})
		return
	}
	out := SessionRepo{Version: s.Version, Repo: gr.String(), Setup: rp.Setup, Gates: rp.Gates, PromptNotes: notes}
	if out.Gates == nil {
		out.Gates = []string{}
	}
	machine, err := s.isMachine(d)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if machine {
		out.Secrets = s.secretsFor(rp.Source)
		for _, u := range s.Config.Get().SecretUses(rp.Source) {
			out.Hosted = append(out.Hosted, u.Name)
		}
	}
	reply(w, http.StatusOK, out)
}

// isMachine says whether a device is kamar on one of the user's computers, connected with kamar worker connect.
func (s *Server) isMachine(d store.Device) (bool, error) {
	ms, err := s.Store.Machines()
	if err != nil {
		return false, errors.Join(errors.New("listing the computers"), err)
	}
	for _, m := range ms {
		if m.Device == d.ID {
			return true, nil
		}
	}
	return false, nil
}
