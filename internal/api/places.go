package api

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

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
		v := placeOf(p)
		for _, source := range p.Repos {
			v.Names = append(v.Names, repoName(r.Context(), source))
		}
		out = append(out, v)
	}
	reply(w, http.StatusOK, out)
}

func placeOf(p store.Place) placeView {
	return placeView{Name: p.Name, Repos: p.Repos, Any: p.AnyToo, Stays: p.Stays}
}

// setMachineRepos keeps which repositories' tasks one of the user's computers, or kamar's server, takes: null for every
// one, which for kamar's server leaves out those of any computer unless any says it takes them too. add and drop change
// only those of what it takes then, so that two changes at once are both kept.
func (s *Server) setMachineRepos(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name  string   `json:"name"`
		Repos []string `json:"repos"`
		Any   bool     `json:"any"`
		Add   []string `json:"add"`
		Drop  []string `json:"drop"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := s.knownPlaces(in.Name); err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	var every []string
	if s.Config != nil {
		for _, rp := range s.Config.Get().Repos {
			every = append(every, rp.Source)
		}
	}
	for _, source := range slices.Concat(in.Repos, in.Add) {
		if !slices.Contains(every, source) {
			fail(w, http.StatusBadRequest, fmt.Errorf("%s is not one of kamar's repositories", source))
			return
		}
	}
	s.placesMu.Lock()
	defer s.placesMu.Unlock()
	if len(in.Add)+len(in.Drop) > 0 {
		places, err := s.Store.Places(time.Now())
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		has := []string{}
		if i := slices.IndexFunc(places, func(p store.Place) bool { return p.Name == in.Name }); i >= 0 && places[i].Repos != nil {
			has = slices.Clone(places[i].Repos)
		} else if i >= 0 && places[i].AnyToo {
			has = every
		}
		in.Repos = []string{}
		for _, source := range every {
			if (slices.Contains(has, source) || slices.Contains(in.Add, source)) && !slices.Contains(in.Drop, source) {
				in.Repos = append(in.Repos, source)
			}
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

// setMachineOrder keeps the order in which the computers take the tasks of any computer, kamar's server among them: that
// of names, or the one there is then with move so many places further, back when by is negative, so that two moves at
// once are both kept.
func (s *Server) setMachineOrder(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Names []string `json:"names"`
		Move  string   `json:"move"`
		By    int      `json:"by"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if len(in.Names) == 0 && in.Move == "" {
		fail(w, http.StatusBadRequest, errors.New("say the computers in names, the first to take a task first"))
		return
	}
	known := in.Names
	if in.Move != "" {
		known = []string{in.Move}
	}
	if err := s.knownPlaces(known...); err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	s.placesMu.Lock()
	defer s.placesMu.Unlock()
	if in.Move != "" {
		places, err := s.Store.Places(time.Now())
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		in.Names = nil
		for _, p := range places {
			in.Names = append(in.Names, p.Name)
		}
		if from := slices.Index(in.Names, in.Move); from >= 0 {
			to := min(max(from+in.By, 0), len(in.Names)-1)
			in.Names = slices.Insert(slices.Delete(in.Names, from, from+1), to, in.Move)
		}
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
