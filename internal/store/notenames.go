package store

import "time"

// NoteName is the short name of the note at Path, given for the version Seq of it. Sha is the last version looked at, and
// Tries how many times it could not be given one, when Name is empty.
type NoteName struct {
	Path  string
	Name  string
	Seq   int64
	Sha   string
	Tries int
}

// NoteNames are the short names of the notes, by path.
func (s *Store) NoteNames() (map[string]NoteName, error) {
	all, err := many(s.read, `SELECT path, name, seq, sha, tries FROM note_names`, func(row scanner) (NoteName, error) {
		var n NoteName
		return n, row.Scan(&n.Path, &n.Name, &n.Seq, &n.Sha, &n.Tries)
	})
	out := make(map[string]NoteName, len(all))
	for _, n := range all {
		out[n.Path] = n
	}
	return out, err
}

// SetNoteNames keeps the names of some notes, and forgets those of the notes at gone.
func (s *Store) SetNoteNames(names []NoteName, gone ...string) error {
	if len(names)+len(gone) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, p := range gone {
		if _, err := tx.Exec(`DELETE FROM note_names WHERE path = ?`, p); err != nil {
			return err
		}
	}
	at := time.Now().UTC().Format(time.RFC3339Nano)
	for _, n := range names {
		if _, err := tx.Exec(`INSERT INTO note_names (path, name, seq, sha, tries, at) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (path) DO UPDATE SET name = excluded.name, seq = excluded.seq, sha = excluded.sha, tries = excluded.tries, at = excluded.at`,
			n.Path, n.Name, n.Seq, n.Sha, n.Tries, at); err != nil {
			return err
		}
	}
	return tx.Commit()
}
