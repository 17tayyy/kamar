package store

import "time"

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

// MarksKept is how long the marks of notices, the keys that start with NoticeMark, last: a bit longer than the week
// of notices the inbox shows. Of the pull requests merged alone, the keys that start with AloneMark, the newest
// KeptAlone stay, more than the merged ones the inbox reads; of the rest, what waits for the user, the newest KeptMarks.
const (
	MarksKept  = 8 * 24 * time.Hour
	NoticeMark = "notice:"
	AloneMark  = "alone:"
	KeptMarks  = 500
	KeptAlone  = 1000
)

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

// Mark keeps a change to the inbox's marks, and forgets the marks of notices older than MarksKept and the oldest of
// the rest beyond KeptMarks.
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
	if _, err := tx.Exec(`DELETE FROM inbox_marks WHERE substr(key, 1, ?) = ? AND at < ?`, len(NoticeMark), NoticeMark, stamp(now.Add(-MarksKept))); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM inbox_marks WHERE substr(key, 1, ?) = ? AND key NOT IN
		(SELECT key FROM inbox_marks WHERE substr(key, 1, ?) = ? ORDER BY at DESC, key LIMIT ?)`,
		len(AloneMark), AloneMark, len(AloneMark), AloneMark, KeptAlone); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM inbox_marks WHERE substr(key, 1, ?) != ? AND substr(key, 1, ?) != ? AND key NOT IN
		(SELECT key FROM inbox_marks WHERE substr(key, 1, ?) != ? AND substr(key, 1, ?) != ? ORDER BY at DESC, key LIMIT ?)`,
		len(NoticeMark), NoticeMark, len(AloneMark), AloneMark,
		len(NoticeMark), NoticeMark, len(AloneMark), AloneMark, KeptMarks); err != nil {
		return err
	}
	return tx.Commit()
}
