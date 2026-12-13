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
	list, status, err := s.Secrets(r.URL.Query().Get("repo"))
	if err != nil {
		fail(w, status, err)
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
	name, status, err := s.SetSecret(in.Repo, in.Name, in.Value, in.Delete)
	if err != nil {
		fail(w, status, err)
		return
	}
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
	t, status, err := s.GiveTaskSecret(r.PathValue("id"), in.Name, in.Value)
	if err != nil {
		fail(w, status, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"id": t.ID, "state": store.Queued})
}

// SetSecret keeps a secret of a repository, or forgets it, and says its name, or the HTTP status of what went wrong.
func (s *Server) SetSecret(repo, name, value string, remove bool) (string, int, error) {
	if s.Vault == nil {
		return "", http.StatusServiceUnavailable, errors.New("this kamar keeps no secrets")
	}
	source, ok := s.repoSource(repo)
	if !ok {
		return "", http.StatusNotFound, errors.New("kamar does not follow that repository")
	}
	name = strings.TrimSpace(name)
	var err error
	if remove {
		err = s.Vault.Delete(source, name)
	} else {
		err = s.Vault.Set(source, name, strings.TrimSpace(value))
	}
	if err != nil {
		return "", http.StatusBadRequest, err
	}
	s.Hub.Publish(Event{Type: "changed"})
	return name, http.StatusOK, nil
}

// Secrets names a repository's secrets, without their values.
func (s *Server) Secrets(repo string) ([]vault.Secret, int, error) {
	if s.Vault == nil {
		return []vault.Secret{}, http.StatusOK, nil
	}
	source, ok := s.repoSource(repo)
	if !ok {
		return nil, http.StatusNotFound, errors.New("kamar does not follow that repository")
	}
	list, err := s.Vault.List(source)
	if err != nil {
		return nil, http.StatusInternalServerError, err
	}
	return list, http.StatusOK, nil
}

// GiveTaskSecret keeps the secret a task's agent asked for and has the task go on with it in its environment.
func (s *Server) GiveTaskSecret(id, name, value string) (store.Task, int, error) {
	t, err := s.Store.Get(id)
	if err != nil {
		return t, http.StatusNotFound, err
	}
	if s.Vault == nil {
		return t, http.StatusServiceUnavailable, errors.New("this kamar keeps no secrets")
	}
	name = strings.TrimSpace(name)
	if err := s.Vault.Set(t.Source, name, strings.TrimSpace(value)); err != nil {
		return t, http.StatusBadRequest, err
	}
	note := "Kamar: the user stored the secret " + name + ". It is in your environment as $" + name + ": use it through the variable and never print it. Go on with the task."
	if err := s.Store.Answer(t.ID, note); err != nil && !errors.Is(err, store.ErrNotFound) {
		return t, http.StatusConflict, err
	}
	s.Hub.Publish(Event{Type: "changed"})
	return t, http.StatusOK, nil
}
