package store

import (
	"fmt"
	"time"

	"github.com/17tayyy/kamar/internal/reason"
)

// Elsewhere is how publishing a task says its pull request is left to Machine, the computer that ran it: its branch is
// in a worktree there, and that computer pushes it and opens the pull request once it asks for work.
type Elsewhere struct{ Machine string }

func (e Elsewhere) Error() string {
	return "the branch of the task is on " + e.Machine + ", which opens its pull request once it is on"
}

// PublishLease is how long a computer handed a task's publishing has to say how it went before it is handed again.
const PublishLease = 15 * time.Minute

// AskPublish has the computer that ran a task open its pull request the next time it asks for work. Asking again while
// that waits changes nothing.
func (s *Store) AskPublish(id string) error {
	res, err := s.db.Exec(`UPDATE tasks SET publish = ? WHERE id = ? AND machine != '' AND publish = ''`, stamp(time.Now()), id)
	if n, err := rows(res, err); err != nil || n > 0 {
		return err
	}
	t, err := s.Get(id)
	switch {
	case err != nil:
		return err
	case t.Machine == "":
		return fmt.Errorf("task %s ran on kamar's server, not on another computer", id)
	}
	return nil
}

// TakePublishes are the tasks whose pull requests the computer called machine is to open now, by the paired device
// worker, which from now on is the one that records how they go: only those done or waiting for a person, whose
// branches are worth one. One not settled within PublishLease is handed again.
func (s *Store) TakePublishes(machine, worker string) ([]Task, error) {
	now := time.Now()
	r, err := s.db.Query(`UPDATE tasks SET publish = ?, worker = ? WHERE machine = ? AND machine != '' AND publish != '' AND publish <= ?
		AND state IN (?, ?) RETURNING `+columns, stamp(now.Add(PublishLease)), worker, machine, stamp(now), Done, NeedsHuman)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var tasks []Task
	for r.Next() {
		t, err := scan(r)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, t)
	}
	return tasks, r.Err()
}

// Published settles the publishing of a task: it opened its pull request, or failed, which its error says unless the
// task went on meanwhile.
func (s *Store) Published(id, failure string) error {
	if failure == "" {
		_, err := s.db.Exec(`UPDATE tasks SET publish = '' WHERE id = ?`, id)
		return err
	}
	if reason.CodeOf(failure) != reason.Publishing {
		failure = reason.Publishing.With(failure)
	}
	_, err := s.db.Exec(`UPDATE tasks SET publish = '', error = ? WHERE id = ? AND state IN (?, ?)`, failure, id, Done, NeedsHuman)
	return err
}
