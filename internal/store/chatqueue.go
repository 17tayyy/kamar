package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// QueuedChat is a message the user sent a conversation in the middle of a turn, which goes once the turn ends: Files
// are the files attached to it as the apps show them, and Data the message whole, with their bytes, which only
// QueuedChatData reads. Now says the user asked for it to go before the others, cutting the turn.
type QueuedChat struct {
	ID    int64           `json:"id"`
	Text  string          `json:"text"`
	Files json.RawMessage `json:"files,omitempty"`
	Now   bool            `json:"now,omitempty"`
	At    time.Time       `json:"at"`
}

// ErrNotQueued marks a message that is not in its conversation's queue: it went already, or the user took it out.
var ErrNotQueued = errors.New("that message is no longer in the queue")

// QueueChat keeps a message at the end of the conversation's queue: its text, its files as the apps show them, and
// the whole of it as data.
func (s *Store) QueueChat(chat, text string, files, data json.RawMessage) (QueuedChat, error) {
	now := time.Now().UTC()
	res, err := s.db.Exec(`INSERT INTO chat_queue (chat, text, files, data, created_at) VALUES (?, ?, ?, ?, ?)`, chat, text, string(files), string(data), nano(now))
	if err != nil {
		return QueuedChat{}, err
	}
	id, err := res.LastInsertId()
	return QueuedChat{ID: id, Text: text, Files: files, At: now}, err
}

// ChatQueue are the messages in the conversation's queue, in the order they go.
func (s *Store) ChatQueue(chat string) ([]QueuedChat, error) {
	all, err := s.chatQueues(`SELECT chat, id, text, files, now, created_at FROM chat_queue WHERE chat = ? ORDER BY now DESC, id`, chat)
	return all[chat], err
}

// ChatQueues are the messages in the queue of each conversation that has some, in the order they go.
func (s *Store) ChatQueues() (map[string][]QueuedChat, error) {
	return s.chatQueues(`SELECT chat, id, text, files, now, created_at FROM chat_queue ORDER BY chat, now DESC, id`)
}

func (s *Store) chatQueues(query string, args ...any) (map[string][]QueuedChat, error) {
	rows, err := s.read.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]QueuedChat{}
	for rows.Next() {
		var q QueuedChat
		var chat, files, at string
		if err := rows.Scan(&chat, &q.ID, &q.Text, &files, &q.Now, &at); err != nil {
			return nil, err
		}
		if files != "" {
			q.Files = json.RawMessage(files)
		}
		q.At = parseNano(at)
		out[chat] = append(out[chat], q)
	}
	return out, rows.Err()
}

// QueuedChatData is the whole of the message id of the conversation's queue, as QueueChat was given it.
func (s *Store) QueuedChatData(chat string, id int64) (json.RawMessage, error) {
	var data string
	err := s.read.QueryRow(`SELECT data FROM chat_queue WHERE chat = ? AND id = ?`, chat, id).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotQueued
	}
	return json.RawMessage(data), err
}

// SetQueuedNow has the message id go before the others of its conversation's queue.
func (s *Store) SetQueuedNow(chat string, id int64) error {
	res, err := s.db.Exec(`UPDATE chat_queue SET now = 1 WHERE chat = ? AND id = ?`, chat, id)
	return affected(res, err, ErrNotQueued)
}

// UnsetQueuedNow has no message go before the others of the conversation's queue.
func (s *Store) UnsetQueuedNow(chat string) error {
	_, err := s.db.Exec(`UPDATE chat_queue SET now = 0 WHERE chat = ?`, chat)
	return err
}

// Unqueue takes the message id out of its conversation's queue.
func (s *Store) Unqueue(chat string, id int64) error {
	res, err := s.db.Exec(`DELETE FROM chat_queue WHERE chat = ? AND id = ?`, chat, id)
	return affected(res, err, ErrNotQueued)
}

// DropChatQueue empties the conversation's queue.
func (s *Store) DropChatQueue(chat string) error {
	_, err := s.db.Exec(`DELETE FROM chat_queue WHERE chat = ?`, chat)
	return err
}

// MoveChatQueue gives the messages in the queue of the conversation from to the conversation to.
func (s *Store) MoveChatQueue(from, to string) error {
	_, err := s.db.Exec(`UPDATE chat_queue SET chat = ? WHERE chat = ?`, to, from)
	return err
}

// HoldChatQueue has the messages in the conversation's queue wait for the user to say something more, or go again.
func (s *Store) HoldChatQueue(chat string, held bool) error {
	_, err := s.db.Exec(`UPDATE chats SET queue_held = ? WHERE id = ?`, held, chat)
	return err
}

// ChatsToTidy are the archived conversations of kamar's server, in no turn, whose worktree nobody said what it holds:
// it went, or kamar stopped before it looked.
func (s *Store) ChatsToTidy() ([]ClaudeChat, error) {
	return s.chats(`SELECT `+chatColumns+` FROM chats WHERE machine = '' AND archived = 1 AND worktree = 1 AND worktree_left = '' AND state = ? ORDER BY id`, ChatIdle)
}

// ChatsToGoOn are the conversations in no turn whose queue waits for nothing but a place to run.
func (s *Store) ChatsToGoOn() ([]ClaudeChat, error) {
	return s.chats(`SELECT `+chatColumns+` FROM chats WHERE state = ? AND queue_held = 0 AND EXISTS (SELECT 1 FROM chat_queue q WHERE q.chat = chats.id) ORDER BY id`,
		ChatIdle)
}
