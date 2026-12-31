package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// The next release of a repository is what its main branch has since its latest release. One Claude Code session,
// or the user from kamar's app, holds it while preparing it, and each thing it leaves to do on deploying gets checked
// as done. Both belong to the latest release they came after: a new one lets the hold go and starts a clean list.
// What is left for once it is deployed, in afterdeploy.go, is apart: a session checks it with no hold, and a new release
// takes none of it away.

// Actor is who does something to a release: a Claude Code session, by its id, or the user from kamar's app; Machine
// is the computer it was on, when known.
type Actor struct {
	Session string `json:"session,omitempty"`
	Machine string `json:"machine,omitempty"`
	User    bool   `json:"user,omitempty"`
}

// Same says whether two actors are the same one: the same session, or both the user.
func (a Actor) Same(b Actor) bool {
	if a.User || b.User {
		return a.User && b.User
	}
	return a.Session != "" && a.Session == b.Session
}

func (a Actor) String() string {
	who := "the user, from kamar's app"
	if !a.User {
		who = "Claude Code session " + a.Session
	}
	if a.Machine != "" {
		who += " on " + a.Machine
	}
	return who
}

// ReleaseHold is who holds the next release of a repository, since when, and the latest release it came after.
type ReleaseHold struct {
	Repo  string    `json:"-"`
	Base  string    `json:"after,omitempty"`
	By    Actor     `json:"by"`
	Since time.Time `json:"since"`
}

// HeldError is why an actor cannot take or let go of a release another one holds.
type HeldError struct{ Hold ReleaseHold }

func (e HeldError) Error() string {
	return fmt.Sprintf("the next release of %s is held by %s since %s", e.Hold.Repo, e.Hold.By, e.Hold.Since.Local().Format("2006-01-02 15:04"))
}

// ReleaseCheck is a thing to do on deploying a release, checked as done by someone at a time.
type ReleaseCheck struct {
	Item string    `json:"item"`
	By   Actor     `json:"by"`
	At   time.Time `json:"at"`
}

// LatestRelease is the name of a repository's latest release, or empty before its first.
func (s *Store) LatestRelease(repo string) (string, error) {
	return latestRelease(s.read, repo)
}

type querier interface {
	QueryRow(query string, args ...any) *sql.Row
	Exec(query string, args ...any) (sql.Result, error)
}

func latestRelease(q querier, repo string) (string, error) {
	var name string
	err := q.QueryRow(`SELECT name FROM releases WHERE repo = ? ORDER BY at DESC, name DESC LIMIT 1`, repo).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return name, err
}

// holder is who holds the next release of repo, after letting go of a hold from before its latest release.
func holder(q querier, repo string) (ReleaseHold, bool, error) {
	base, err := latestRelease(q, repo)
	if err != nil {
		return ReleaseHold{}, false, err
	}
	if _, err := q.Exec(`DELETE FROM release_holds WHERE repo = ? AND base != ?`, repo, base); err != nil {
		return ReleaseHold{}, false, err
	}
	h := ReleaseHold{Repo: repo}
	var since string
	err = q.QueryRow(`SELECT base, session, machine, user, since FROM release_holds WHERE repo = ?`, repo).
		Scan(&h.Base, &h.By.Session, &h.By.Machine, &h.By.User, &since)
	if errors.Is(err, sql.ErrNoRows) {
		return ReleaseHold{}, false, nil
	}
	h.Since = parse(since)
	return h, err == nil, err
}

// ReleaseHolder is who holds the next release of a repository, if anyone.
func (s *Store) ReleaseHolder(repo string) (ReleaseHold, bool, error) {
	return holder(s.db, repo)
}

// ReleaseHolds are the next releases someone holds, by repository.
func (s *Store) ReleaseHolds() ([]ReleaseHold, error) {
	repos, err := many(s.read, `SELECT repo FROM release_holds ORDER BY repo`, func(row scanner) (string, error) {
		var r string
		return r, row.Scan(&r)
	})
	if err != nil {
		return nil, err
	}
	var out []ReleaseHold
	for _, r := range repos {
		h, ok, err := holder(s.db, r)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, h)
		}
	}
	return out, nil
}

// TakeRelease has an actor hold the next release of a repository; it fails with a HeldError when another holds it,
// and taking it again keeps the time it was first taken.
func (s *Store) TakeRelease(repo string, by Actor) (ReleaseHold, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return ReleaseHold{}, err
	}
	defer tx.Rollback()
	h, held, err := holder(tx, repo)
	if err != nil {
		return h, err
	}
	if held {
		if !h.By.Same(by) {
			return h, HeldError{h}
		}
		return h, tx.Commit()
	}
	base, err := latestRelease(tx, repo)
	if err != nil {
		return h, err
	}
	h = ReleaseHold{Repo: repo, Base: base, By: by, Since: time.Now().UTC().Truncate(time.Second)}
	if _, err := tx.Exec(`INSERT INTO release_holds (repo, base, session, machine, user, since) VALUES (?, ?, ?, ?, ?, ?)`,
		repo, base, by.Session, by.Machine, by.User, stamp(h.Since)); err != nil {
		return h, err
	}
	return h, tx.Commit()
}

// DropRelease lets go of the next release of a repository, and says whether anyone held it. Only who holds it may,
// or the user, who may let go of anyone's; another gets a HeldError.
func (s *Store) DropRelease(repo string, by Actor) (bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	h, held, err := holder(tx, repo)
	if err != nil || !held {
		return false, errors.Join(err, tx.Commit())
	}
	if !by.User && !h.By.Same(by) {
		return false, HeldError{h}
	}
	if _, err := tx.Exec(`DELETE FROM release_holds WHERE repo = ?`, repo); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// CheckRelease marks a thing to do on deploying the next release of a repository as done by an actor now, or, with
// done false, as not done.
func (s *Store) CheckRelease(repo, item string, by Actor, done bool) (ReleaseCheck, error) {
	base, err := s.LatestRelease(repo)
	if err != nil {
		return ReleaseCheck{}, err
	}
	if !done {
		_, err := s.db.Exec(`DELETE FROM release_checks WHERE repo = ? AND base = ? AND item = ?`, repo, base, item)
		return ReleaseCheck{}, err
	}
	c := ReleaseCheck{Item: item, By: by, At: time.Now().UTC().Truncate(time.Second)}
	_, err = s.db.Exec(`INSERT INTO release_checks (repo, base, item, session, machine, user, at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(repo, base, item) DO UPDATE SET session = excluded.session, machine = excluded.machine, user = excluded.user, at = excluded.at`,
		repo, base, item, by.Session, by.Machine, by.User, stamp(c.At))
	return c, err
}

// ReleaseChecks are the things to do on deploying the next release of a repository checked as done, by item.
func (s *Store) ReleaseChecks(repo string) (map[string]ReleaseCheck, error) {
	base, err := s.LatestRelease(repo)
	if err != nil {
		return nil, err
	}
	checks, err := many(s.read, `SELECT item, session, machine, user, at FROM release_checks WHERE repo = ? AND base = ?`, func(row scanner) (ReleaseCheck, error) {
		var c ReleaseCheck
		var at string
		err := row.Scan(&c.Item, &c.By.Session, &c.By.Machine, &c.By.User, &at)
		c.At = parse(at)
		return c, err
	}, repo, base)
	out := map[string]ReleaseCheck{}
	for _, c := range checks {
		out[c.Item] = c
	}
	return out, err
}
