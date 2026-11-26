package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// LiveChanges keeps what a running task's worktree changes now, as its run last sent it, until the task ends.
func (s *Store) LiveChanges(id string, changes json.RawMessage) error {
	res, err := s.db.Exec(`INSERT INTO live_changes (task, data, at) SELECT id, ?, ? FROM tasks WHERE id = ? AND state = ?
		ON CONFLICT (task) DO UPDATE SET data = excluded.data, at = excluded.at`, string(changes), stamp(time.Now()), id, Running)
	return affected(res, err, fmt.Errorf("task %s is not running", id))
}

// LiveChangesOf is what a task's worktree changed when its run last said, and when that was; nothing when it said
// nothing since it last ended.
func (s *Store) LiveChangesOf(id string) (json.RawMessage, time.Time, error) {
	var data, at string
	err := s.db.QueryRow(`SELECT data, at FROM live_changes WHERE task = ?`, id).Scan(&data, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, time.Time{}, nil
	}
	if err != nil {
		return nil, time.Time{}, err
	}
	return json.RawMessage(data), parse(at), nil
}
