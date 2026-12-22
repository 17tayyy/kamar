package api

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/secretproxy"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/vault"
)

// The secrets the user gives kamar's agents: kept sealed in the vault, by repository, listed by name and never
// shown again, and handed to the runs on that repository in their environment.

// runSecrets are a repository's secrets for a run on it: those it gets as they are, and those with hosts.
func (s *Server) runSecrets(source string) (map[string]string, []secretproxy.Secret) {
	all := s.secretsFor(source)
	if s.Config == nil {
		return all, nil
	}
	return secretproxy.Split(all, s.Config.Get().SecretUses(source))
}

// secretsFor is all of a repository's secrets, name to value.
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

// secretsHaveHosts says whether any secret of a repository has hosts, also one that has no value yet.
func (s *Server) secretsHaveHosts(w http.ResponseWriter, r *http.Request) {
	reply(w, http.StatusOK, map[string]bool{"hosts": s.HasHosts(r.URL.Query().Get("repo"))})
}

// setSecret keeps a secret of a repository, or forgets it.
func (s *Server) setSecret(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Repo   string `json:"repo"`
		Name   string `json:"name"`
		Value  string `json:"value"`
		Delete bool   `json:"delete"`
		// Hosts and Header are where it goes; they change only when Hosts comes, and with none it goes anywhere.
		Hosts  *[]string `json:"hosts"`
		Header string    `json:"header"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if in.Hosts != nil && !in.Delete {
		status, err := s.SetSecretHosts(in.Repo, in.Name, in.Value, *in.Hosts, in.Header)
		if err != nil {
			fail(w, status, err)
			return
		}
		reply(w, http.StatusOK, map[string]any{"name": strings.TrimSpace(in.Name), "hosts": nonEmpty(*in.Hosts)})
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
	if err == nil && remove && s.Config != nil && s.sendsTo(source, name) {
		err = s.sendSecretTo(source, name, nil, "")
	}
	if err != nil {
		return "", http.StatusBadRequest, err
	}
	s.Hub.Publish(Event{Type: "changed"})
	return name, http.StatusOK, nil
}

// SetSecretHosts keeps in kamar.yaml the hosts and the header a secret of a repository goes in, none for one that goes
// anywhere, and its value too, unless it is empty and the secret is there already. It says the HTTP status of what went
// wrong.
func (s *Server) SetSecretHosts(repo, name, value string, hosts []string, header string) (int, error) {
	if s.Vault == nil || s.Config == nil {
		return http.StatusServiceUnavailable, errors.New("this kamar keeps no secrets")
	}
	source, ok := s.repoSource(repo)
	if !ok {
		return http.StatusNotFound, errors.New("kamar does not follow that repository")
	}
	name, value = strings.TrimSpace(name), strings.TrimSpace(value)
	if !vault.Name.MatchString(name) {
		return http.StatusBadRequest, fmt.Errorf("%q is not a name for a secret: capitals, digits and underscores, as an environment variable", name)
	}
	if value == "" {
		list, err := s.Vault.List(source)
		if err != nil {
			return http.StatusInternalServerError, err
		}
		if !slices.ContainsFunc(list, func(v vault.Secret) bool { return v.Name == name }) {
			return http.StatusNotFound, fmt.Errorf("the repository has no secret %s", name)
		}
	}
	// The hosts go first, so that no run gets a new value as it is meanwhile.
	if err := s.sendSecretTo(source, name, nonEmpty(hosts), header); err != nil {
		return http.StatusBadRequest, err
	}
	if value != "" {
		if err := s.Vault.Set(source, name, value); err != nil {
			return http.StatusBadRequest, err
		}
	}
	s.Hub.Publish(Event{Type: "changed"})
	return http.StatusOK, nil
}

func (s *Server) sendsTo(source, name string) bool {
	return slices.ContainsFunc(s.Config.Get().SecretUses(source), func(u secretproxy.Use) bool { return u.Name == name })
}

func (s *Server) sendSecretTo(source, name string, hosts []string, header string) error {
	return s.Config.Update(func(c *config.Config) error {
		i := slices.IndexFunc(c.Repos, func(r config.Repo) bool { return r.Source == source })
		if i < 0 {
			return errors.New("add the repository to kamar first: the hosts of its secrets are kept with it")
		}
		uses := slices.DeleteFunc(slices.Clone(c.Repos[i].Secrets), func(u secretproxy.Use) bool { return u.Name == name })
		if len(hosts) > 0 {
			uses = append(uses, secretproxy.Use{Name: name, Hosts: hosts, Header: strings.TrimSpace(header)})
		}
		c.Repos[i].Secrets = uses
		return nil
	})
}

// forgetHosted forgets the secrets of a repository that have hosts, and gives what keeps them again.
func (s *Server) forgetHosted(source string) (back func(), err error) {
	if s.Vault == nil || s.Config == nil {
		return func() {}, nil
	}
	_, hosted := s.runSecrets(source)
	for _, h := range hosted {
		if err := s.Vault.Delete(source, h.Name); err != nil {
			return nil, fmt.Errorf("forgetting its secret %s: %w", h.Name, err)
		}
	}
	return func() {
		for _, h := range hosted {
			if err := s.Vault.Set(source, h.Name, h.Value); err != nil {
				log.Printf("keeping the secret %s of %s again: %v", h.Name, source, err)
			}
		}
	}, nil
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
	if s.Config != nil {
		for _, u := range s.Config.Get().SecretUses(source) {
			for i := range list {
				if list[i].Name == u.Name {
					list[i].Hosts, list[i].Header = u.Hosts, u.Header
				}
			}
		}
	}
	return list, http.StatusOK, nil
}

// HasHosts says whether kamar.yaml gives hosts to any secret of a repository, whether or not the vault has its value.
func (s *Server) HasHosts(repo string) bool {
	source, ok := s.repoSource(repo)
	return ok && s.Config != nil && len(s.Config.Get().SecretUses(source)) > 0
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
	note := store.SecretStored + name + ". It is in your environment as $" + name + ": use it through the variable and never print it. Go on with the task."
	if err := s.Store.Answer(t.ID, note); err != nil && !errors.Is(err, store.ErrNotFound) {
		return t, http.StatusConflict, err
	}
	s.Hub.Publish(Event{Type: "changed"})
	return t, http.StatusOK, nil
}
