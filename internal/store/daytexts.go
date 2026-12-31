package store

import (
	"encoding/json"
	"time"
)

// SetDayText keeps what an agent wrote of a day of the history, such as 2026-01-31, in the place of what it had.
func (s *Store) SetDayText(day string, text json.RawMessage, at time.Time) error {
	_, err := s.db.Exec(`INSERT INTO day_texts (day, text, at) VALUES (?, ?, ?)
		ON CONFLICT(day) DO UPDATE SET text = excluded.text, at = excluded.at`, day, string(text), nano(at))
	return err
}

// DayTexts is what an agent wrote of each day from one to another, both in them, by day.
func (s *Store) DayTexts(from, to string) (map[string]json.RawMessage, error) {
	type written struct{ day, text string }
	all, err := many(s.read, `SELECT day, text FROM day_texts WHERE day >= ? AND day <= ?`, func(row scanner) (written, error) {
		var w written
		return w, row.Scan(&w.day, &w.text)
	}, from, to)
	out := map[string]json.RawMessage{}
	for _, w := range all {
		out[w.day] = json.RawMessage(w.text)
	}
	return out, err
}
