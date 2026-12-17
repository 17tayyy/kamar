package api

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/17tayyy/kamar/internal/chat"
	"github.com/17tayyy/kamar/internal/store"
)

// What a conversation changes in its worktree is read where it runs, as each turn ends, and comes among its lines: the
// server cannot look at a worktree that is on one of the user's computers, and an archived conversation has none.

// chatChanges takes what a turn of the conversation id changed, which its thread says when it changed something or could
// not be read, and what the whole conversation changes over its base by then: what is known of it stays when this one
// could not be read.
func (s *Server) chatChanges(id string, c chat.TurnChanges) {
	if c.Chat != nil {
		whole, at := *c.Chat, time.Now()
		if whole.Unread {
			var known chat.Changes
			if data, when, err := s.Store.ChatChanges(id, 0); err == nil && json.Unmarshal(data, &known) == nil {
				known.Unread = true
				whole, at = known, when
			}
		}
		s.keepChanges(id, 0, whole, at)
	}
	if c.Turn != nil && (len(c.Turn.Files) > 0 || c.Turn.Unread) {
		s.addChatEvent(id, chat.Event{Kind: chat.FilesChanged, Changes: c.Turn})
	}
}

func (s *Server) keepChanges(id string, seq int64, c chat.Changes, at time.Time) {
	data, err := json.Marshal(c)
	if err == nil {
		err = s.Store.KeepChatChanges(id, seq, data, at)
	}
	if err != nil {
		log.Printf("conversation %s: keeping what it changed: %v", id, err)
	}
}

// changesView are changes as the API gives them: when they were read, and how the apps show their diffs.
type changesView struct {
	chat.Changes
	At        *time.Time `json:"at,omitempty"`
	Fold      int        `json:"fold_lines"`
	Generated []string   `json:"generated"`
}

// getChatChanges is what the whole conversation changes over its base branch, as its latest turn left it, or as the one
// that at says did when unread says the latest could not be read: with no at
// while kamar knows nothing of it, as with one that has no worktree of its own.
func (s *Server) getChatChanges(w http.ResponseWriter, r *http.Request) { s.replyChanges(w, r, 0) }

// getTurnChanges is what one turn of a conversation changed, by the seq of its files_changed event.
func (s *Server) getTurnChanges(w http.ResponseWriter, r *http.Request) {
	seq, err := strconv.ParseInt(r.PathValue("seq"), 10, 64)
	if err != nil || seq <= 0 {
		fail(w, http.StatusBadRequest, errors.New("say which turn by the seq of its files_changed event"))
		return
	}
	s.replyChanges(w, r, seq)
}

func (s *Server) replyChanges(w http.ResponseWriter, r *http.Request, seq int64) {
	c, err := s.Store.GetChat(r.PathValue("id"))
	if err != nil {
		chatFail(w, err)
		return
	}
	v := changesView{Changes: chat.Changes{}.WithoutDiffs()}
	data, at, err := s.Store.ChatChanges(c.ID, seq)
	switch {
	case err == nil:
		v.At = &at
		err = json.Unmarshal(data, &v.Changes)
	case seq == 0 && errors.Is(err, store.ErrNoChanges):
		err = nil
	}
	if err != nil {
		chatFail(w, err)
		return
	}
	v.Fold, v.Generated = s.diffView()
	reply(w, http.StatusOK, v)
}

// chatTasks lists the tasks a conversation made, the latest first, as the list of tasks shows them.
func (s *Server) chatTasks(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.GetChat(r.PathValue("id"))
	if err != nil {
		chatFail(w, err)
		return
	}
	s.tool("list_tasks", func(*http.Request) (map[string]any, error) {
		return map[string]any{"chat": c.ID, "limit": 200}, nil
	})(w, r)
}
