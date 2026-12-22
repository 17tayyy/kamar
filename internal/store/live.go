package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// LiveChanges keeps what a running task's worktree changes now, as its run last sent it, until the task ends; with no
// changes, that its run looked again and found them the same.
func (s *Store) LiveChanges(id string, changes json.RawMessage) error {
	if len(changes) == 0 || string(changes) == "null" {
		res, err := s.db.Exec(`UPDATE live_changes SET at = ? WHERE task = ? AND task IN (SELECT id FROM tasks WHERE state = ?)`,
			stamp(time.Now()), id, Running)
		return affected(res, err, fmt.Errorf("task %s is not running, or sent no changes yet", id))
	}
	res, err := s.db.Exec(`INSERT INTO live_changes (task, data, at) SELECT id, ?, ? FROM tasks WHERE id = ? AND state = ?
		ON CONFLICT (task) DO UPDATE SET data = excluded.data, at = excluded.at`, string(changes), stamp(time.Now()), id, Running)
	return affected(res, err, fmt.Errorf("task %s is not running", id))
}

// LiveChangesOf is what a task's worktree changed when its run last said, and when its run last looked, by this
// computer's clock; nothing when it said nothing since it last ended.
func (s *Store) LiveChangesOf(id string) (json.RawMessage, time.Time, error) {
	var data, at string
	err := s.read.QueryRow(`SELECT data, at FROM live_changes WHERE task = ?`, id).Scan(&data, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, time.Time{}, nil
	}
	if err != nil {
		return nil, time.Time{}, err
	}
	return json.RawMessage(data), parse(at), nil
}
