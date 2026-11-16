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

// SetFlag keeps value under name, for kamar to read back after it restarts.
func (s *Store) SetFlag(name, value string) error {
	_, err := s.db.Exec(`INSERT INTO flags (name, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (name) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, name, value, stamp(time.Now()))
	return err
}

// Flag reads what SetFlag kept under name, and when; empty when nothing was.
func (s *Store) Flag(name string) (string, time.Time, error) {
	var value, at string
	err := s.db.QueryRow(`SELECT value, updated_at FROM flags WHERE name = ?`, name).Scan(&value, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return "", time.Time{}, nil
	}
	return value, parse(at), err
}
