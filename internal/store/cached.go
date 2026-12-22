package store

import (
	"database/sql"
	"errors"
	"time"
)

// Cached is what kamar last read from somewhere slow, such as Linear, kept so that the apps get it at once while
// kamar reads it again.
type Cached struct {
	Value []byte
	Error string
	At    time.Time
}

// Cached is what is kept under key, if anything is.
func (s *Store) Cached(key string) (Cached, bool, error) {
	var c Cached
	var at string
	err := s.read.QueryRow(`SELECT value, error, at FROM cached WHERE key = ?`, key).Scan(&c.Value, &c.Error, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return c, false, nil
	}
	if err != nil {
		return c, false, err
	}
	c.At = parse(at)
	return c, true, nil
}

// SetCached keeps what was read under key.
func (s *Store) SetCached(key string, c Cached) error {
	_, err := s.db.Exec(`INSERT INTO cached (key, value, error, at) VALUES (?, ?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, error = excluded.error, at = excluded.at`, key, c.Value, c.Error, stamp(c.At))
	return err
}

// ForgetCached drops what is kept under key, and under the keys below it, such as issues:linear below issues.
func (s *Store) ForgetCached(key string) error {
	_, err := s.db.Exec(`DELETE FROM cached WHERE key = ? OR substr(key, 1, ?) = ?`, key, len(key)+1, key+":")
	return err
}

// WantCleanup records that a task's worktree and branch can go, its pull request being merged or closed, for the
// computer that ran it to remove them when it next asks for work.
func (s *Store) WantCleanup(id string) error {
	_, err := s.db.Exec(`UPDATE tasks SET cleanup = 'wanted' WHERE id = ? AND cleanup = ''`, id)
	return err
}

// CleanedUp records that a task's worktree and branch are gone.
func (s *Store) CleanedUp(id string) error {
	_, err := s.db.Exec(`UPDATE tasks SET cleanup = 'done' WHERE id = ?`, id)
	return err
}

// TakeLeftovers are the tasks done with, their pull requests merged or closed, that ran on machine, as MachineKey names
// it, before the user moved them to another: the worktrees they left there can go, and from now on count as gone.
func (s *Store) TakeLeftovers(machine string) ([]string, error) {
	return many(s.db, `DELETE FROM task_leftovers WHERE machine = ? AND task IN (SELECT id FROM tasks WHERE cleanup != '') RETURNING task`,
		func(row scanner) (string, error) {
			var id string
			return id, row.Scan(&id)
		}, machine)
}

// TakeCleanups are the tasks a computer ran whose worktrees can go, which from now on count as gone.
func (s *Store) TakeCleanups(machine string) ([]string, error) {
	rows, err := s.read.Query(`SELECT id FROM tasks WHERE cleanup = 'wanted' AND machine = ? LIMIT 50`, machine)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if err := s.CleanedUp(id); err != nil {
			return nil, err
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	left, err := s.TakeLeftovers(machine)
	return append(ids, left...), err
}
