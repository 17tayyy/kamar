package store

import (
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
	var now string
	err = tx.QueryRow(`SELECT sha FROM brain_files WHERE path = ?`, path).Scan(&now)
	if errors.Is(err, sql.ErrNoRows) {
		now, err = "", nil
	}
	if err != nil {
		return "", err
	}
	sha := ""
	if content != nil {
		sha = Sha(content)
	}
	if now == sha {
		return sha, nil
	}
	if now != base {
		return now, ErrConflict
	}
	at := stamp(time.Now())
	if content == nil {
		_, err = tx.Exec(`DELETE FROM brain_files WHERE path = ?`, path)
		content = []byte{}
	} else {
		_, err = tx.Exec(`INSERT INTO brain_files (path, sha, content, updated_at, machine) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(path) DO UPDATE SET sha = excluded.sha, content = excluded.content, updated_at = excluded.updated_at, machine = excluded.machine`,
			path, sha, content, at, machine)
	}
	if err != nil {
		return "", err
	}
	if _, err := tx.Exec(`INSERT INTO brain_history (path, sha, base, content, at, machine, op) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		path, sha, base, content, at, machine, op); err != nil {
		return "", err
	}
	return sha, tx.Commit()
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
