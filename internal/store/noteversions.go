package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

// NoteVersion is a version of a note of the brain without its text: Sha is empty when it removed the note, Name is what
// links called it and Title what the user reads, and Text and Bare tell its text from any other, Bare whatever notes its
// links name.
type NoteVersion struct {
	Seq     int64
	Path    string
	Sha     string
	At      time.Time
	Machine string
	Op      string
	Name    string
	Title   string
	Text    string
	Bare    string
}

// NoteVersions are the versions of notes kept after one, in the order they were made.
func (s *Store) NoteVersions(after int64) ([]NoteVersion, error) {
	return many(s.read, `SELECT seq, path, sha, at, machine, op, name, title, text, bare FROM note_versions WHERE seq > ? ORDER BY seq`, func(row scanner) (NoteVersion, error) {
		var v NoteVersion
		var at string
		err := row.Scan(&v.Seq, &v.Path, &v.Sha, &at, &v.Machine, &v.Op, &v.Name, &v.Title, &v.Text, &v.Bare)
		v.At = parse(at)
		return v, err
	}, after)
}

// LastNoteVersion is the number of the latest version AddNoteVersions kept, 0 before the first.
func (s *Store) LastNoteVersion() (int64, error) {
	var seq sql.NullInt64
	err := s.read.QueryRow(`SELECT MAX(seq) FROM note_versions`).Scan(&seq)
	return seq.Int64, err
}

// AddNoteVersions keeps versions of notes; one it has already stays as it is.
func (s *Store) AddNoteVersions(vs []NoteVersion) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, v := range vs {
		if _, err := tx.Exec(`INSERT INTO note_versions (seq, path, sha, at, machine, op, name, title, text, bare) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (seq) DO NOTHING`, v.Seq, v.Path, v.Sha, stamp(v.At), v.Machine, v.Op, v.Name, v.Title, v.Text, v.Bare); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ShelfVersions are up to limit versions of the markdown files on the brain's shelves made after one, with their
// content, in order; the indexes of the shelves, which every change of a note writes again, are left out.
func (s *Store) ShelfVersions(after int64, limit int) ([]BrainChange, error) {
	return many(s.read, `SELECT seq, path, sha, base, content, at, machine, op FROM brain_history WHERE seq > ?
		AND (path LIKE 'me/%.md' OR path LIKE 'projects/%.md') AND path NOT LIKE '%/MEMORY.md' ORDER BY seq LIMIT ?`,
		func(row scanner) (BrainChange, error) { return scanChange(row) }, after, limit)
}

// NoteMarksVersion changes whenever the marks of a task are kept or taken away.
func (s *Store) NoteMarksVersion() (string, error) {
	var last, n int64
	err := s.read.QueryRow(`SELECT IFNULL(MAX(seq), 0), COUNT(*) FROM note_marks`).Scan(&last, &n)
	return fmt.Sprintf("%d/%d", last, n), err
}

// NotesInHand are the paths of the notes the tasks that go on now were given, by the task: those that run and those that
// wait to go on, which leave their marks only once they end.
func (s *Store) NotesInHand() (map[string][]string, error) {
	type given struct{ task, received string }
	rows, err := many(s.read, `SELECT id, COALESCE(CASE WHEN json_valid(report) THEN json_extract(report, '$.Received') END, '') FROM tasks
		WHERE state IN (?, ?, ?) AND report != ''`, func(row scanner) (given, error) {
		var g given
		return g, row.Scan(&g.task, &g.received)
	}, Queued, Running, Waiting)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, g := range rows {
		var r struct {
			Block []string `json:"block"`
			Files []string `json:"files"`
		}
		if g.received == "" || json.Unmarshal([]byte(g.received), &r) != nil {
			continue
		}
		paths := slices.Concat(r.Block, r.Files)
		slices.Sort(paths)
		out[g.task] = slices.Compact(paths)
	}
	return out, nil
}

// GivenNotes are what the report of a task says of the notes of the brain it was given, as the factory wrote them: which,
// and what its agent said of each. Both are empty for a task with neither, as those of before kamar kept it.
func (s *Store) GivenNotes(task string) (received, served string, err error) {
	err = s.read.QueryRow(`SELECT COALESCE(json_extract(r, '$.Received'), ''), COALESCE(json_extract(r, '$.Served'), '')
		FROM (SELECT CASE WHEN json_valid(report) THEN report ELSE '{}' END AS r FROM tasks WHERE id = ?)`, task).Scan(&received, &served)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return received, served, err
}

// NoteReadsOf are the reads of the notes at these paths, the oldest first.
func (s *Store) NoteReadsOf(paths []string) ([]NoteRead, error) {
	return many(s.read, `SELECT at, path, via, prompted FROM note_reads WHERE path IN (SELECT value FROM json_each(?)) ORDER BY at, seq`, func(row scanner) (NoteRead, error) {
		var r NoteRead
		var at string
		err := row.Scan(&at, &r.Path, &r.Via, &r.Prompted)
		r.At = parse(at)
		return r, err
	}, jsonList(paths))
}

// NotedAnswer is an answer to a decision of a pull request with the items of the proposal of its note, and when that was
// decided.
type NotedAnswer struct {
	PullAnswer
	Items   []Item
	Decided time.Time
}

// NotedAnswers are the answers whose proposal of a note was decided, the oldest first.
func (s *Store) NotedAnswers() ([]NotedAnswer, error) {
	return many(s.read, `SELECT a.repo, a.number, a.id, a.what, a.instead, a.by_kamar, p.items, p.decided_at FROM pull_answers a
		JOIN proposals p ON p.id = a.proposal WHERE a.proposal != '' AND p.decided_at != '' ORDER BY p.decided_at, a.repo, a.number, a.id`, func(row scanner) (NotedAnswer, error) {
		var a NotedAnswer
		var items, at string
		if err := row.Scan(&a.Repo, &a.Number, &a.ID, &a.What, &a.Instead, &a.ByKamar, &items, &at); err != nil {
			return a, err
		}
		a.Decided = parse(at)
		return a, json.Unmarshal([]byte(items), &a.Items)
	})
}
