package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Start is how a task of the backlog starts: Manual, when the user starts it, or Auto, on its own once what it goes
// after is in and the factory works alone.
type Start string

const (
	Manual Start = "manual"
	Auto   Start = "auto"
	// Ask is a task a scheduled task made that waits for the user's OK in the Inbox: only they start it.
	Ask Start = "ask"
)

// Alone says whether the factory may start a task of this mode on its own, without anyone starting it: an automatic
// one, or a manual one while manual is on, as autostart.manual says; never one that waits for the user's OK. Every
// place that starts a task of the backlog without the user asks this, and only this.
func (s Start) Alone(manual bool) bool {
	switch s {
	case Auto:
		return true
	case Manual, "":
		return manual
	}
	return false
}

// ParseStart reads a start mode as the apps and tools give it; empty is manual.
func ParseStart(s string) (Start, error) {
	switch Start(strings.ToLower(strings.TrimSpace(s))) {
	case "", Manual:
		return Manual, nil
	case Auto, "automatic":
		return Auto, nil
	}
	return "", fmt.Errorf("start %q: say manual or auto", s)
}

// Demotion is why an automatic task went back to manual: the task or the issue of kamar's own it went after, which ended so, and when.
type Demotion struct {
	After string    `json:"after"`
	State State     `json:"state"`
	At    time.Time `json:"at"`
}

// MaxAfter is how many tasks and issues of kamar's own one may go after.
const MaxAfter = 20

func idList(ids []string) string {
	if ids == nil {
		ids = []string{}
	}
	data, _ := json.Marshal(ids)
	return string(data)
}

// checkAfter reads what a task or an issue of kamar's own, id, goes after, tasks by their ids or the start of them and
// issues by their references, as their whole names: each once, none id itself, and none that goes after it, however far
// down.
func (s *Store) checkAfter(id string, after []string) ([]string, error) {
	what := "a task"
	if _, ok := OwnRef(id); ok {
		what = "an issue"
	}
	var out []string
	for _, a := range after {
		if a = strings.TrimSpace(a); a == "" {
			continue
		}
		name, _, err := s.afterOf(a)
		if err != nil {
			return nil, fmt.Errorf("after %s: %w", a, err)
		}
		if name == id {
			return nil, errors.New(what + " cannot go after itself")
		}
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	if len(out) > MaxAfter {
		return nil, fmt.Errorf("%s goes after %d others at most", what, MaxAfter)
	}
	if id == "" {
		return out, nil
	}
	seen := map[string]bool{}
	next := slices.Clone(out)
	for len(next) > 0 {
		a := next[0]
		next = next[1:]
		if seen[a] {
			continue
		}
		seen[a] = true
		_, its, err := s.afterOf(a)
		if err != nil {
			continue
		}
		if slices.Contains(its, id) {
			return nil, fmt.Errorf("%s goes after %s already, which would have each wait for the other", a, id)
		}
		next = append(next, its...)
	}
	return out, nil
}

// afterOf is the whole name of a task, given by its id or the start of it, or of an issue of kamar's own, given by its
// reference, and what it goes after.
func (s *Store) afterOf(name string) (string, []string, error) {
	if ref, ok := OwnRef(name); ok {
		i, err := s.GetOwnIssue(ref)
		return ref, i.After, err
	}
	t, err := s.Glance(name)
	return t.ID, t.After, err
}

// SetStart changes how a task of the backlog starts and the tasks it goes after; it is no longer demoted.
func (s *Store) SetStart(id string, start Start, after []string) error {
	t, err := s.Get(id)
	if err != nil {
		return err
	}
	if t.State != Backlog {
		return fmt.Errorf("%w: only a task of the backlog says how it starts", ErrBusy)
	}
	if start != Auto {
		start = Manual
	}
	ids, err := s.checkAfter(t.ID, after)
	if err != nil {
		return err
	}
	res, err := s.db.Exec(`UPDATE tasks SET start_mode = ?, after_tasks = ?, demoted = '' WHERE id = ? AND state = ?`, start, idList(ids), t.ID, Backlog)
	return affected(res, err, fmt.Errorf("%w: only a task of the backlog says how it starts", ErrBusy))
}

// Backlog returns the tasks of the backlog in its order: the first starts first.
func (s *Store) Backlog() ([]Task, error) {
	return many(s.read, `SELECT `+lineColumns+` FROM tasks WHERE state = ? ORDER BY position, created_at, rowid`, scanLine, Backlog)
}

// Demote has an automatic task of the backlog wait for the user again, as manual, because a task it goes after ended
// without getting in, and reports whether it did.
func (s *Store) Demote(id string, d Demotion) (bool, error) {
	d.At = d.At.UTC().Truncate(time.Second)
	data, err := json.Marshal(d)
	if err != nil {
		return false, err
	}
	res, err := s.db.Exec(`UPDATE tasks SET start_mode = ?, demoted = ? WHERE id = ? AND state = ? AND start_mode = ?`, Manual, string(data), id, Backlog, Auto)
	n, err := rows(res, err)
	return n > 0, err
}

// ErrStarted marks a task that has started already, too late to take back out of the queue.
var ErrStarted = errors.New("already started: to stop it, cancel it")

// BackToBacklog undoes Begin on a task that waits in the queue and never started: it waits first in the backlog again,
// for the user to start it, on the computer it was queued for and with all it had. It fails with ErrStarted once a
// computer took it. A run of it on a computer that never said it got the task is no longer the task's, and is told to
// stop.
func (s *Store) BackToBacklog(id string) error {
	res, err := s.db.Exec(`UPDATE tasks SET state = ?, start_mode = ?, placed = 1, demoted = '', lease = '', handed = '',
		position = (SELECT coalesce(min(position), 1) - 1 FROM tasks WHERE state = ?)
		WHERE id = ? AND state = ? AND started_at = '' AND first_started_at = ''`, Backlog, Manual, Backlog, id, Queued)
	if n, err := rows(res, err); err != nil || n > 0 {
		return err
	}
	var state State
	err = s.read.QueryRow(`SELECT state FROM tasks WHERE id = ?`, id).Scan(&state)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	case err != nil:
		return err
	case state == Backlog:
		return fmt.Errorf("task %s is in the backlog already", id)
	case state == Queued || state == Running:
		return fmt.Errorf("task %s has %w", id, ErrStarted)
	}
	return fmt.Errorf("task %s is %s: only a queued task that has not started goes back to the backlog", id, strings.ReplaceAll(string(state), "_", " "))
}

// DemotedSince returns the tasks of the backlog that went back to manual from since on, newest first.
func (s *Store) DemotedSince(since time.Time) ([]Task, error) {
	return many(s.read, `SELECT `+lineColumns+` FROM tasks WHERE state = ? AND demoted != '' AND json_extract(demoted, '$.at') >= ?
		ORDER BY json_extract(demoted, '$.at') DESC`, scanLine, Backlog, fromStamp(since))
}

// Taken is how many tasks run or wait in the queue on each computer, by its name, "" for kamar's server.
func (s *Store) Taken() (map[string]int, error) {
	rows, err := s.read.Query(`SELECT machine, count(*) FROM tasks WHERE state IN (?, ?) GROUP BY machine`, Running, Queued)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var m string
		var n int
		if err := rows.Scan(&m, &n); err != nil {
			return nil, err
		}
		out[m] = n
	}
	return out, rows.Err()
}
