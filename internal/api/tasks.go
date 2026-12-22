package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

// A task's own routes besides the tools: what it changed, and duplicating, editing and removing it.

func (s *Server) taskOf(w http.ResponseWriter, r *http.Request) (store.Task, bool) {
	t, err := s.Store.Get(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return t, false
	}
	return t, true
}

// taskChanges is what a task's branch changed, file by file, and its commits: as its worktree is now while it runs and
// its run says so, or else as its run left them.
func (s *Server) taskChanges(w http.ResponseWriter, r *http.Request) {
	t, ok := s.taskOf(w, r)
	if !ok {
		return
	}
	// While the task runs, what its worktree changes now, as its run last sent it, and how often the tab asks again.
	if t.State == store.Running {
		every := 0
		if s.Config != nil {
			every = int(s.Config.Get().Live.Interval() / time.Second)
		}
		if data, at, err := s.Store.LiveChangesOf(t.ID); err == nil && data != nil && !at.Before(t.Started.Truncate(time.Second)) {
			var now queue.LiveChanges
			if err := json.Unmarshal(data, &now); err == nil {
				if now.Files == nil {
					now.Files = []repo.Touched{}
				}
				if now.Commits == nil {
					now.Commits = []repo.Made{}
				}
				// seen is when its run last looked, and now this server's time, for the page to count from them.
				reply(w, http.StatusOK, map[string]any{"files": now.Files, "commits": now.Commits, "pr": t.PRURL,
					"rounds": []any{}, "live": true, "at": now.At, "seen": at, "now": time.Now().UTC(), "every": every})
				return
			}
		}
		s.changesOf(w, t, every)
		return
	}
	s.changesOf(w, t, 0)
}

// changesOf answers with what a task's branch changed as its report says, and how often to ask again, if at all.
func (s *Server) changesOf(w http.ResponseWriter, t store.Task, every int) {
	var rep struct {
		Log     []repo.Made   `json:"Log"`
		Changes []repo.Change `json:"Changes"`
		Rounds  []struct {
			Number  int
			Changes []repo.Change
		}
	}
	if len(t.Report) > 0 {
		_ = json.Unmarshal(t.Report, &rep)
	}
	if rep.Log == nil {
		rep.Log = []repo.Made{}
	}
	if rep.Changes == nil {
		rep.Changes = []repo.Change{}
	}
	// What each round changed, when there was more than one with changes, for the user to read just the last fix.
	type roundChanges struct {
		Number int           `json:"number"`
		Files  []repo.Change `json:"files"`
	}
	rounds := []roundChanges{}
	for _, rd := range rep.Rounds {
		if len(rd.Changes) > 0 {
			rounds = append(rounds, roundChanges{rd.Number, rd.Changes})
		}
	}
	if len(rounds) < 2 {
		rounds = []roundChanges{}
	}
	fold, closed := s.diffView()
	reply(w, http.StatusOK, map[string]any{"files": rep.Changes, "commits": rep.Log, "pr": t.PRURL, "rounds": rounds, "every": every, "fold_lines": fold, "generated": closed})
}

// duplicateTask makes a new task asking the same on the same repository, in the backlog or started at once: where the
// task runs next, or on any computer when that one no longer takes the repository, unless On, for one started, says
// another.
func (s *Server) duplicateTask(w http.ResponseWriter, r *http.Request) {
	t, ok := s.taskOf(w, r)
	if !ok {
		return
	}
	var in struct {
		Start bool   `json:"start"`
		On    string `json:"on"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	n := store.Task{Issue: t.Issue, Source: t.Source, Base: t.Base, Text: t.Text, Gates: t.Gates, WantsPR: t.WantsPR, State: store.Backlog,
		Machine: s.Store.HomeOf(t.NextMachine(), t.Source), Placed: t.Placed, ReportOnly: t.ReportOnly, Investigates: t.Investigates}
	if in.Start {
		n.State = store.Queued
		if in.On != "" && s.Tools != nil {
			machine, err := s.Tools.Machine(in.On)
			if err == nil {
				machine, err = s.Store.PlaceFor(machine, true, t.Source)
			}
			if err != nil {
				fail(w, http.StatusBadRequest, err)
				return
			}
			n.Machine, n.Placed = machine, true
		}
	}
	added, err := s.Store.Add(n)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	out := map[string]any{"id": added.ID}
	if in.Start {
		overlaps, err := watch.OverlapsAgain(s.Store, repoName(r.Context(), t.Source), added, t)
		sayOverlaps(out, overlaps, err)
	}
	reply(w, http.StatusCreated, out)
}

// editTask rewrites what a task of the backlog asks.
func (s *Server) editTask(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text string `json:"text"`
	}
	if err := read(r, &in); err != nil || strings.TrimSpace(in.Text) == "" {
		fail(w, http.StatusBadRequest, errors.New("say what the task asks"))
		return
	}
	if err := s.Store.SetText(r.PathValue("id"), strings.TrimSpace(in.Text)); err != nil {
		code := http.StatusInternalServerError
		if errors.Is(err, store.ErrBusy) {
			code = http.StatusConflict
		}
		fail(w, code, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"id": r.PathValue("id")})
}

// deleteTask removes a task that does not run nor wait to.
func (s *Server) deleteTask(w http.ResponseWriter, r *http.Request) {
	t, ok := s.taskOf(w, r)
	if !ok {
		return
	}
	if err := s.Store.Delete(t.ID); err != nil {
		code := http.StatusInternalServerError
		if errors.Is(err, store.ErrBusy) {
			code = http.StatusConflict
		}
		fail(w, code, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"deleted": t.ID})
}

// sayToTask passes what the user says to a running task's agent, which reads it without stopping.
func (s *Server) sayToTask(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text string `json:"text"`
	}
	if err := read(r, &in); err != nil || strings.TrimSpace(in.Text) == "" {
		fail(w, http.StatusBadRequest, errors.New("say something"))
		return
	}
	m, err := s.Store.SayToTask(r.PathValue("id"), strings.TrimSpace(in.Text))
	if err != nil {
		code := http.StatusInternalServerError
		if errors.Is(err, store.ErrBusy) {
			code = http.StatusConflict
		}
		fail(w, code, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusCreated, m)
}

// taskMessages is everything the user, and kamar itself, said to a task's agent while it worked: Sender tells which.
func (s *Server) taskMessages(w http.ResponseWriter, r *http.Request) {
	ms, err := s.Store.TaskMessages(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if ms == nil {
		ms = []store.TaskMessage{}
	}
	reply(w, http.StatusOK, ms)
}
