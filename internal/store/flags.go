package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"
)

// SetPaused pauses the queue, so that no queued task starts until it is resumed, or resumes it. The running tasks
// go on either way.
func (s *Store) SetPaused(paused bool) error { return s.PauseFor(paused, "") }

// PauseFor pauses the queue, or resumes it, saying why it is paused.
func (s *Store) PauseFor(paused bool, why string) error {
	value := "0"
	if paused {
		value = "1"
	} else {
		why = ""
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := stamp(time.Now())
	for name, v := range map[string]string{"paused": value, "paused_why": why} {
		if _, err := tx.Exec(`INSERT INTO flags (name, value, updated_at) VALUES (?, ?, ?)
			ON CONFLICT (name) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, name, v, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// PausedWhy is why the queue is paused, when whoever paused it said.
func (s *Store) PausedWhy() (string, error) {
	why, _, err := s.Flag("paused_why")
	return why, err
}

// Paused reports whether the queue is paused, and since when.
func (s *Store) Paused() (bool, time.Time, error) {
	var value, at string
	err := s.read.QueryRow(`SELECT value, updated_at FROM flags WHERE name = 'paused'`).Scan(&value, &at)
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
	err := s.read.QueryRow(`SELECT value, updated_at FROM flags WHERE name = ?`, name).Scan(&value, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return "", time.Time{}, nil
	}
	return value, parse(at), err
}

// FlagsWith reads every value SetFlag kept under a name that starts with prefix, by the rest of its name; those set
// empty are left out.
func (s *Store) FlagsWith(prefix string) (map[string]string, error) {
	rows, err := s.read.Query(`SELECT name, value FROM flags WHERE substr(name, 1, ?) = ? AND value != ''`, len(prefix), prefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var name, value string
		if err := rows.Scan(&name, &value); err != nil {
			return nil, err
		}
		out[name[len(prefix):]] = value
	}
	return out, rows.Err()
}

// FlagAt is a flag as SetFlag last kept it: the rest of its name after a prefix, its value, and when.
type FlagAt struct {
	Name  string
	Value string
	At    time.Time
}

// FlagsBetween reads the flags under a name that starts with prefix that SetFlag last kept after after and no later
// than until, oldest first; those set empty are left out.
func (s *Store) FlagsBetween(prefix string, after, until time.Time) ([]FlagAt, error) {
	rows, err := s.read.Query(`SELECT name, value, updated_at FROM flags WHERE substr(name, 1, ?) = ? AND value != ''`, len(prefix), prefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FlagAt
	for rows.Next() {
		var name, value, at string
		if err := rows.Scan(&name, &value, &at); err != nil {
			return nil, err
		}
		if t := parse(at); t.After(after) && !t.After(until) {
			out = append(out, FlagAt{Name: name[len(prefix):], Value: value, At: t})
		}
	}
	slices.SortStableFunc(out, func(a, b FlagAt) int { return a.At.Compare(b.At) })
	return out, rows.Err()
}

// BranchCI is how GitHub Actions went on the latest pushes to a repository's main branch, as kamar last read them.
// State is "passing", "failing" or "running"; Since is when it started failing, or when it last passed.
type BranchCI struct {
	Branch   string    `json:"branch"`
	State    string    `json:"state"`
	Workflow string    `json:"workflow,omitempty"`
	URL      string    `json:"url,omitempty"`
	Since    time.Time `json:"since"`
	Read     time.Time `json:"read"`
	// Green is the newest commit of the branch whose runs all passed, and GreenAt when its last run ended.
	Green   string    `json:"green,omitempty"`
	GreenAt time.Time `json:"green_at,omitzero"`
}

// SetBranchCI keeps how the CI of a repository's main branch went, or forgets it with nil.
func (s *Store) SetBranchCI(repo string, ci *BranchCI) error {
	value := ""
	if ci != nil {
		b, err := json.Marshal(ci)
		if err != nil {
			return err
		}
		value = string(b)
	}
	return s.SetFlag("ci:"+repo, value)
}

// BranchCIOf is what SetBranchCI kept of a repository, and whether it kept anything.
func (s *Store) BranchCIOf(repo string) (BranchCI, bool, error) {
	value, _, err := s.Flag("ci:" + repo)
	if err != nil || value == "" {
		return BranchCI{}, false, err
	}
	var ci BranchCI
	if err := json.Unmarshal([]byte(value), &ci); err != nil {
		return BranchCI{}, false, nil
	}
	return ci, true, nil
}

// HoldServer has kamar's server start no task of its own while why is not empty, as while it waits to update itself; the user's computers go on taking theirs. An empty why lets the server go on.
func (s *Store) HoldServer(why string) error { return s.SetFlag(serverHold, why) }

// ServerHeld says whether kamar's server starts nothing of its own now, since when, and why.
func (s *Store) ServerHeld() (bool, time.Time, string, error) {
	why, at, err := s.Flag(serverHold)
	if err != nil || why == "" {
		return false, time.Time{}, "", err
	}
	return true, at, why, nil
}

const serverHold = "server_hold"

// RunningHere is how many tasks run on kamar's server itself, which stopping kamar serve cuts; those of the user's
// computers go on there.
func (s *Store) RunningHere() (int, error) {
	var n int
	err := s.read.QueryRow(`SELECT COUNT(*) FROM tasks WHERE worker = '' AND state = ?`, Running).Scan(&n)
	return n, err
}
