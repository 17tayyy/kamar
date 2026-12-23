package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// LiveChanges keeps what a running task's worktree changes now, as its run last sent it, until the task ends; with no
// changes, that its run looked again and found them the same.
func (s *Store) LiveChanges(id string, changes json.RawMessage) error {
	if len(changes) == 0 || string(changes) == "null" {
		res, err := s.db.Exec(`UPDATE live_changes SET at = ? WHERE task = ? AND task IN (SELECT id FROM tasks WHERE state = ?)`,
			stamp(time.Now()), id, Running)
		return affected(res, err, fmt.Errorf("task %s is not running, or sent no changes yet", id))
	}
	n := linesOf(changes)
	res, err := s.db.Exec(`INSERT INTO live_changes (task, data, at, additions, deletions) SELECT id, ?, ?, ?, ? FROM tasks WHERE id = ? AND state = ?
		ON CONFLICT (task) DO UPDATE SET data = excluded.data, at = excluded.at, additions = excluded.additions, deletions = excluded.deletions`,
		string(changes), stamp(time.Now()), n.Additions, n.Deletions, id, Running)
	return affected(res, err, fmt.Errorf("task %s is not running", id))
}

// Lines are how many lines a change adds and removes.
type Lines struct{ Additions, Deletions int }

// linesOf are the lines of what a run says its worktree changes.
func linesOf(changes json.RawMessage) Lines {
	var c struct{ Files []Lines }
	_ = json.Unmarshal(changes, &c)
	var n Lines
	for _, f := range c.Files {
		n.Additions += f.Additions
		n.Deletions += f.Deletions
	}
	return n
}

// LiveLines are the lines the worktree of each running task changes, by its id, as its run last said; a task whose run
// has said nothing yet has none.
func (s *Store) LiveLines() (map[string]Lines, error) {
	rows, err := s.read.Query(`SELECT task, additions, deletions FROM live_changes`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Lines{}
	for rows.Next() {
		var id string
		var n Lines
		if err := rows.Scan(&id, &n.Additions, &n.Deletions); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// LiveChangesOf is what a task's worktree changed when its run last said, and when its run last looked, by this
// computer's clock; nothing when it said nothing since it last ended.
func (s *Store) LiveChangesOf(id string) (json.RawMessage, time.Time, error) {
	var data, at string
	err := s.read.QueryRow(`SELECT data, at FROM live_changes WHERE task = ?`, id).Scan(&data, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, time.Time{}, nil
	}
	if err != nil {
		return nil, time.Time{}, err
	}
	return json.RawMessage(data), parse(at), nil
}

// LiveFiles are the paths of the files a task's worktree changed when its run last said, with those they had before.
func (s *Store) LiveFiles(id string) ([]string, error) {
	return s.paths(`SELECT value FROM live_changes, json_each(CASE WHEN json_valid(data) THEN data ELSE '{}' END, '$.files') WHERE task = ?`, id)
}

// ReportFiles are the paths of the files a task changed as its report has them, with those they had before, for a task
// read without its report.
func (s *Store) ReportFiles(id string) ([]string, error) {
	return s.paths(`SELECT value FROM tasks, json_each(CASE WHEN json_valid(report) THEN report ELSE '{}' END, '$.Changes') WHERE tasks.id = ?`, id)
}

func (s *Store) paths(files, id string) ([]string, error) {
	return many(s.read, `WITH files AS (`+files+`)
		SELECT json_extract(value, '$.path') FROM files
		UNION SELECT json_extract(value, '$.previous') FROM files WHERE COALESCE(json_extract(value, '$.previous'), '') != ''`, func(row scanner) (string, error) {
		var path string
		return path, row.Scan(&path)
	}, id)
}
