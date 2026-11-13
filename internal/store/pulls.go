package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/17tayyy/kamar/internal/github"
)

// Pull is a pull request kamar follows: the pull request as GitHub has it, the files it touches, the task it came
// from when kamar made it, and the brief written for a person, with the commit that brief read.
type Pull struct {
	Repo     string
	Pull     github.Pull
	Files    []github.File
	TaskID   string
	Brief    json.RawMessage
	BriefSHA string
}

// Stale reports whether the pull request is open and its brief, if any, read another commit than its head.
func (p Pull) Stale() bool { return p.Pull.Open() && p.BriefSHA != p.Pull.HeadSHA }

// SavePull keeps a pull request as GitHub has it now, with its files and task, and leaves its brief as it was.
func (s *Store) SavePull(p Pull) error {
	pull, err := json.Marshal(p.Pull)
	if err != nil {
		return err
	}
	files, err := json.Marshal(nonNilFiles(p.Files))
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO pulls (repo, number, pull, files, task_id, updated_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(repo, number) DO UPDATE SET pull = excluded.pull, files = excluded.files, task_id = excluded.task_id,
			updated_at = excluded.updated_at`,
		p.Repo, p.Pull.Number, string(pull), string(files), p.TaskID, stamp(p.Pull.Updated))
	return err
}

// SetBrief keeps the brief written for a pull request at a commit.
func (s *Store) SetBrief(repo string, number int, sha string, brief json.RawMessage) error {
	res, err := s.db.Exec(`UPDATE pulls SET brief = ?, brief_sha = ? WHERE repo = ? AND number = ?`, string(brief), sha, repo, number)
	return affected(res, err, fmt.Errorf("%s#%d is not followed", repo, number))
}

// GetPull returns one pull request.
func (s *Store) GetPull(repo string, number int) (Pull, error) {
	p, err := scanPull(s.db.QueryRow(`SELECT `+pullColumns+` FROM pulls WHERE repo = ? AND number = ?`, repo, number))
	if errors.Is(err, sql.ErrNoRows) {
		return p, fmt.Errorf("%w: %s#%d", ErrNotFound, repo, number)
	}
	return p, err
}

// Pulls returns the pull requests kamar follows, of one repository or of all when repo is empty, the most recently
// updated first; open only, when asked.
func (s *Store) Pulls(repo string, openOnly bool, limit int) ([]Pull, error) {
	rows, err := s.db.Query(`SELECT `+pullColumns+` FROM pulls WHERE (? = '' OR repo = ?) ORDER BY updated_at DESC LIMIT ?`, repo, repo, limit*4+50)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Pull
	for rows.Next() && len(out) < limit {
		p, err := scanPull(rows)
		if err != nil {
			return nil, err
		}
		if !openOnly || p.Pull.Open() {
			out = append(out, p)
		}
	}
	return out, rows.Err()
}

// Release is a deployment of a repository: its name, such as a tag, the commit it deployed, when, and the merged pull
// requests it was the first to carry.
type Release struct {
	Repo  string
	Name  string
	SHA   string
	At    time.Time
	Pulls []int
}

// SaveRelease keeps a release.
func (s *Store) SaveRelease(r Release) error {
	pulls, err := json.Marshal(nonNilInts(r.Pulls))
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO releases (repo, name, sha, at, pulls) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(repo, name) DO UPDATE SET sha = excluded.sha, at = excluded.at, pulls = excluded.pulls`,
		r.Repo, r.Name, r.SHA, stamp(r.At), string(pulls))
	return err
}

// Releases returns the releases of a repository, or of all when repo is empty, newest first.
func (s *Store) Releases(repo string, limit int) ([]Release, error) {
	rows, err := s.db.Query(`SELECT repo, name, sha, at, pulls FROM releases WHERE (? = '' OR repo = ?) ORDER BY at DESC, name DESC LIMIT ?`, repo, repo, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Release
	for rows.Next() {
		var r Release
		var at, pulls string
		if err := rows.Scan(&r.Repo, &r.Name, &r.SHA, &at, &pulls); err != nil {
			return nil, err
		}
		r.At = parse(at)
		if err := json.Unmarshal([]byte(pulls), &r.Pulls); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Synced is when kamar last read a repository's pull requests; zero before the first time.
func (s *Store) Synced(repo string) (time.Time, error) {
	var at string
	err := s.db.QueryRow(`SELECT at FROM synced WHERE repo = ?`, repo).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	return parse(at), err
}

// SetSynced records when kamar read a repository's pull requests.
func (s *Store) SetSynced(repo string, at time.Time) error {
	_, err := s.db.Exec(`INSERT INTO synced (repo, at) VALUES (?, ?) ON CONFLICT(repo) DO UPDATE SET at = excluded.at`, repo, stamp(at))
	return err
}

const pullColumns = `repo, pull, files, task_id, brief, brief_sha`

func scanPull(row scanner) (Pull, error) {
	var p Pull
	var pull, files, brief string
	if err := row.Scan(&p.Repo, &pull, &files, &p.TaskID, &brief, &p.BriefSHA); err != nil {
		return p, err
	}
	if err := json.Unmarshal([]byte(pull), &p.Pull); err != nil {
		return p, err
	}
	if err := json.Unmarshal([]byte(files), &p.Files); err != nil {
		return p, err
	}
	if brief != "" {
		p.Brief = json.RawMessage(brief)
	}
	return p, nil
}

func nonNilFiles(f []github.File) []github.File {
	if f == nil {
		return []github.File{}
	}
	return f
}

func nonNilInts(n []int) []int {
	if n == nil {
		return []int{}
	}
	return n
}
