package store

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// The brain is kept as files by path, as the notes are on each of the user's computers: each file's latest version,
// and every version it had, which nothing deletes, so that any change can be undone.

// BrainFile is a file of the brain: a note or the index of a shelf, by its path in the brain, such as
// projects/kamar/servidor.md.
type BrainFile struct {
	Path    string
	Sha     string
	Content []byte
	Updated time.Time
	Machine string
}

// BrainChange is a version of a file, in the order they were made: Sha is empty for a file that was removed.
type BrainChange struct {
	Seq     int64
	Path    string
	Sha     string
	Base    string
	Content []byte
	At      time.Time
	Machine string
	Op      string
}

// ErrConflict is how PutBrain says the file changed since the version the writer started from.
var ErrConflict = errors.New("the file changed since")

// Sha is how the brain names a version of a file's content.
func Sha(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// BrainFiles are the brain's files as they are now, by path.
func (s *Store) BrainFiles() ([]BrainFile, error) {
	return many(s.read, `SELECT path, sha, content, updated_at, machine FROM brain_files ORDER BY path`, func(row scanner) (BrainFile, error) {
		var f BrainFile
		var at string
		err := row.Scan(&f.Path, &f.Sha, &f.Content, &at, &f.Machine)
		f.Updated = parse(at)
		return f, err
	})
}

// BrainFile is one file of the brain as it is now, or ErrNotFound.
func (s *Store) BrainFile(path string) (BrainFile, error) {
	var f BrainFile
	var at string
	err := s.read.QueryRow(`SELECT path, sha, content, updated_at, machine FROM brain_files WHERE path = ?`, path).Scan(&f.Path, &f.Sha, &f.Content, &at, &f.Machine)
	if errors.Is(err, sql.ErrNoRows) {
		return f, fmt.Errorf("%w: %s", ErrNotFound, path)
	}
	f.Updated = parse(at)
	return f, err
}

// PutBrain writes a file of the brain, or removes it when content is nil, as a version that starts from base, the
// version the writer read; empty base for a file that did not exist. When the file is now another version, it
// writes nothing and returns ErrConflict with the version it is. machine says who wrote it, and op what for.
func (s *Store) PutBrain(path string, content []byte, base, machine, op string) (string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	sha, conflict, err := putBrain(tx, BrainWrite{Path: path, Base: base, Content: content}, stamp(time.Now()), machine, op)
	if err != nil {
		return "", err
	}
	if conflict {
		return sha, ErrConflict
	}
	if err := followNotes(tx, []BrainWrite{{Path: path, Base: base, Content: content}}, ""); err != nil {
		return "", err
	}
	return sha, tx.Commit()
}

// BrainWrite is a file an operation writes: Content nil removes it, and Base is the version the writer read.
type BrainWrite struct {
	Path    string
	Base    string
	Content []byte
}

// NewOp names an operation that writes several files at once, so that they show and undo as one: what it does,
// and an id of its own.
func NewOp(kind string) string {
	raw := make([]byte, 6)
	rand.Read(raw)
	return kind + ":" + hex.EncodeToString(raw)
}

// ApplyBrain writes files as one operation, all of them or none: when any changed since its base, it writes
// nothing and returns the paths that did.
func (s *Store) ApplyBrain(writes []BrainWrite, machine, op string) ([]string, error) {
	return s.applyBrain(writes, machine, op, nil)
}

// ApplyBrainHeld is ApplyBrain for a note at path that goes back to what it said while the correction with the id held
// held, or none when it is 0: that is the one it has then, wherever the writes leave it.
func (s *Store) ApplyBrainHeld(writes []BrainWrite, machine, op, path string, held int64) ([]string, error) {
	return s.applyBrainSettled(writes, machine, op, path, func(tx *sql.Tx) error {
		written, made := filesOf(writes)
		content := written[path]
		if content == nil {
			content = written[wentTo(path, made)]
		}
		return settle(tx, path, held, content)
	})
}

// applyBrain is ApplyBrain with then, when set, in the same transaction once the files are written: its error writes
// nothing.
func (s *Store) applyBrain(writes []BrainWrite, machine, op string, then func(*sql.Tx) error) ([]string, error) {
	return s.applyBrainSettled(writes, machine, op, "", then)
}

// applyBrainSettled is applyBrain when then leaves the note at the path settled with the words it is to have.
func (s *Store) applyBrainSettled(writes []BrainWrite, machine, op, settled string, then func(*sql.Tx) error) ([]string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	at := stamp(time.Now())
	var conflicts []string
	for _, w := range writes {
		_, conflict, err := putBrain(tx, w, at, machine, op)
		if err != nil {
			return nil, err
		}
		if conflict {
			conflicts = append(conflicts, w.Path)
		}
	}
	if len(conflicts) > 0 {
		return conflicts, nil
	}
	if then != nil {
		if err := then(tx); err != nil {
			return nil, err
		}
	}
	if err := followNotes(tx, writes, settled); err != nil {
		return nil, err
	}
	if strings.HasPrefix(op, "undo:") {
		if err := settleUndone(tx, writes); err != nil {
			return nil, err
		}
	}
	return nil, tx.Commit()
}

// putBrain writes one file in tx, unless it is now a version other than the write's base: then it says so, with
// the version it is.
func putBrain(tx *sql.Tx, w BrainWrite, at, machine, op string) (string, bool, error) {
	var now string
	err := tx.QueryRow(`SELECT sha FROM brain_files WHERE path = ?`, w.Path).Scan(&now)
	if errors.Is(err, sql.ErrNoRows) {
		now, err = "", nil
	}
	if err != nil {
		return "", false, err
	}
	content, sha := w.Content, ""
	if content != nil {
		sha = Sha(content)
	}
	if now == sha {
		return sha, false, nil
	}
	if now != w.Base {
		return now, true, nil
	}
	if content == nil {
		_, err = tx.Exec(`DELETE FROM brain_files WHERE path = ?`, w.Path)
		content = []byte{}
	} else {
		_, err = tx.Exec(`INSERT INTO brain_files (path, sha, content, updated_at, machine) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(path) DO UPDATE SET sha = excluded.sha, content = excluded.content, updated_at = excluded.updated_at, machine = excluded.machine`,
			w.Path, sha, content, at, machine)
	}
	if err != nil {
		return "", false, err
	}
	if _, err := tx.Exec(`INSERT INTO brain_history (path, sha, base, content, at, machine, op) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		w.Path, sha, w.Base, content, at, machine, op); err != nil {
		return "", false, err
	}
	return sha, false, nil
}

// BrainChanges are the versions made after since, oldest first, up to limit: the latest of each file, for a
// computer to catch up with.
func (s *Store) BrainChanges(since int64, limit int) ([]BrainChange, error) {
	return many(s.read, `SELECT h.seq, h.path, h.sha, h.base, h.content, h.at, h.machine, h.op FROM brain_history h
		WHERE h.seq > ? AND h.seq = (SELECT MAX(seq) FROM brain_history WHERE path = h.path)
		ORDER BY h.seq LIMIT ?`, func(row scanner) (BrainChange, error) {
		return scanChange(row)
	}, since, limit)
}

// BrainVersions are the versions of one file, newest first.
func (s *Store) BrainVersions(path string, limit int) ([]BrainChange, error) {
	return many(s.read, `SELECT seq, path, sha, base, content, at, machine, op FROM brain_history WHERE path = ? ORDER BY seq DESC LIMIT ?`,
		func(row scanner) (BrainChange, error) { return scanChange(row) }, path, limit)
}

// BrainVersion is one version of a file, by its number.
func (s *Store) BrainVersion(seq int64) (BrainChange, error) {
	c, err := scanChange(s.read.QueryRow(`SELECT seq, path, sha, base, content, at, machine, op FROM brain_history WHERE seq = ?`, seq))
	if errors.Is(err, sql.ErrNoRows) {
		return c, fmt.Errorf("%w: version %d", ErrNotFound, seq)
	}
	return c, err
}

// BrainAs is the last version of a file that was sha.
func (s *Store) BrainAs(path, sha string) (BrainChange, error) {
	c, err := scanChange(s.read.QueryRow(`SELECT seq, path, sha, base, content, at, machine, op FROM brain_history
		WHERE path = ? AND sha = ? AND sha != '' ORDER BY seq DESC LIMIT 1`, path, sha))
	if errors.Is(err, sql.ErrNoRows) {
		return c, fmt.Errorf("%w: version %s of %s", ErrNotFound, sha, path)
	}
	return c, err
}

// BrainLog is the brain's versions, newest first, older than before when it is not 0.
func (s *Store) BrainLog(limit int, before int64) ([]BrainChange, error) {
	if before <= 0 {
		before = 1 << 62
	}
	return many(s.read, `SELECT seq, path, sha, base, content, at, machine, op FROM brain_history WHERE seq < ? ORDER BY seq DESC LIMIT ?`,
		func(row scanner) (BrainChange, error) { return scanChange(row) }, before, limit)
}

// BrainSince is the brain's versions made after a moment, newest first.
func (s *Store) BrainSince(after time.Time) ([]BrainChange, error) {
	return many(s.read, `SELECT seq, path, sha, base, content, at, machine, op FROM brain_history WHERE at > ? ORDER BY seq DESC`,
		func(row scanner) (BrainChange, error) { return scanChange(row) }, stamp(after))
}

// BrainOp is the versions an operation wrote, in order.
func (s *Store) BrainOp(op string) ([]BrainChange, error) {
	return many(s.read, `SELECT seq, path, sha, base, content, at, machine, op FROM brain_history WHERE op = ? ORDER BY seq`,
		func(row scanner) (BrainChange, error) { return scanChange(row) }, op)
}

// BrainPrevious is the version of a file before v, if it had one.
func (s *Store) BrainPrevious(v BrainChange) (BrainChange, bool, error) {
	c, err := scanChange(s.read.QueryRow(`SELECT seq, path, sha, base, content, at, machine, op FROM brain_history
		WHERE path = ? AND seq < ? ORDER BY seq DESC LIMIT 1`, v.Path, v.Seq))
	if errors.Is(err, sql.ErrNoRows) {
		return c, false, nil
	}
	return c, err == nil, err
}

// BrainLatest is the number of the latest version of a file, whether it is there or was removed.
func (s *Store) BrainLatest(path string) (int64, error) {
	var seq sql.NullInt64
	err := s.read.QueryRow(`SELECT MAX(seq) FROM brain_history WHERE path = ?`, path).Scan(&seq)
	return seq.Int64, err
}

// BrainCursor is the number of the latest version of any file, where a computer that has all of them stands.
func (s *Store) BrainCursor() (int64, error) {
	var seq sql.NullInt64
	err := s.read.QueryRow(`SELECT MAX(seq) FROM brain_history`).Scan(&seq)
	return seq.Int64, err
}

// BrainBorn is when kamar first kept each file of the brain at its path.
func (s *Store) BrainBorn() (map[string]time.Time, error) {
	rows, err := s.read.Query(`SELECT path, MIN(at) FROM brain_history GROUP BY path`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]time.Time{}
	for rows.Next() {
		var p, at string
		if err := rows.Scan(&p, &at); err != nil {
			return nil, err
		}
		out[p] = parse(at)
	}
	return out, rows.Err()
}

// NoteUseFrom is when kamar began to keep what tasks and sessions did with the notes: its oldest mark or read, zero
// before the first.
func (s *Store) NoteUseFrom() (time.Time, error) {
	var marks, reads sql.NullString
	if err := s.read.QueryRow(`SELECT (SELECT MIN(at) FROM note_marks), (SELECT MIN(at) FROM note_reads)`).Scan(&marks, &reads); err != nil {
		return time.Time{}, err
	}
	var from time.Time
	for _, v := range []sql.NullString{marks, reads} {
		if at := parse(v.String); v.Valid && !at.IsZero() && (from.IsZero() || at.Before(from)) {
			from = at
		}
	}
	return from, nil
}

func scanChange(row scanner) (BrainChange, error) {
	var c BrainChange
	var at string
	err := row.Scan(&c.Seq, &c.Path, &c.Sha, &c.Base, &c.Content, &at, &c.Machine, &c.Op)
	c.At = parse(at)
	return c, err
}

// NoteRead is a note of the brain a session of the user read: when, its path, how it had reached the session and
// whether the hook of the user's messages had given it before. Nothing of what the session said is kept.
type NoteRead struct {
	At       time.Time
	Path     string
	Via      string
	Prompted bool
}

// AddNoteReads keeps the notes a session read.
func (s *Store) AddNoteReads(reads []NoteRead) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	for _, r := range reads {
		if _, err := tx.Exec(`INSERT INTO note_reads (at, path, via, prompted) VALUES (?, ?, ?, ?)`, stamp(r.At), r.Path, r.Via, r.Prompted); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// NoteReads are the notes the sessions read since a time, the oldest first.
func (s *Store) NoteReads(since time.Time) ([]NoteRead, error) {
	rows, err := s.read.Query(`SELECT at, path, via, prompted FROM note_reads WHERE at >= ? ORDER BY at, seq`, stamp(since))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []NoteRead
	for rows.Next() {
		var r NoteRead
		var at string
		if err := rows.Scan(&at, &r.Path, &r.Via, &r.Prompted); err != nil {
			return nil, err
		}
		r.At = parse(at)
		out = append(out, r)
	}
	return out, rows.Err()
}

// NoteMark is something a task said or showed of a note of the brain, by path: that its agent was given it (shown),
// that it helped, went unused or confused the agent, as the agent said when it ended, or that a finding of its
// reviewer repeated it (repeated); with why, when it was said.
type NoteMark struct {
	Task string
	At   time.Time
	Path string
	Kind string
	Why  string
}

// SetNoteMarks keeps the marks of a task, in place of those it had.
func (s *Store) SetNoteMarks(task string, marks []NoteMark) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM note_marks WHERE task = ?`, task); err != nil {
		return err
	}
	for _, m := range marks {
		if _, err := tx.Exec(`INSERT INTO note_marks (task, at, path, kind, why) VALUES (?, ?, ?, ?, ?)`, task, stamp(m.At), m.Path, m.Kind, m.Why); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// NoteMarks are the marks of every task since a time, the oldest first.
func (s *Store) NoteMarks(since time.Time) ([]NoteMark, error) {
	return many(s.read, `SELECT task, at, path, kind, why FROM note_marks WHERE at >= ? ORDER BY at, seq`, func(row scanner) (NoteMark, error) {
		var m NoteMark
		var at string
		err := row.Scan(&m.Task, &at, &m.Path, &m.Kind, &m.Why)
		m.At = parse(at)
		return m, err
	}, stamp(since))
}

// NoteUseVersion changes whenever a task's marks or a session's reads are kept.
func (s *Store) NoteUseVersion() (string, error) {
	var marks, reads int64
	err := s.read.QueryRow(`SELECT (SELECT IFNULL(MAX(seq), 0) FROM note_marks), (SELECT IFNULL(MAX(seq), 0) FROM note_reads)`).Scan(&marks, &reads)
	return fmt.Sprintf("%d/%d", marks, reads), err
}
