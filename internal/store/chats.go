package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
)

// ChatState is where a conversation with Claude Code stands.
type ChatState string

const (
	// ChatAnswering is a conversation whose agent is in a turn.
	ChatAnswering ChatState = "answering"
	// ChatWaiting is one whose agent asks the user for a permission, or a question, in the middle of a turn.
	ChatWaiting ChatState = "waiting"
	// ChatIdle is one in no turn, which waits for the user's next message.
	ChatIdle ChatState = "idle"
	// ChatClosed is one that takes no more messages.
	ChatClosed ChatState = "closed"
)

// InTurn says a conversation in this state is in a turn, so that what the user says to it waits in its queue.
func (s ChatState) InTurn() bool { return s == ChatAnswering || s == ChatWaiting }

// ClaudeChat is a conversation of the user's with Claude Code: where it runs, on kamar's server when Machine is empty or
// on the user's computer of that name, through its paired Device; in the checkout of Repo, or the home folder when
// empty; with Model and Permission, in Claude Code's Session. Running says its Claude Code runs now, and Lost that the
// computer it ran on went off in the middle, which leaves it to read only. Follows is the conversation it goes on from.
// Pinned keeps it above the others in the list, and Archived out of it, kept whole.
//
// Provider is the agent it talks with, claude for Claude Code. Worktree says it works in a worktree of its own of Repo,
// from its branch Base, or its default one when empty; WorktreeLeft, what that worktree held that kept it from going
// when the conversation was archived, as chat.Left. QueueHeld says the messages in its queue wait for the user to say
// something more, since the latest turn did not end well.
type ClaudeChat struct {
	ID         string    `json:"id"`
	Provider   string    `json:"provider"`
	Title      string    `json:"title"`
	Machine    string    `json:"machine"`
	Device     string    `json:"-"`
	Repo       string    `json:"repo"`
	Model      string    `json:"model"`
	Permission string    `json:"permission"`
	Session    string    `json:"session,omitempty"`
	State      ChatState `json:"state"`
	Running    bool      `json:"running"`
	Lost       bool      `json:"lost,omitempty"`
	Follows    string    `json:"follows,omitempty"`
	Pinned     bool      `json:"pinned,omitempty"`
	Archived   bool      `json:"archived,omitempty"`
	CostUSD    float64   `json:"cost_usd"`
	Created    time.Time `json:"created"`
	Updated    time.Time `json:"updated"`

	Worktree     bool            `json:"worktree,omitempty"`
	Base         string          `json:"base,omitempty"`
	WorktreeLeft json.RawMessage `json:"worktree_left,omitempty"`
	QueueHeld    bool            `json:"queue_held,omitempty"`
	Effort       string          `json:"effort,omitempty"`
	// ClaudeConfig is the folder of the Claude Code configuration it last ran with, where its session is, on the computer
	// that runs it; empty for Claude Code's own.
	ClaudeConfig string `json:"claude_config,omitempty"`
}

// DefaultProvider is the agent of a conversation that names none.
const DefaultProvider = "claude"

// ChatEvent is something that happened in a conversation, as JSON of its kind, numbered in order from 1.
type ChatEvent struct {
	Seq  int64
	Kind string
	Data json.RawMessage
	At   time.Time
}

// ChatCommand is what a computer is to do with a conversation it runs: start its Claude Code, write a line to it or
// close it, or read, commit or push its worktree (git).
type ChatCommand struct {
	Seq  int64           `json:"seq"`
	Chat string          `json:"chat"`
	Kind string          `json:"kind"`
	Data json.RawMessage `json:"data,omitempty"`
}

// ErrNoChat marks a conversation the store does not have.
var ErrNoChat = errors.New("no such conversation")

const chatColumns = `id, title, machine, device, repo, model, permission, session, state, running, lost, follows, cost, created_at, updated_at, pinned, archived,
	provider, worktree, base, worktree_left, queue_held, effort, claude_config`

