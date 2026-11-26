package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/store"
)

// changesPrefix starts the id of the review comment the user drafts to ask for changes on someone else's pull
// request, which no decision of its brief stands behind; it waits with the drafts of the decisions, and goes to GitHub
// the same way, only once the user says so.
const changesPrefix = "changes-"

// askChanges keeps the review comment the user drafted to ask for changes on someone else's pull request, in place of
// the one of theirs that waited; an empty one only drops that one. Nothing goes to GitHub.
func (s *Server) askChanges(w http.ResponseWriter, r *http.Request) {
	repo, number, err := pullOf(r)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	var in struct {
		Body string `json:"body"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	body := strings.TrimSpace(in.Body)
	if len(body) > 20000 {
		fail(w, http.StatusBadRequest, errors.New("keep the comment under 20000 characters"))
		return
	}
	p, err := s.Store.GetPull(repo.String(), number)
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	if p.TaskID != "" {
		fail(w, http.StatusBadRequest, fmt.Errorf("%s#%d is of the task %s: tell its agent what to change", p.Repo, number, p.TaskID))
		return
	}
	answers, err := s.Store.PullAnswers(p.Repo, number)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	for id, a := range answers[fmt.Sprintf("%s#%d", p.Repo, number)] {
		if strings.HasPrefix(id, changesPrefix) && a.Drafted() {
			if err := s.Store.DropDraft(p.Repo, number, id); err != nil {
				fail(w, http.StatusInternalServerError, err)
				return
			}
		}
	}
	if body != "" {
		now := time.Now().UTC()
		what := "The changes you ask for"
		if s.Strange != nil && s.Strange.SpeaksSpanish() {
			what = "Los cambios que pides"
		}
		a := store.PullAnswer{Repo: p.Repo, Number: number, ID: fmt.Sprintf("%s%d", changesPrefix, now.UnixNano()), What: what,
			Choice: store.AnswerChange, Draft: body, At: now}
		if err := s.Store.AnswerPull(a); err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"kept": body != ""})
}
