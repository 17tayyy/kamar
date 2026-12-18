package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/busy"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

// A release has a page of its own: what it changes as a whole, in notes kamar writes the first time the user opens
// it, and the pull requests it carries.

type releasePullView struct {
	Number  int    `json:"number"`
	Title   string `json:"title"`
	Author  string `json:"author"`
	Summary string `json:"summary,omitempty"`
	Task    string `json:"task,omitempty"`
}

type releaseCommit struct {
	SHA     string `json:"sha"`
	Subject string `json:"subject"`
	Author  string `json:"author"`
}

type releasePage struct {
	Commits  []releaseCommit       `json:"commits,omitempty"`
	Repo     string                `json:"repo"`
	Name     string                `json:"name"`
	SHA      string                `json:"sha"`
	At       time.Time             `json:"at"`
	Previous string                `json:"previous,omitempty"`
	Pulls    []releasePullView     `json:"pulls"`
	Notes    *factory.ReleaseNotes `json:"notes,omitempty"`
	Writing  bool                  `json:"writing"`
	Language string                `json:"language,omitempty"`
}

// writing are the releases whose notes kamar is writing now, by repo and name.
type writing struct {
	mu  sync.Mutex
	now map[string]bool
}

func (w *writing) start(key string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.now == nil {
		w.now = map[string]bool{}
	}
	if w.now[key] {
		return false
	}
	w.now[key] = true
	return true
}

func (w *writing) done(key string) {
	w.mu.Lock()
	delete(w.now, key)
	w.mu.Unlock()
}

func (w *writing) is(key string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.now[key]
}

func (s *Server) releaseOf(repo, name string) (store.Release, string, error) {
	r, err := s.Store.GetRelease(repo, name)
	if err != nil {
		return r, "", err
	}
	all, err := s.Store.Releases(repo, 5000)
	if err != nil {
		return r, "", err
	}
	for k, o := range all {
		if o.Name == r.Name {
			return r, watch.Previous(all[k+1:], repo), nil
		}
	}
	return r, "", nil
}

func (s *Server) release(w http.ResponseWriter, r *http.Request) {
	repo := r.PathValue("owner") + "/" + r.PathValue("name")
	rel, previous, err := s.releaseOf(repo, r.PathValue("tag"))
	if errors.Is(err, store.ErrNotFound) {
		fail(w, http.StatusNotFound, err)
		return
	} else if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	page := releasePage{Repo: rel.Repo, Name: rel.Name, SHA: rel.SHA, At: rel.At, Previous: previous, Pulls: []releasePullView{},
		Writing: s.writingNotes.is(rel.Repo + "\x00" + rel.Name)}
	if s.Config != nil {
		page.Language = s.Config.Get().Strange.Language
	}
	for _, n := range rel.Pulls {
		v := releasePullView{Number: n}
		if p, err := s.Store.GetPull(rel.Repo, n); err == nil {
			v.Title, v.Author, v.Task = p.Pull.Title, p.Pull.Author, p.TaskID
			var b factory.Brief
			if json.Unmarshal(p.Brief, &b) == nil {
				v.Summary = b.Summary
			}
		}
		page.Pulls = append(page.Pulls, v)
	}
	if len(rel.Pulls) == 0 {
		dir, tags := s.cloneOf(r.Context(), rel.Repo)
		for _, c := range watch.ReleaseInput(r.Context(), s.Store, dir, tags, rel, previous).Commits {
			page.Commits = append(page.Commits, releaseCommit{SHA: c.SHA, Subject: c.Subject, Author: c.Author})
		}
	}
	if len(rel.Notes) > 0 {
		var n factory.ReleaseNotes
		if json.Unmarshal(rel.Notes, &n) == nil {
			page.Notes = &n
		}
	}
	reply(w, http.StatusOK, page)
}

// cloneOf is kamar's clone of one of its repositories, by the name the apps give it, or empty when it has none, and
// the pattern of the tags of its releases.
func (s *Server) cloneOf(ctx context.Context, name string) (dir, tags string) {
	if s.Config == nil || s.Data == "" {
		return "", ""
	}
	for _, rp := range s.Config.Get().Repos {
		if strings.EqualFold(repoName(ctx, rp.Source), name) {
			return repo.CloneDir(s.Data, rp.Source), rp.Release.TagPattern()
		}
	}
	return "", ""
}

// writeNotes has kamar write the notes of a release, away from the request, which the page hears of once they are
// kept; it writes them again when asked to.
func (s *Server) writeNotes(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Repo  string `json:"repo"`
		Name  string `json:"name"`
		Again bool   `json:"again"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if s.Notes == nil {
		fail(w, http.StatusNotImplemented, errors.New("this kamar cannot write the notes of a release"))
		return
	}
	rel, previous, err := s.releaseOf(in.Repo, in.Name)
	if errors.Is(err, store.ErrNotFound) {
		fail(w, http.StatusNotFound, err)
		return
	} else if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if len(rel.Notes) > 0 && !in.Again {
		reply(w, http.StatusOK, map[string]any{"writing": false})
		return
	}
	key := rel.Repo + "\x00" + rel.Name
	if !s.writingNotes.start(key) {
		reply(w, http.StatusOK, map[string]any{"writing": true})
		return
	}
	dir, tags := s.cloneOf(r.Context(), rel.Repo)
	input := watch.ReleaseInput(context.WithoutCancel(r.Context()), s.Store, dir, tags, rel, previous)
	if len(input.Pulls) == 0 && len(input.Commits) == 0 {
		s.writingNotes.done(key)
		fail(w, http.StatusConflict, errors.New("kamar knows neither pull requests nor commits of this release"))
		return
	}
	base := s.ctx
	if base == nil {
		base = context.Background()
	}
	done := s.Work.Start(busy.Notes)
	go func() {
		defer done()
		defer s.writingNotes.done(key)
		ctx, cancel := context.WithTimeout(base, 10*time.Minute)
		defer cancel()
		notes, err := s.Notes(ctx, input)
		if err != nil {
			notes = factory.ReleaseNotes{Error: err.Error(), Written: time.Now().UTC()}
		}
		if data, err := json.Marshal(notes); err == nil {
			_ = s.Store.SetReleaseNotes(rel.Repo, rel.Name, data)
		}
		s.Hub.Publish(Event{Type: "changed"})
	}()
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"writing": true})
}
