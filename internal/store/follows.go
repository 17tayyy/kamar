package store

import (
	"errors"
	"time"
)

// FollowKind is what a Claude Code session follows: a task, the tasks of an issue, of a repository or of a project,
// or all of them. FollowSkip is a task the session stopped following though something broader still takes it in.
type FollowKind string

const (
	FollowTask    FollowKind = "task"
	FollowIssue   FollowKind = "issue"
	FollowRepo    FollowKind = "repo"
	FollowProject FollowKind = "project"
	FollowAll     FollowKind = "all"
	FollowSkip    FollowKind = "skip"
)

// Follow is one thing a Claude Code session follows: Target is a task's id, an issue, a repository as owner/name or a
// project's name, and empty for all.
type Follow struct {
	Session string     `json:"-"`
	Kind    FollowKind `json:"kind"`
	Target  string     `json:"target,omitempty"`
	Since   time.Time  `json:"since"`
}

// ErrNoSession marks what needs a Claude Code session when there is none.
var ErrNoSession = errors.New("no Claude Code session")

// Follow has a Claude Code session follow something, and stop skipping a task it follows again.
func (s *Store) Follow(session string, kind FollowKind, target string) error {
	if session == "" {
		return ErrNoSession
	}
	if kind == FollowTask {
		if _, err := s.db.Exec(`DELETE FROM follows WHERE session = ? AND kind = ? AND target = ?`, session, FollowSkip, target); err != nil {
			return err
		}
	}
	_, err := s.db.Exec(`INSERT INTO follows (session, kind, target, created_at) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`,
		session, kind, target, stamp(time.Now()))
	return err
}

// Unfollow has a Claude Code session stop following something, and reports whether it followed it.
func (s *Store) Unfollow(session string, kind FollowKind, target string) (bool, error) {
	if session == "" {
		return false, ErrNoSession
	}
	res, err := s.db.Exec(`DELETE FROM follows WHERE session = ? AND kind = ? AND target = ?`, session, kind, target)
	n, err := rows(res, err)
	return n > 0, err
}

// Follows is everything a Claude Code session follows, the oldest first.
func (s *Store) Follows(session string) ([]Follow, error) {
	return many(s.read, `SELECT session, kind, target, created_at FROM follows WHERE session = ? ORDER BY created_at, rowid`, func(row scanner) (Follow, error) {
		var f Follow
		var at string
		err := row.Scan(&f.Session, &f.Kind, &f.Target, &at)
		f.Since = parse(at)
		return f, err
	}, session)
}

// Followers are the Claude Code sessions that follow a task by its id.
func (s *Store) Followers(task string) ([]string, error) {
	return many(s.read, `SELECT session FROM follows WHERE kind = ? AND target = ? ORDER BY created_at, rowid`, func(row scanner) (string, error) {
		var session string
		return session, row.Scan(&session)
	}, FollowTask, task)
}
