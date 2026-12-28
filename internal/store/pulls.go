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
	// Asked is the commit the user asked kamar to brief, when they did.
	Asked string
}

// AskedNow reports whether the user asked for a brief of the pull request's head as it is now.
func (p Pull) AskedNow() bool { return p.Asked != "" && p.Asked == p.Pull.HeadSHA }

// AskBrief records that the user wants the pull request briefed as its head is now.
func (s *Store) AskBrief(repo string, number int) error {
	res, err := s.db.Exec(`UPDATE pulls SET brief_asked = json_extract(pull, '$.head_sha') WHERE repo = ? AND number = ?`, repo, number)
	return affected(res, err, fmt.Errorf("%w: %s#%d", ErrNotFound, repo, number))
}

// SetVisibility records whether a repository is public, where anyone may open a pull request, or private.
func (s *Store) SetVisibility(repo string, public bool) error {
	v := "private"
	if public {
		v = "public"
	}
	_, err := s.db.Exec(`INSERT INTO synced (repo, at, visibility) VALUES (?, '', ?) ON CONFLICT(repo) DO UPDATE SET visibility = excluded.visibility`, repo, v)
	return err
}

// TaskOnBranch is the id of the latest task whose report has its worktree on branch, or "" when none has.
func (s *Store) TaskOnBranch(branch string) (string, error) {
	var id string
	err := s.read.QueryRow(`SELECT id FROM tasks WHERE CASE WHEN json_valid(report) THEN json_extract(report, '$.Worktree.Branch') END = ?
		ORDER BY created_at DESC LIMIT 1`, branch).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// Visibilities says, by "owner/name", which repositories are "public" and which "private", as far as kamar knows.
func (s *Store) Visibilities() (map[string]string, error) {
	rows, err := s.read.Query(`SELECT repo, visibility FROM synced WHERE visibility != ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var r, v string
		if err := rows.Scan(&r, &v); err != nil {
			return nil, err
		}
		out[r] = v
	}
	return out, rows.Err()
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
	p, err := scanPull(s.read.QueryRow(`SELECT `+pullColumns+` FROM pulls WHERE repo = ? AND number = ?`, repo, number))
	if errors.Is(err, sql.ErrNoRows) {
		return p, fmt.Errorf("%w: %s#%d", ErrNotFound, repo, number)
	}
	return p, err
}

// Pulls returns the pull requests kamar follows, of one repository or of all when repo is empty, the most recently
// updated first; open only, when asked.
func (s *Store) Pulls(repo string, openOnly bool, limit int) ([]Pull, error) {
	rows, err := s.read.Query(`SELECT `+pullColumns+` FROM pulls WHERE (? = '' OR repo = ?) ORDER BY updated_at DESC LIMIT ?`, repo, repo, limit*4+50)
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

// OpenPulls returns the open pull requests of a repository, by number.
func (s *Store) OpenPulls(repo string) ([]Pull, error) {
	return many(s.read, `SELECT `+pullColumns+` FROM pulls WHERE repo = ? AND json_extract(pull, '$.state') = 'open' ORDER BY number`, scanPull, repo)
}

// EveryOpenPull returns the open pull requests of every repository, the most recently updated first.
func (s *Store) EveryOpenPull() ([]Pull, error) {
	return many(s.read, `SELECT `+pullColumns+` FROM pulls WHERE json_extract(pull, '$.state') = 'open' ORDER BY updated_at DESC`, scanPull)
}

// ClosedPulls returns the pull requests closed without merging, the most recently updated first.
func (s *Store) ClosedPulls() ([]Pull, error) {
	return many(s.read, `SELECT `+pullColumns+` FROM pulls WHERE json_extract(pull, '$.state') != 'open' AND json_extract(pull, '$.merged') IS NULL
		ORDER BY updated_at DESC`, scanPull)
}

// MergedAt is a merged pull request in the order they went in.
type MergedAt struct {
	At     time.Time
	Repo   string
	Number int
}

// MergedPulls returns up to limit of the pull requests merged before one, or of all without it, the last to go in first.
func (s *Store) MergedPulls(before MergedAt, limit int) ([]Pull, error) {
	const at = `julianday(json_extract(pull, '$.merged'))`
	where, args := `json_extract(pull, '$.merged') IS NOT NULL`, []any{}
	if !before.At.IsZero() {
		where += ` AND (` + at + `, repo, number) < (julianday(?), ?, ?)`
		args = append(args, before.At.UTC().Format(time.RFC3339Nano), before.Repo, before.Number)
	}
	return many(s.read, `SELECT `+pullColumns+` FROM pulls WHERE `+where+` ORDER BY `+at+` DESC, repo DESC, number DESC LIMIT ?`, scanPull, append(args, limit)...)
}

// PullNames returns the repositories and the authors of the pull requests kamar keeps, in order.
func (s *Store) PullNames() (repos, authors []string, err error) {
	name := func(row scanner) (string, error) {
		var n string
		return n, row.Scan(&n)
	}
	if repos, err = many(s.read, `SELECT DISTINCT repo FROM pulls ORDER BY lower(repo)`, name); err != nil {
		return nil, nil, err
	}
	authors, err = many(s.read, `SELECT DISTINCT json_extract(pull, '$.author') AS author FROM pulls WHERE author != '' ORDER BY lower(author)`, name)
	return repos, authors, err
}

// TaskPullAuthor is who signs the pull requests of kamar's tasks, by the last one; empty when there is none.
func (s *Store) TaskPullAuthor() (string, error) {
	var author string
	// The last one is found first, for the rest not to be read as JSON.
	err := s.read.QueryRow(`SELECT coalesce(json_extract(pull, '$.author'), '') FROM pulls
		WHERE rowid = (SELECT rowid FROM pulls WHERE task_id != '' ORDER BY updated_at DESC LIMIT 1)`).Scan(&author)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return author, err
}

// PullsSince returns the pull requests that are open, or were opened, merged or updated from since on, the most
// recently updated first. It may also return a few of a moment before since: who reads them compares the times.
func (s *Store) PullsSince(since time.Time, limit int) ([]Pull, error) {
	at := fromStamp(since)
	rows, err := s.read.Query(`SELECT `+pullColumns+` FROM pulls WHERE json_extract(pull, '$.state') = 'open' OR updated_at >= ?
		OR julianday(json_extract(pull, '$.created')) >= julianday(?) OR julianday(json_extract(pull, '$.merged')) >= julianday(?)
		ORDER BY updated_at DESC LIMIT ?`, at, at, at, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Pull
	for rows.Next() {
		p, err := scanPull(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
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
	// Notes are what kamar wrote of the release as a whole, once the user asked; empty before.
	Notes json.RawMessage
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
	return s.releases(repo, "", limit)
}

// ReleasesSince returns the releases of all repositories from since on, newest first. It may also return a few of a
// moment before since: who reads them compares the times.
func (s *Store) ReleasesSince(since time.Time, limit int) ([]Release, error) {
	return s.releases("", fromStamp(since), limit)
}

func (s *Store) releases(repo, since string, limit int) ([]Release, error) {
	rows, err := s.read.Query(`SELECT repo, name, sha, at, pulls, notes FROM releases WHERE (? = '' OR repo = ?) AND at >= ?
		ORDER BY at DESC, name DESC LIMIT ?`, repo, repo, since, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Release
	for rows.Next() {
		r, err := scanRelease(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetRelease returns one release of a repository, by its name.
func (s *Store) GetRelease(repo, name string) (Release, error) {
	r, err := scanRelease(s.read.QueryRow(`SELECT repo, name, sha, at, pulls, notes FROM releases WHERE repo = ? AND name = ?`, repo, name))
	if errors.Is(err, sql.ErrNoRows) {
		return r, fmt.Errorf("%w: release %s of %s", ErrNotFound, name, repo)
	}
	return r, err
}

func scanRelease(row scanner) (Release, error) {
	var r Release
	var at, pulls, notes string
	if err := row.Scan(&r.Repo, &r.Name, &r.SHA, &at, &pulls, &notes); err != nil {
		return r, err
	}
	r.At = parse(at)
	if notes != "" {
		r.Notes = json.RawMessage(notes)
	}
	return r, json.Unmarshal([]byte(pulls), &r.Pulls)
}

// SetReleaseNotes keeps what kamar wrote of a release as a whole.
func (s *Store) SetReleaseNotes(repo, name string, notes json.RawMessage) error {
	res, err := s.db.Exec(`UPDATE releases SET notes = ? WHERE repo = ? AND name = ?`, string(notes), repo, name)
	return affected(res, err, fmt.Errorf("%w: release %s of %s", ErrNotFound, name, repo))
}

// Synced is when kamar last read a repository's pull requests; zero before the first time.
func (s *Store) Synced(repo string) (time.Time, error) {
	var at string
	err := s.read.QueryRow(`SELECT at FROM synced WHERE repo = ?`, repo).Scan(&at)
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

const pullColumns = `repo, pull, files, task_id, brief, brief_sha, brief_asked`

func scanPull(row scanner) (Pull, error) {
	var p Pull
	var pull, files, brief string
	if err := row.Scan(&p.Repo, &pull, &files, &p.TaskID, &brief, &p.BriefSHA, &p.Asked); err != nil {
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
