package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestTheQueueOfAConversation(t *testing.T) {
	s, _ := open(t)
	c, err := s.AddChat(ClaudeChat{Title: "a"})
	if err != nil {
		t.Fatal(err)
	}
	other, _ := s.AddChat(ClaudeChat{Title: "b"})
	texts := func(id string) string {
		t.Helper()
		q, err := s.ChatQueue(id)
		if err != nil {
			t.Fatal(err)
		}
		out := ""
		for _, m := range q {
			out += m.Text + " "
		}
		return out
	}
	ids := map[string]int64{}
	for _, text := range []string{"one", "two", "three"} {
		q, err := s.QueueChat(c.ID, text, nil, json.RawMessage(`{"text":"`+text+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		ids[text] = q.ID
	}
	if got := texts(c.ID); got != "one two three " || texts(other.ID) != "" {
		t.Fatalf("the queue = %q", got)
	}
	if err := s.SetQueuedNow(c.ID, ids["three"]); err != nil || texts(c.ID) != "three one two " {
		t.Errorf("with three sent now = %q, %v", texts(c.ID), err)
	}
	if err := s.Unqueue(other.ID, ids["one"]); !errors.Is(err, ErrNotQueued) {
		t.Errorf("taking out another conversation's: %v", err)
	}
	if err := s.Unqueue(c.ID, ids["one"]); err != nil || texts(c.ID) != "three two " {
		t.Errorf("without one = %q, %v", texts(c.ID), err)
	}
	if err := s.Unqueue(c.ID, ids["one"]); !errors.Is(err, ErrNotQueued) {
		t.Errorf("taking it out twice: %v", err)
	}
	if data, err := s.QueuedChatData(c.ID, ids["two"]); err != nil || string(data) != `{"text":"two"}` {
		t.Errorf("its data = %s, %v", data, err)
	}

	goOn := func() int {
		cs, err := s.ChatsToGoOn()
		if err != nil {
			t.Fatal(err)
		}
		return len(cs)
	}
	if goOn() != 1 {
		t.Error("an idle conversation with a queue does not go on")
	}
	s.HoldChatQueue(c.ID, true)
	if got, _ := s.GetChat(c.ID); goOn() != 0 || !got.QueueHeld {
		t.Error("a held queue goes on by itself")
	}
	s.HoldChatQueue(c.ID, false)
	s.SetChatState(c.ID, ChatAnswering)
	if goOn() != 0 {
		t.Error("a conversation in a turn goes on")
	}
	if err := s.MoveChatQueue(c.ID, other.ID); err != nil || texts(other.ID) != "three two " || texts(c.ID) != "" {
		t.Errorf("moved = %q and %q, %v", texts(other.ID), texts(c.ID), err)
	}
	if err := s.RemoveChat(other.ID); err != nil || texts(other.ID) != "" {
		t.Errorf("a removed conversation keeps its queue: %v", err)
	}
}

func TestTheConversationsOfBeforeHaveAProviderAndAWorktree(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kamar.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	step := slices.IndexFunc(migrations, func(m migration) bool { return strings.Contains(m.sql, "CREATE TABLE chat_queue") })
	if err := migrateTo(db, step); err != nil {
		t.Fatal(err)
	}
	for id, repo := range map[string]string{"home": "", "folder": "/code/api", "clone": "https://github.com/acme/api"} {
		if _, err := db.Exec(`INSERT INTO chats (id, title, repo, permission, state, created_at, updated_at) VALUES (?, '', ?, 'auto', 'idle', '', '')`, id, repo); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for id, worktree := range map[string]bool{"home": false, "folder": false, "clone": true} {
		if c, err := s.GetChat(id); err != nil || c.Provider != "claude" || c.Worktree != worktree || c.QueueHeld || c.WorktreeLeft != nil {
			t.Errorf("%s = %+v, %v", id, c, err)
		}
	}
	c, err := s.AddChat(ClaudeChat{Repo: "/code/api", Worktree: true, Base: "next"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetChatWorktreeLeft(c.ID, json.RawMessage(`{"files":1}`)); err != nil {
		t.Fatal(err)
	}
	if got, err := s.GetChat(c.ID); err != nil || got.Provider != "claude" || !got.Worktree || got.Base != "next" || string(got.WorktreeLeft) != `{"files":1}` {
		t.Errorf("kept = %+v, %v", got, err)
	}
}
