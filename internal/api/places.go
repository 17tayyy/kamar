package api

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
)

// placeView is kamar's server, "server", or one of the user's computers as the apps show where tasks may run, in the
// order they take those of any computer: the repositories whose tasks it takes, null for every one, by their sources
// and by the names the apps show, whether it takes the tasks of any computer too, and whether its kamar is too old to go
// on with one another computer worked on.
type placeView struct {
	Name  string   `json:"name"`
	Repos []string `json:"repos"`
	Names []string `json:"names"`
	Any   bool     `json:"any"`
	Stays bool     `json:"stays,omitempty"`
}

func (s *Server) places(w http.ResponseWriter, r *http.Request) {
	places, err := s.Store.Places(time.Now())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	out := []placeView{}
	for _, p := range places {
		v := placeView{Name: p.Name, Repos: p.Repos, Any: p.AnyToo, Stays: p.Stays}
		for _, source := range p.Repos {
			v.Names = append(v.Names, repoName(r.Context(), source))
		}
		out = append(out, v)
	}
	reply(w, http.StatusOK, out)
}

// setMachineRepos keeps which repositories' tasks one of the user's computers, or kamar's server, takes: null for every
// one, which for kamar's server leaves out those of any computer unless any says it takes them too.
func (s *Server) setMachineRepos(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name  string   `json:"name"`
		Repos []string `json:"repos"`
		Any   bool     `json:"any"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := s.knownPlaces(in.Name); err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	for _, source := range in.Repos {
		if s.Config == nil || !slices.ContainsFunc(s.Config.Get().Repos, func(rp config.Repo) bool { return rp.Source == source }) {
			fail(w, http.StatusBadRequest, fmt.Errorf("%s is not one of kamar's repositories", source))
			return
		}
	}
	save := func() error { return s.Store.SetMachineRepos(in.Name, in.Repos) }
	if in.Name == store.ServerMachine && in.Repos == nil && in.Any {
		save = s.Store.SetServerTakesAny
	}
	if err := save(); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	s.places(w, r)
}

// setMachineOrder keeps the order in which the computers take the tasks of any computer, kamar's server among them.
func (s *Server) setMachineOrder(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Names []string `json:"names"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if len(in.Names) == 0 {
		fail(w, http.StatusBadRequest, errors.New("say the computers in names, the first to take a task first"))
		return
	}
	if err := s.knownPlaces(in.Names...); err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	if err := s.Store.SetMachineOrder(in.Names); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	s.places(w, r)
}

// knownPlaces says which of names is neither kamar's server nor a computer that runs tasks, or is there twice.
func (s *Server) knownPlaces(names ...string) error {
	places, err := s.Store.Places(time.Now())
	if err != nil {
		return err
	}
	for i, name := range names {
		if !slices.ContainsFunc(places, func(p store.Place) bool { return p.Name == name }) {
			return fmt.Errorf("no computer that runs tasks is called %q", name)
		}
		if slices.Contains(names[:i], name) {
			return fmt.Errorf("%s is in the order twice", name)
		}
	}
	return nil
}
