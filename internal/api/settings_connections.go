package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/settings"
	"github.com/17tayyy/kamar/internal/store"
)

// connectionsView is what kamar works with outside: GitHub, Linear and the error trackers, as it last knew them.
type connectionsView struct {
	sectionView
	GitHub       gitHubView    `json:"github"`
	Linear       sourceView    `json:"linear"`
	Trackers     []trackerView `json:"trackers"`
	TrackerKinds []string      `json:"tracker_kinds"`
}

// gitHubView is whether the user connected GitHub, as whom and on which accounts, and the tokens kamar keeps besides.
type gitHubView struct {
	// Web is where the user opens GitHub.
	Web       string `json:"web"`
	Connected bool   `json:"connected"`
	Login     string `json:"login,omitempty"`
	// Accounts are none until kamar first hears of them.
	Accounts []string `json:"accounts"`
	Problem  string   `json:"problem,omitempty"`
	// Keys are kamar's own token first and then that of each owner, only those there are.
	Keys []ownerKeyView `json:"keys"`
	// Held says its address cannot change, as what kamar goes in with is of the GitHub there.
	Held bool `json:"held"`
}

type ownerKeyView struct {
	// Name is what /api/settings/keys calls it, and Owner whose repositories it is for, empty for kamar's own.
	Name  string `json:"name"`
	Owner string `json:"owner,omitempty"`
	sourceView
}

// trackerView is an error tracker with the guards that read it and what stopped them, all kamar knows of whether it works.
type trackerView struct {
	Name        string `json:"name"`
	Kind        string `json:"kind,omitempty"`
	URL         string `json:"url"`
	SecretName  string `json:"secret_name"`
	Project     string `json:"project,omitempty"`
	Environment string `json:"environment,omitempty"`
	Query       string `json:"query,omitempty"`
	Every       string `json:"every,omitempty"`

	Guards []string      `json:"guards"`
	Alerts []store.Alert `json:"alerts"`
}

func (s *Server) connectionsSection(seen settingsSeen) (connectionsView, error) {
	v := connectionsView{sectionView: seen.section(settings.SectionConnections, "error_trackers"), GitHub: s.gitHubNow(), Linear: seen.sources.Linear,
		TrackerKinds: config.TrackerKinds}
	var err error
	v.Trackers, err = s.trackersNow(seen.config)
	return v, err
}

func (s *Server) gitHubNow() gitHubView {
	v := gitHubView{Web: config.GitHubNow().Web, Keys: []ownerKeyView{}, Held: github.Connected()}
	keys := s.allKeys()
	for _, name := range append([]string{"github"}, ownerKeyNames(keys)...) {
		if now := s.sourceNow(name, keys); now.State != "missing" {
			_, owner, _ := strings.Cut(name, ":")
			v.Keys = append(v.Keys, ownerKeyView{Name: name, Owner: owner, sourceView: now})
		}
	}
	u, ok := github.ReadUser()
	if !ok {
		return v
	}
	v.Connected, v.Login = true, u.Login
	kept, ok, err := s.lastKept(gitHubAccounts, 5*time.Minute, func(ctx context.Context) ([]byte, error) {
		token, err := github.AppToken(ctx)
		if err != nil {
			return nil, err
		}
		accounts, err := github.Accounts(ctx, token)
		if err != nil {
			return nil, err
		}
		return json.Marshal(accounts)
	})
	if ok && err == nil {
		v.Problem = kept.Error
		_ = json.Unmarshal(kept.Value, &v.Accounts)
	}
	return v
}

// gitHubAccounts is where the accounts kamar's app is installed on are kept.
const gitHubAccounts = "github:accounts"

func (s *Server) trackersNow(c config.Config) ([]trackerView, error) {
	out := make([]trackerView, 0, len(c.Errors))
	guards, err := s.Store.Guards()
	if err != nil {
		return out, err
	}
	alerts, err := s.Store.Alerts()
	if err != nil {
		return out, err
	}
	for _, e := range c.Errors {
		v := trackerView{Name: e.Name, Kind: e.Kind, URL: e.URL, SecretName: e.Token, Project: e.Project, Environment: e.Environment, Query: e.Query,
			Every: e.Every, Guards: []string{}, Alerts: []store.Alert{}}
		for _, g := range guards {
			if g.Kind != store.GuardErrors || g.Source != e.Name {
				continue
			}
			v.Guards = append(v.Guards, g.Name)
			for _, a := range alerts {
				if a.Kind == store.AlertGuard && a.Ref == g.ID {
					v.Alerts = append(v.Alerts, a)
				}
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// saveTracker adds an error tracker, or changes or removes the one called was, and leaves the others alone.
func (s *Server) saveTracker(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Was     string `json:"was"`
		Remove  bool   `json:"remove"`
		Tracker struct {
			config.ErrorTracker
			SecretName string `json:"secret_name"`
		} `json:"tracker"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	var err error
	if in.Remove {
		err = settings.RemoveTracker(s.Config, in.Was)
	} else {
		in.Tracker.Token = in.Tracker.SecretName
		err = settings.SaveTracker(s.Config, in.Was, in.Tracker.ErrorTracker)
	}
	if s.refused(w, err) {
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	now, err := s.trackersNow(s.Config.Get())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, now)
}

// refused answers why a change of the settings was not made, if it was not, with the code of its refusal.
func (s *Server) refused(w http.ResponseWriter, err error) bool {
	var refused *settings.Refusal
	switch {
	case err == nil:
		return false
	case errors.As(err, &refused):
		data := refused.Data
		if data["field"] == "token" {
			data = map[string]any{"number": data["number"], "field": trackerSecret}
		}
		reply(w, http.StatusBadRequest, map[string]any{"error": err.Error(), "code": refused.Code, "data": data})
	default:
		fail(w, http.StatusInternalServerError, err)
	}
	return true
}
