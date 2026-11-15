package store

import (
	"database/sql"
	"errors"
	"time"
)

// SetPaused pauses the queue, so that no queued task starts until it is resumed, or resumes it. The running tasks
// go on either way.
func (s *Store) SetPaused(paused bool) error {
	value := "0"
	if paused {
		value = "1"
	}
	_, err := s.db.Exec(`INSERT INTO flags (name, value, updated_at) VALUES ('paused', ?, ?)
		ON CONFLICT (name) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, value, stamp(time.Now()))
	return err
}

// Paused reports whether the queue is paused, and since when.
func (s *Store) Paused() (bool, time.Time, error) {
	var value, at string
	err := s.db.QueryRow(`SELECT value, updated_at FROM flags WHERE name = 'paused'`).Scan(&value, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return false, time.Time{}, nil
	}
	return value == "1", parse(at), err
}
