package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// Marks are what the user did with what the inbox shows, by its key: the ones read and the ones taken off it. They
// are the same on every device.
type Marks struct {
	Read []string `json:"read"`
	Gone []string `json:"gone"`
}

// MarkChange is what to mark in the inbox: keys read or unread, taken off or put back.
type MarkChange struct {
	Read   []string `json:"read,omitempty"`
	Unread []string `json:"unread,omitempty"`
	Gone   []string `json:"gone,omitempty"`
	Back   []string `json:"back,omitempty"`
}

const (
	// MarksKept is how long the marks of notices last: a bit longer than the week of notices the inbox shows.
	MarksKept = 8 * 24 * time.Hour
	// KeptMarks is how many marks of each kind of what waits for the user stay, the newest, and KeptAlone those of the
	// pull requests merged alone, more than the merged ones the inbox reads.
	KeptMarks = 500
	KeptAlone = 1000
)

// MarkRule is how long the marks of a kind stay, or how many of them, the newest.
type MarkRule struct {
	For  time.Duration
	Keep int
}

// MarkRules has every kind of mark, what its key starts with up to the first ":", with what stays of it. A mark of
// another kind is not kept: a new one says here what stays of it.
var MarkRules = map[string]MarkRule{
	"notice":    {For: MarksKept},
	"alone":     {Keep: KeptAlone},
	"ask":       {Keep: KeptMarks},
	"task":      {Keep: KeptMarks},
	"scheduled": {Keep: KeptMarks},
	"proposal":  {Keep: KeptMarks},
	"chat":      {Keep: KeptMarks},
	"decisions": {Keep: KeptMarks},
	"setup":     {Keep: KeptMarks},
	"pull":      {Keep: KeptMarks},
}

// ErrMark is a mark of a kind MarkRules does not have.
var ErrMark = errors.New("the inbox has no such kind of mark")

// Marks reads the inbox's marks.
func (s *Store) Marks() (Marks, error) {
	m := Marks{Read: []string{}, Gone: []string{}}
	rows, err := s.read.Query(`SELECT key, read, gone FROM inbox_marks ORDER BY at, key`)
	if err != nil {
		return m, err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var read, gone bool
		if err := rows.Scan(&key, &read, &gone); err != nil {
			return m, err
		}
		if read {
			m.Read = append(m.Read, key)
		}
		if gone {
			m.Gone = append(m.Gone, key)
		}
	}
	return m, rows.Err()
}

// Mark keeps a change to the inbox's marks, and forgets those of each kind its rule says and all of a kind with none.
func (s *Store) Mark(c MarkChange, now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	at := stamp(now)
	set := func(keys []string, column string, value bool) error {
		for _, key := range keys {
			if key == "" {
				continue
			}
			if kind, _, ok := strings.Cut(key, ":"); !ok || MarkRules[kind] == (MarkRule{}) {
				return fmt.Errorf("%w: %s", ErrMark, key)
			}
			if _, err := tx.Exec(`INSERT INTO inbox_marks (key, `+column+`, at) VALUES (?, ?, ?)
				ON CONFLICT (key) DO UPDATE SET `+column+` = excluded.`+column+`, at = excluded.at`, key, value, at); err != nil {
				return err
			}
		}
		return nil
	}
	for _, step := range []struct {
		keys   []string
		column string
		value  bool
	}{{c.Read, "read", true}, {c.Unread, "read", false}, {c.Gone, "gone", true}, {c.Back, "gone", false}} {
		if err := set(step.keys, step.column, step.value); err != nil {
			return err
		}
	}
	kinds, err := json.Marshal(slices.Collect(maps.Keys(MarkRules)))
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM inbox_marks WHERE substr(key, 1, instr(key, ':') - 1) NOT IN (SELECT value FROM json_each(?))`, string(kinds)); err != nil {
		return err
	}
	for kind, rule := range MarkRules {
		start := kind + ":"
		if rule.For > 0 {
			_, err = tx.Exec(`DELETE FROM inbox_marks WHERE substr(key, 1, ?) = ? AND at < ?`, len(start), start, stamp(now.Add(-rule.For)))
		} else {
			_, err = tx.Exec(`DELETE FROM inbox_marks WHERE substr(key, 1, ?) = ? AND key NOT IN
				(SELECT key FROM inbox_marks WHERE substr(key, 1, ?) = ? ORDER BY at DESC, key LIMIT ?)`, len(start), start, len(start), start, rule.Keep)
		}
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