func scanChat(row interface{ Scan(...any) error }) (ClaudeChat, error) {
	var c ClaudeChat
	var created, updated, left string
	err := row.Scan(&c.ID, &c.Title, &c.Machine, &c.Device, &c.Repo, &c.Model, &c.Permission, &c.Session, &c.State, &c.Running,
		&c.Lost, &c.Follows, &c.CostUSD, &created, &updated, &c.Pinned, &c.Archived,
		&c.Provider, &c.Worktree, &c.Base, &left, &c.QueueHeld, &c.Effort, &c.ClaudeConfig)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNoChat
	}
	c.Created, c.Updated = parseNano(created), parseNano(updated)
	if left != "" {
		c.WorktreeLeft = json.RawMessage(left)
	}
	return c, err
}

func nano(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func parseNano(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

// AddChat keeps a new conversation, idle, and returns it with its id.
func (s *Store) AddChat(c ClaudeChat) (ClaudeChat, error) {
	now := time.Now().UTC()
	c.Created, c.Updated, c.State = now, now, ChatIdle
	if c.Provider == "" {
		c.Provider = DefaultProvider
	}
	var err error
	for range 5 {
		c.ID = newID()
		_, err = s.db.Exec(`INSERT INTO chats (`+chatColumns+`) VALUES (?`+strings.Repeat(", ?", 23)+`)`,
			c.ID, c.Title, c.Machine, c.Device, c.Repo, c.Model, c.Permission, c.Session, c.State, c.Running, c.Lost, c.Follows, c.CostUSD,
			nano(now), nano(now), c.Pinned, c.Archived, c.Provider, c.Worktree, c.Base, string(c.WorktreeLeft), c.QueueHeld, c.Effort, c.ClaudeConfig)
		if err == nil || !isUnique(err) {
			break
		}
	}
	return c, err
}

// GetChat is the conversation id.
func (s *Store) GetChat(id string) (ClaudeChat, error) {
	return scanChat(s.read.QueryRow(`SELECT `+chatColumns+` FROM chats WHERE id = ?`, id))
}

// ChatOfSession is the conversation that goes on in the agent's session, or empty when none does. An agent of the Agent
// Client Protocol names its conversation by its id, as its session may change while the conversation does not.
func (s *Store) ChatOfSession(session string) (string, error) {
	if session == "" {
		return "", nil
	}
	var id string
	err := s.read.QueryRow(`SELECT id FROM chats WHERE session = ? OR (id = ? AND provider NOT IN ('', 'claude'))
		ORDER BY session = ? DESC, created_at DESC LIMIT 1`, session, session, session).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// KeepChatChanges keeps what changed in the conversation's worktree, as data: in the turn whose event says so is seq, or
// in the whole conversation over its base, the latest alone, when seq is 0.
func (s *Store) KeepChatChanges(id string, seq int64, data json.RawMessage, at time.Time) error {
	_, err := s.db.Exec(`INSERT INTO chat_changes (chat, seq, data, at) VALUES (?, ?, ?, ?)
		ON CONFLICT (chat, seq) DO UPDATE SET data = excluded.data, at = excluded.at`, id, seq, string(data), nano(at))
	return err
}

// ErrNoChanges is how ChatChanges says a conversation has none kept for what was asked.
var ErrNoChanges = errors.New("the conversation has no changes kept there")

// ChatChanges is what KeepChatChanges kept of the conversation for seq, and when.
func (s *Store) ChatChanges(id string, seq int64) (json.RawMessage, time.Time, error) {
	var data, at string
	err := s.read.QueryRow(`SELECT data, at FROM chat_changes WHERE chat = ? AND seq = ?`, id, seq).Scan(&data, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, time.Time{}, ErrNoChanges
	}
	return json.RawMessage(data), parseNano(at), err
}

// Chats are the conversations, the latest changed first, up to limit.
func (s *Store) Chats(limit int) ([]ClaudeChat, error) {
	return s.chats(`SELECT `+chatColumns+` FROM chats ORDER BY updated_at DESC, id LIMIT ?`, limit)
}

// ListChats are the conversations the list shows, the pinned first and then the latest changed, up to limit: the
// archived ones when archived says so, or else the others.
func (s *Store) ListChats(limit int, archived bool) ([]ClaudeChat, error) {
	return s.chats(`SELECT `+chatColumns+` FROM chats WHERE archived = ? ORDER BY pinned DESC, updated_at DESC, id LIMIT ?`, archived, limit)
}

// RunningChats are the conversations whose Claude Code runs, or was started, on the paired device, or on kamar's
// server when device is empty.
func (s *Store) RunningChats(device string) ([]ClaudeChat, error) {
	return s.chats(`SELECT `+chatColumns+` FROM chats WHERE running = 1 AND device = ? ORDER BY id`, device)
}

// RunningRemoteChats are the conversations whose Claude Code runs on one of the user's computers.
func (s *Store) RunningRemoteChats() ([]ClaudeChat, error) {
	return s.chats(`SELECT ` + chatColumns + ` FROM chats WHERE running = 1 AND machine != '' ORDER BY id`)
}

func (s *Store) chats(query string, args ...any) ([]ClaudeChat, error) {
	rows, err := s.read.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ClaudeChat{}
	for rows.Next() {
		c, err := scanChat(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) updateChat(id, set string, args ...any) error {
	res, err := s.db.Exec(`UPDATE chats SET `+set+`, updated_at = ? WHERE id = ?`, append(args, nano(time.Now()), id)...)
	return affected(res, err, ErrNoChat)
}

// SetChatState moves the conversation to state, and says whether it was in another.
func (s *Store) SetChatState(id string, state ChatState) (bool, error) {
	res, err := s.db.Exec(`UPDATE chats SET state = ?, updated_at = ? WHERE id = ? AND state != ?`, state, nano(time.Now()), id, state)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// StartChatTurn has the conversation answer when it was idle, and says whether it was.
func (s *Store) StartChatTurn(id string) (bool, error) {
	res, err := s.db.Exec(`UPDATE chats SET state = ?, updated_at = ? WHERE id = ? AND state = ?`, ChatAnswering, nano(time.Now()), id, ChatIdle)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// SetChatRunning keeps whether the conversation's Claude Code runs.
func (s *Store) SetChatRunning(id string, running bool) error {
	return s.updateChat(id, `running = ?`, running)
}

// SetChatDevice keeps the paired device the conversation's computer is now kamar through.
func (s *Store) SetChatDevice(id, device string) error {
	return s.updateChat(id, `device = ?`, device)
}

// RemoveChat forgets a conversation and all of it.
func (s *Store) RemoveChat(id string) error {
	for _, q := range []string{`DELETE FROM chat_commands WHERE chat = ?`, `DELETE FROM chat_queue WHERE chat = ?`, `DELETE FROM chat_changes WHERE chat = ?`, `DELETE FROM chat_events WHERE chat = ?`, `DELETE FROM chats WHERE id = ?`} {
		if _, err := s.db.Exec(q, id); err != nil {
			return err
		}
	}
	return nil
}

// SetChatLost leaves the conversation to read only, closed, since the computer it ran on went off.
func (s *Store) SetChatLost(id string) error {
	return s.updateChat(id, `lost = 1, running = 0, state = ?`, ChatClosed)
}

// SetChatSession keeps the Claude Code session the conversation goes on in, and the model it runs, when it says.
func (s *Store) SetChatSession(id, session, model string) error {
	if model == "" {
		return s.updateChat(id, `session = ?`, session)
	}
	return s.updateChat(id, `session = ?, model = ?`, session, model)
}

// SetChatConfig keeps the folder of the Claude Code configuration the conversation runs with.
func (s *Store) SetChatConfig(id, folder string) error {
	return s.updateChat(id, `claude_config = ?`, folder)
}

// SetChatModel keeps the model and the effort the conversation goes on with.
func (s *Store) SetChatModel(id, model, effort string) error {
	return s.updateChat(id, `model = ?, effort = ?`, model, effort)
}

// SetChatPermission keeps the permission mode the conversation goes on in, and starts in again.
func (s *Store) SetChatPermission(id, mode string) error {
	return s.updateChat(id, `permission = ?`, mode)
}

// SetChatTitle gives the conversation a title: over the one it has when replace says so, or else only when it has none;
// never over one the user gave it.
func (s *Store) SetChatTitle(id, title string, replace bool) error {
	if replace {
		_, err := s.db.Exec(`UPDATE chats SET title = ?, updated_at = ? WHERE id = ? AND named = 0`, title, nano(time.Now()), id)
		return err
	}
	_, err := s.db.Exec(`UPDATE chats SET title = ? WHERE id = ? AND title = ''`, title, id)
	return err
}

// RenameChat gives the conversation the user's title, which Claude Code's no longer replaces, leaving when it changed
// as it was.
func (s *Store) RenameChat(id, title string) error {
	res, err := s.db.Exec(`UPDATE chats SET title = ?, named = 1 WHERE id = ?`, title, id)
	return affected(res, err, ErrNoChat)
}

// SetChatPinned keeps the conversation above the others in the list, or not. It leaves when it changed as it was, as
// the list orders by it.
func (s *Store) SetChatPinned(id string, pinned bool) error {
	res, err := s.db.Exec(`UPDATE chats SET pinned = ? WHERE id = ?`, pinned, id)
	return affected(res, err, ErrNoChat)
}

// SetChatArchived takes the conversation out of the list, or puts it back, leaving when it changed as it was.
func (s *Store) SetChatArchived(id string, archived bool) error {
	res, err := s.db.Exec(`UPDATE chats SET archived = ? WHERE id = ?`, archived, id)
	return affected(res, err, ErrNoChat)
}

// SetChatWorktreeLeft keeps what the conversation's worktree holds that kept it from going, or that it holds nothing
// when left is empty, leaving when it changed as it was.
func (s *Store) SetChatWorktreeLeft(id string, left json.RawMessage) error {
	res, err := s.db.Exec(`UPDATE chats SET worktree_left = ? WHERE id = ?`, string(left), id)
	return affected(res, err, ErrNoChat)
}

// SetChatCost keeps what the conversation cost so far.
func (s *Store) SetChatCost(id string, usd float64) error {
	return s.updateChat(id, `cost = ?`, usd)
}

// AddChatEvent keeps an event of the conversation, as data, and returns its number.
func (s *Store) AddChatEvent(id, kind string, data json.RawMessage, at time.Time) (int64, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var seq int64
	if err := tx.QueryRow(`SELECT COALESCE(MAX(seq), 0) + 1 FROM chat_events WHERE chat = ?`, id).Scan(&seq); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`INSERT INTO chat_events (chat, seq, kind, data, at) VALUES (?, ?, ?, ?, ?)`, id, seq, kind, string(data), nano(at)); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`UPDATE chats SET updated_at = ? WHERE id = ?`, nano(time.Now()), id); err != nil {
		return 0, err
	}
	return seq, tx.Commit()
}

// ChatEvents are the conversation's events after seq, in order, up to limit.
func (s *Store) ChatEvents(id string, after int64, limit int) ([]ChatEvent, error) {
	return s.chatEvents(`SELECT seq, kind, data, at FROM chat_events WHERE chat = ? AND seq > ? ORDER BY seq LIMIT ?`, id, after, limit)
}

// LastChatEvent is the number of the conversation's latest event, 0 when it has none.
func (s *Store) LastChatEvent(id string) (int64, error) {
	var seq int64
	err := s.read.QueryRow(`SELECT COALESCE(MAX(seq), 0) FROM chat_events WHERE chat = ?`, id).Scan(&seq)
	return seq, err
}

// LastChatEnds is, for each conversation of ids that has one, its latest event of the kinds given, but for the notices with
// the code but.
func (s *Store) LastChatEnds(ids []string, but string, kinds ...string) (map[string]ChatEvent, error) {
	out := map[string]ChatEvent{}
	if len(ids) == 0 || len(kinds) == 0 {
		return out, nil
	}
	var args []any
	for _, k := range kinds {
		args = append(args, k)
	}
	for _, id := range ids {
		args = append(args, id)
	}
	args = append(args, but)
	rows, err := s.read.Query(`SELECT e.chat, e.seq, e.kind, e.data, e.at FROM chat_events e JOIN (SELECT chat, MAX(seq) AS seq FROM chat_events
		WHERE kind IN (?`+strings.Repeat(", ?", len(kinds)-1)+`) AND chat IN (?`+strings.Repeat(", ?", len(ids)-1)+`)
		AND CASE kind WHEN 'notice' THEN json_extract(data, '$.code') IS NOT ? ELSE 1 END GROUP BY chat) m
		ON e.chat = m.chat AND e.seq = m.seq`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var chat, data, at string
		var e ChatEvent
		if err := rows.Scan(&chat, &e.Seq, &e.Kind, &data, &at); err != nil {
			return nil, err
		}
		e.Data, e.At = json.RawMessage(data), parseNano(at)
		out[chat] = e
	}
	return out, rows.Err()
}

// ChatEventsOf are the conversation's events of the kinds given, in order.
func (s *Store) ChatEventsOf(id string, kinds ...string) ([]ChatEvent, error) {
	if len(kinds) == 0 {
		return nil, nil
	}
	args := []any{id}
	for _, k := range kinds {
		args = append(args, k)
	}
	return s.chatEvents(`SELECT seq, kind, data, at FROM chat_events WHERE chat = ? AND kind IN (?`+strings.Repeat(", ?", len(kinds)-1)+`) ORDER BY seq`, args...)
}

// LeftSubagents are the calls of the conversation that launched a subagent that went on in the background and whose end
// no event says, each with the call it is under, if any.
func (s *Store) LeftSubagents(id string) (map[string]string, error) {
	rows, err := s.read.Query(`SELECT json_extract(e.data, '$.tool_id'), COALESCE(json_extract(e.data, '$.parent'), '') FROM chat_events e
		WHERE e.chat = ? AND e.kind = 'tool_result' AND json_extract(e.data, '$.background') AND NOT EXISTS (SELECT 1 FROM chat_events d
		WHERE d.chat = e.chat AND d.seq > e.seq AND d.kind = 'subagent_end' AND json_extract(d.data, '$.tool_id') = json_extract(e.data, '$.tool_id'))`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	left := map[string]string{}
	for rows.Next() {
		var call, parent string
		if err := rows.Scan(&call, &parent); err != nil {
			return nil, err
		}
		left[call] = parent
	}
	return left, rows.Err()
}

func (s *Store) chatEvents(query string, args ...any) ([]ChatEvent, error) {
	rows, err := s.read.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ChatEvent{}
	for rows.Next() {
		var e ChatEvent
		var data, at string
		if err := rows.Scan(&e.Seq, &e.Kind, &data, &at); err != nil {
			return nil, err
		}
		e.Data, e.At = json.RawMessage(data), parseNano(at)
		out = append(out, e)
	}
	return out, rows.Err()
}

// QueueChatCommand has the paired device do what kind says with the conversation it runs, when it next asks.
func (s *Store) QueueChatCommand(chat, device, kind string, data json.RawMessage) error {
	if device == "" {
		return fmt.Errorf("conversation %s runs on no computer", chat)
	}
	_, err := s.db.Exec(`INSERT INTO chat_commands (chat, device, kind, data, created_at) VALUES (?, ?, ?, ?, ?)`, chat, device, kind, string(data),
		nano(time.Now()))
	return err
}

// TakeChatCommands hands the paired device what it is to do with its conversations, in order, once: as many as fit in
// max bytes of data, and always the first, so that a message with large files goes alone and the rest wait for the
// next time it asks. Those of the kinds in not wait, for a computer that does not take them yet.
func (s *Store) TakeChatCommands(device string, max int, not ...string) ([]ChatCommand, error) {
	others := ""
	args := []any{device}
	if len(not) > 0 {
		others = ` AND kind NOT IN (?` + strings.Repeat(", ?", len(not)-1) + `)`
		for _, k := range not {
			args = append(args, k)
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT seq, chat, kind, data FROM chat_commands WHERE device = ? AND delivered = ''`+others+` ORDER BY seq`, args...)
	if err != nil {
		return nil, err
	}
	out := []ChatCommand{}
	size := 0
	for rows.Next() {
		var c ChatCommand
		var data string
		if err := rows.Scan(&c.Seq, &c.Chat, &c.Kind, &data); err != nil {
			rows.Close()
			return nil, err
		}
		if size += len(data); len(out) > 0 && size > max {
			break
		}
		if data != "" {
			c.Data = json.RawMessage(data)
		}
		out = append(out, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return out, nil
	}
	now := nano(time.Now())
	if _, err := tx.Exec(`UPDATE chat_commands SET delivered = ? WHERE device = ? AND delivered = '' AND seq <= ?`+others,
		slices.Concat([]any{now, device, out[len(out)-1].Seq}, args[1:])...); err != nil {
		return nil, err
	}
	// What was handed a day ago or more is of no more use.
	if _, err := tx.Exec(`DELETE FROM chat_commands WHERE delivered != '' AND delivered < ?`, nano(time.Now().Add(-24*time.Hour))); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

// UntakenChatStart says since when the conversation waits for its computer to take the command that starts it, if it
// does.
func (s *Store) UntakenChatStart(chat string) (time.Time, bool, error) {
	var at string
	err := s.read.QueryRow(`SELECT created_at FROM chat_commands WHERE chat = ? AND kind = 'start' AND delivered = '' ORDER BY seq LIMIT 1`, chat).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	return parseNano(at), err == nil, err
}

// DropChatCommands drops what the conversation's computer has yet to take.
func (s *Store) DropChatCommands(chat string) error {
	_, err := s.db.Exec(`DELETE FROM chat_commands WHERE chat = ? AND delivered = ''`, chat)
	return err
}

// DropChatCommandsOf drops what the conversation's computer has yet to take of a kind, and returns how many there were.
func (s *Store) DropChatCommandsOf(chat, kind string) (int, error) {
	res, err := s.db.Exec(`DELETE FROM chat_commands WHERE chat = ? AND kind = ? AND delivered = ''`, chat, kind)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// RunningOn is how many tasks run on the user's computer called machine.
func (s *Store) RunningOn(machine string) (int, error) {
	var n int
	err := s.read.QueryRow(`SELECT COUNT(*) FROM tasks WHERE machine = ? AND state = ?`, machine, Running).Scan(&n)
	return n, err
}

// RunningHere is how many tasks run on kamar's server itself, which stopping kamar serve cuts; those of the user's
// computers go on there.
func (s *Store) RunningHere() (int, error) {
	var n int
	err := s.read.QueryRow(`SELECT COUNT(*) FROM tasks WHERE worker = '' AND state = ?`, Running).Scan(&n)
	return n, err
}

// ChatHit is a message of a conversation that has the words looked for.
type ChatHit struct {
	Chat  string    `json:"chat"`
	Title string    `json:"title"`
	Seq   int64     `json:"seq"`
	Kind  string    `json:"kind"`
	Text  string    `json:"text"`
	At    time.Time `json:"at"`
}

// SearchChats is the messages of the user and of the agent, in every conversation, whose text has q in it, whatever
// its case, the newest first and up to limit.
func (s *Store) SearchChats(q string, limit int) ([]ChatHit, error) {
	q = strings.TrimSpace(q)
	out := []ChatHit{}
	if q == "" {
		return out, nil
	}
	// SQLite's LIKE ignores the case of ASCII letters only: it looks for the longest run of them, and the check below for
	// the rest.
	like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(longestASCII(q)) + "%"
	rows, err := s.read.Query(`SELECT e.chat, c.title, e.seq, e.kind, e.data, e.at FROM chat_events e JOIN chats c ON c.id = e.chat
		WHERE e.kind IN ('user', 'text') AND CASE WHEN json_valid(e.data) THEN json_extract(e.data, '$.text') ELSE '' END LIKE ? ESCAPE '\'
		ORDER BY e.at DESC, e.seq DESC`, like)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lower := strings.ToLower(q)
	for rows.Next() && len(out) < limit {
		var h ChatHit
		var data, at string
		if err := rows.Scan(&h.Chat, &h.Title, &h.Seq, &h.Kind, &data, &at); err != nil {
			return nil, err
		}
		var e struct {
			Text   string `json:"text"`
			Parent string `json:"parent"`
		}
		// LIKE may take what differs in case beyond ASCII, and the words of a subagent's message count for nothing.
		if json.Unmarshal([]byte(data), &e) != nil || e.Parent != "" || !strings.Contains(strings.ToLower(e.Text), lower) {
			continue
		}
		h.Text, h.At = around(e.Text, lower, 80), parseNano(at)
		out = append(out, h)
	}
	return out, rows.Err()
}

// longestASCII is the longest part of q without a character beyond ASCII.
func longestASCII(q string) string {
	parts := strings.FieldsFunc(q, func(r rune) bool { return r > unicode.MaxASCII })
	longest := ""
	for _, p := range parts {
		if len(p) > len(longest) {
			longest = p
		}
	}
	return longest
}

// LastChatSettles is, for each conversation of ids that has one, its latest event that ended a turn or asked the user:
// a turn_end, a permission, or a notice with one of the codes given.
func (s *Store) LastChatSettles(ids []string, codes ...string) (map[string]ChatEvent, error) {
	out := map[string]ChatEvent{}
	if len(ids) == 0 {
		return out, nil
	}
	var args []any
	for _, id := range ids {
		args = append(args, id)
	}
	in := "''"
	for _, c := range codes {
		args = append(args, c)
	}
	if len(codes) > 0 {
		in = "?" + strings.Repeat(", ?", len(codes)-1)
	}
	rows, err := s.read.Query(`SELECT chat, MAX(seq), at FROM chat_events WHERE chat IN (?`+strings.Repeat(", ?", len(ids)-1)+`)
		AND CASE kind WHEN 'turn_end' THEN 1 WHEN 'permission' THEN 1
		WHEN 'notice' THEN CASE WHEN json_valid(data) THEN json_extract(data, '$.code') IN (`+in+`) ELSE 0 END ELSE 0 END
		GROUP BY chat`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var chat, at string
		var e ChatEvent
		if err := rows.Scan(&chat, &e.Seq, &at); err != nil {
			return nil, err
		}
		e.At = parseNano(at)
		out[chat] = e
	}
	return out, rows.Err()
}

// around is the part of text around the first place it has q, lowered, with about n characters at each side.
func around(text, q string, n int) string {
	runes := []rune(text)
	at := len([]rune(strings.ToLower(text)[:max(0, strings.Index(strings.ToLower(text), q))]))
	if at > len(runes) {
		at = 0
	}
	from, to := max(0, at-n), min(len(runes), at+len([]rune(q))+n)
	part := strings.Join(strings.Fields(string(runes[from:to])), " ")
	if from > 0 {
		part = "…" + part
	}
	if to < len(runes) {
		part += "…"
	}
	return part
}
