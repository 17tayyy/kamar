package store

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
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
	return many(s.db, `SELECT path, sha, content, updated_at, machine FROM brain_files ORDER BY path`, func(row scanner) (BrainFile, error) {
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
	err := s.db.QueryRow(`SELECT path, sha, content, updated_at, machine FROM brain_files WHERE path = ?`, path).Scan(&f.Path, &f.Sha, &f.Content, &at, &f.Machine)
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
	return many(s.db, `SELECT h.seq, h.path, h.sha, h.base, h.content, h.at, h.machine, h.op FROM brain_history h
		WHERE h.seq > ? AND h.seq = (SELECT MAX(seq) FROM brain_history WHERE path = h.path)
		ORDER BY h.seq LIMIT ?`, func(row scanner) (BrainChange, error) {
		return scanChange(row)
	}, since, limit)
}

// BrainVersions are the versions of one file, newest first.
func (s *Store) BrainVersions(path string, limit int) ([]BrainChange, error) {
	return many(s.db, `SELECT seq, path, sha, base, content, at, machine, op FROM brain_history WHERE path = ? ORDER BY seq DESC LIMIT ?`,
		func(row scanner) (BrainChange, error) { return scanChange(row) }, path, limit)
}

// BrainVersion is one version of a file, by its number.
func (s *Store) BrainVersion(seq int64) (BrainChange, error) {
	c, err := scanChange(s.db.QueryRow(`SELECT seq, path, sha, base, content, at, machine, op FROM brain_history WHERE seq = ?`, seq))
	if errors.Is(err, sql.ErrNoRows) {
		return c, fmt.Errorf("%w: version %d", ErrNotFound, seq)
	}
	return c, err
}

// BrainLog is the brain's versions, newest first, older than before when it is not 0.
func (s *Store) BrainLog(limit int, before int64) ([]BrainChange, error) {
	if before <= 0 {
		before = 1 << 62
	}
	return many(s.db, `SELECT seq, path, sha, base, content, at, machine, op FROM brain_history WHERE seq < ? ORDER BY seq DESC LIMIT ?`,
		func(row scanner) (BrainChange, error) { return scanChange(row) }, before, limit)
}

// BrainSince is the brain's versions made after a moment, newest first.
func (s *Store) BrainSince(after time.Time) ([]BrainChange, error) {
	return many(s.db, `SELECT seq, path, sha, base, content, at, machine, op FROM brain_history WHERE at > ? ORDER BY seq DESC`,
		func(row scanner) (BrainChange, error) { return scanChange(row) }, stamp(after))
}

// BrainOp is the versions an operation wrote, in order.
func (s *Store) BrainOp(op string) ([]BrainChange, error) {
	return many(s.db, `SELECT seq, path, sha, base, content, at, machine, op FROM brain_history WHERE op = ? ORDER BY seq`,
		func(row scanner) (BrainChange, error) { return scanChange(row) }, op)
}

// BrainPrevious is the version of a file before v, if it had one.
func (s *Store) BrainPrevious(v BrainChange) (BrainChange, bool, error) {
	c, err := scanChange(s.db.QueryRow(`SELECT seq, path, sha, base, content, at, machine, op FROM brain_history
		WHERE path = ? AND seq < ? ORDER BY seq DESC LIMIT 1`, v.Path, v.Seq))
	if errors.Is(err, sql.ErrNoRows) {
		return c, false, nil
	}
	return c, err == nil, err
}

// BrainLatest is the number of the latest version of a file, whether it is there or was removed.
func (s *Store) BrainLatest(path string) (int64, error) {
	var seq sql.NullInt64
	err := s.db.QueryRow(`SELECT MAX(seq) FROM brain_history WHERE path = ?`, path).Scan(&seq)
	return seq.Int64, err
}

// BrainCursor is the number of the latest version of any file, where a computer that has all of them stands.
func (s *Store) BrainCursor() (int64, error) {
	var seq sql.NullInt64
	err := s.db.QueryRow(`SELECT MAX(seq) FROM brain_history`).Scan(&seq)
	return seq.Int64, err
}

func scanChange(row scanner) (BrainChange, error) {
	var c BrainChange
	var at string
	err := row.Scan(&c.Seq, &c.Path, &c.Sha, &c.Base, &c.Content, &at, &c.Machine, &c.Op)
	c.At = parse(at)
	return c, err
}
