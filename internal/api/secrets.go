package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/vault"
)

// The secrets the user gives kamar's agents: kept sealed in the vault, by repository, listed by name and never
// shown again, and handed to the runs on that repository in their environment.

// secretsFor is a repository's secrets for a run on it.
func (s *Server) secretsFor(source string) map[string]string {
	if s.Vault == nil || source == "" {
		return nil
	}
	env, err := s.Vault.Env(source)
	if err != nil {
		log.Printf("opening the secrets of %s: %v", source, err)
		return nil
	}
	return env
}

func (s *Server) repoSource(ref string) (string, bool) {
	if rp, ok := s.repoNamed(ref); ok {
		return rp.Source, true
	}
	if s.Tools != nil {
		if rp, err := s.Tools.Configured(context.Background(), ref); err == nil {
			return rp.Source, true
		}
	}
	return "", false
}

// listSecrets names a repository's secrets, without their values.
func (s *Server) listSecrets(w http.ResponseWriter, r *http.Request) {
	if s.Vault == nil {
		reply(w, http.StatusOK, []vault.Secret{})
		return
	}
	source, ok := s.repoSource(r.URL.Query().Get("repo"))
	if !ok {
		fail(w, http.StatusNotFound, errors.New("kamar does not follow that repository"))
		return
	}
	list, err := s.Vault.List(source)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, list)
}

// setSecret keeps a secret of a repository, or forgets it.
func (s *Server) setSecret(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Repo   string `json:"repo"`
		Name   string `json:"name"`
		Value  string `json:"value"`
		Delete bool   `json:"delete"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if s.Vault == nil {
		fail(w, http.StatusServiceUnavailable, errors.New("this kamar keeps no secrets"))
		return
	}
	source, ok := s.repoSource(in.Repo)
	if !ok {
		fail(w, http.StatusNotFound, errors.New("kamar does not follow that repository"))
		return
	}
	name := strings.TrimSpace(in.Name)
	var err error
	if in.Delete {
		err = s.Vault.Delete(source, name)
	} else {
		err = s.Vault.Set(source, name, strings.TrimSpace(in.Value))
	}
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"name": name})
}

// giveTaskSecret keeps the secret a task's agent asked for and has it go on, with the secret in its environment.
func (s *Server) giveTaskSecret(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	t, err := s.Store.Get(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	if s.Vault == nil {
		fail(w, http.StatusServiceUnavailable, errors.New("this kamar keeps no secrets"))
		return
	}
	name := strings.TrimSpace(in.Name)
	if err := s.Vault.Set(t.Source, name, strings.TrimSpace(in.Value)); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	note := "Kamar: the user stored the secret " + name + ". It is in your environment as $" + name + ": use it through the variable and never print it. Go on with the task."
	if err := s.Store.Answer(t.ID, note); err != nil && !errors.Is(err, store.ErrNotFound) {
		fail(w, http.StatusConflict, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"id": t.ID, "state": store.Queued})
}

// giveSessionSecret keeps the secret a session's agent asked for and tells it, which has it in its environment from
// that turn on.
func (s *Server) giveSessionSecret(w http.ResponseWriter, r *http.Request) {
	c, ok := s.sessionOf(w, r)
	if !ok {
		return
	}
	var in struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if s.Vault == nil {
		fail(w, http.StatusServiceUnavailable, errors.New("this kamar keeps no secrets"))
		return
	}
	name := strings.TrimSpace(in.Name)
	if err := s.Vault.Set(c.Source, name, strings.TrimSpace(in.Value)); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if _, err := s.sayToSession(c, "I stored the secret "+name+" in kamar: it is in your environment as $"+name+". Use it through the variable, without printing it, and go on."); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusAccepted, map[string]any{"name": name})
}
