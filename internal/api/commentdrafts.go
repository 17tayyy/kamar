package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// draftFlag is where kamar keeps the draft of a comment on someone else's pull request, by the pull request.
const draftFlag = "comment-draft:"

// commentDraft is a comment the user drafted on a pull request and has not published on GitHub.
type commentDraft struct {
	Body string    `json:"body"`
	At   time.Time `json:"at"`
}

// commentDrafts are the drafts kept, by pull request as owner/name#number.
func (s *Server) commentDrafts(w http.ResponseWriter, r *http.Request) {
	kept, err := s.Store.FlagsWith(draftFlag)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	out := map[string]commentDraft{}
	for pull, raw := range kept {
		var d commentDraft
		if json.Unmarshal([]byte(raw), &d) == nil && d.Body != "" {
			out[pull] = d
		}
	}
	reply(w, http.StatusOK, out)
}

// keepCommentDraft keeps the draft of a comment on a pull request, which nothing publishes until the user does; an
// empty one drops it.
func (s *Server) keepCommentDraft(w http.ResponseWriter, r *http.Request) {
	repo, number, err := pullOf(r)
	if err != nil || number <= 0 {
		fail(w, http.StatusBadRequest, errors.New("say which pull request by its number"))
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
		fail(w, http.StatusBadRequest, errors.New("write the draft in at most 20000 characters"))
		return
	}
	value := ""
	if body != "" {
		data, _ := json.Marshal(commentDraft{Body: body, At: time.Now().UTC()})
		value = string(data)
	}
	if err := s.Store.SetFlag(draftFlag+repo.String()+"#"+strconv.Itoa(number), value); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"kept": body != ""})
}
