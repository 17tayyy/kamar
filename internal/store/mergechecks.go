package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// MergeCheck is a check of a task's pull request merged into its base that kamar leaves to Machine, the computer that
// ran the task, which runs it with its own clone and memory limit once it asks for work. Ask is what to check, as that
// computer's factory takes it, and Mark what the one who asked keeps to know, when it ends, whether it is still of the
// pull request and the task as they are. Worker is the paired device that took it, Seen when it last said it runs it,
// and Done says it ended: with Result, how it went, or Failure, why it could not run.
type MergeCheck struct {
	ID      int64
	Task    string
	Machine string
	Ask     json.RawMessage
	Mark    string
	Worker  string
	Seen    time.Time
	Done    bool
	Result  json.RawMessage
	Failure string
	Asked   time.Time
}

// MergeCheckQuiet is how long a computer that took a check may go without saying it still runs it before it is handed
// again, as when it was turned off while it ran.
const MergeCheckQuiet = 2 * time.Minute

// ErrNoMergeCheck is how the store says a check is no longer the one a computer took: it ended, or was asked anew.
var ErrNoMergeCheck = errors.New("no such check of a pull request waits for this computer")

const mergeCheckColumns = `id, task, machine, ask, mark, worker, seen, done, result, failure, asked_at`

func scanMergeCheck(row scanner) (MergeCheck, error) {
	var c MergeCheck
	var ask, result, seen, asked string
	if err := row.Scan(&c.ID, &c.Task, &c.Machine, &ask, &c.Mark, &c.Worker, &seen, &c.Done, &result, &c.Failure, &asked); err != nil {
		return c, err
	}
	c.Ask, c.Seen, c.Asked = json.RawMessage(ask), parse(seen), parse(asked)
	if result != "" {
		c.Result = json.RawMessage(result)
	}
	return c, nil
}

// AskMergeCheck leaves the check ask of the pull request of a task to the computer called machine, in place of any
// other of the task's, which a computer still running it can no longer settle.
func (s *Store) AskMergeCheck(task, machine string, ask json.RawMessage, mark string) (MergeCheck, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return MergeCheck{}, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM merge_checks WHERE task = ?`, task); err != nil {
		return MergeCheck{}, err
	}
	c, err := scanMergeCheck(tx.QueryRow(`INSERT INTO merge_checks (task, machine, ask, mark, asked_at) VALUES (?, ?, ?, ?, ?)
		RETURNING `+mergeCheckColumns, task, machine, string(ask), mark, stamp(time.Now())))
	if err != nil {
		return MergeCheck{}, err
	}
	return c, tx.Commit()
}

// MergeCheckOf is the check of a task's pull request left to a computer, waiting, running or ended, when there is one.
func (s *Store) MergeCheckOf(task string) (MergeCheck, bool, error) {
	c, err := scanMergeCheck(s.db.QueryRow(`SELECT `+mergeCheckColumns+` FROM merge_checks WHERE task = ?`, task))
	if errors.Is(err, sql.ErrNoRows) {
		return c, false, nil
	}
	return c, err == nil, err
}

// DropMergeCheck forgets a check, as once the one who asked read how it ended.
func (s *Store) DropMergeCheck(id int64) error {
	_, err := s.db.Exec(`DELETE FROM merge_checks WHERE id = ?`, id)
	return err
}

// TakeMergeChecks hands the paired device worker, the computer called machine, up to n of the checks left to it, the
// oldest first: those no computer runs, and those whose computer said nothing of them for MergeCheckQuiet.
func (s *Store) TakeMergeChecks(machine, worker string, n int) ([]MergeCheck, error) {
	if n <= 0 || machine == "" {
		return nil, nil
	}
	now := time.Now()
	return many(s.db, `UPDATE merge_checks SET worker = ?, seen = ? WHERE id IN (SELECT id FROM merge_checks
		WHERE machine = ? AND done = 0 AND (worker = '' OR seen < ?) ORDER BY id LIMIT ?) RETURNING `+mergeCheckColumns,
		scanMergeCheck, worker, stamp(now), machine, stamp(now.Add(-MergeCheckQuiet)), n)
}

// RenewMergeChecks keeps that the paired device worker still runs the checks ids, and returns those of them that are no
// longer its to run, for it to stop.
func (s *Store) RenewMergeChecks(worker string, ids []int64) (stop []int64, err error) {
	now := stamp(time.Now())
	for _, id := range ids {
		n, err := rows(s.db.Exec(`UPDATE merge_checks SET seen = ? WHERE id = ? AND worker = ? AND done = 0`, now, id, worker))
		if err != nil {
			return nil, err
		}
		if n == 0 {
			stop = append(stop, id)
		}
	}
	return stop, nil
}

// EndMergeCheck keeps how a check the paired device worker ran went: its result, or why it could not run.
func (s *Store) EndMergeCheck(id int64, worker string, result json.RawMessage, failure string) error {
	if len(result) == 0 {
		result = nil
	}
	n, err := rows(s.db.Exec(`UPDATE merge_checks SET done = 1, result = ?, failure = ? WHERE id = ? AND worker = ? AND done = 0`,
		string(result), failure, id, worker))
	if err == nil && n == 0 {
		err = ErrNoMergeCheck
	}
	return err
}
