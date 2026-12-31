package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// PullReview is one time an agent was asked to review a pull request no task of kamar's made: the commit and the base
// it is of, whether the user asked for it by hand, the task that runs it, what its agent is given, as the factory
// takes it, and, once it ended, Result, the review as the factory left it, and Why it did not work out when it did not.
type PullReview struct {
	ID     int64
	Repo   string
	Number int
	SHA    string
	Base   string
	ByHand bool
	Task   string
	Ask    json.RawMessage
	State  string
	Result json.RawMessage
	Why    string
	Asked  time.Time
	Ended  time.Time
}

// The states of a PullReview: open while its task waits or runs, and how it ended after.
const (
	ReviewOpen    = "open"
	ReviewDone    = "done"
	ReviewFailed  = "failed"
	ReviewStopped = "stopped"
)

// PullReviewState is where the review of a pull request stands, as the watcher last saw it: the commit and the base it
// saw, the state, why with its reason when it was not reviewed, until when it waits, and Asked, when the user asked for
// one by hand that has not started.
type PullReviewState struct {
	Repo   string
	Number int
	SHA    string
	Base   string
	State  string
	Reason string
	Why    string
	Until  time.Time
	Asked  time.Time
}

const pullReviewColumns = `id, repo, number, sha, base, by_hand, task, ask, state, result, why, asked_at, ended_at`

func scanPullReview(row scanner) (PullReview, error) {
	var r PullReview
	var ask, result, asked, ended string
	err := row.Scan(&r.ID, &r.Repo, &r.Number, &r.SHA, &r.Base, &r.ByHand, &r.Task, &ask, &r.State, &result, &r.Why, &asked, &ended)
	r.Ask, r.Asked, r.Ended = json.RawMessage(ask), parse(asked), parse(ended)
	if result != "" {
		r.Result = json.RawMessage(result)
	}
	return r, err
}

// AddPullReview queues t, the task that reviews the pull request r is of, along with r, asked at.
func (s *Store) AddPullReview(t Task, r PullReview, at time.Time) (Task, error) {
	t.Reviews, t.ReportOnly, t.WantsPR = fmt.Sprintf("%s#%d", r.Repo, r.Number), true, false
	return s.insert(t, func(tx *sql.Tx, id string) error {
		if _, err := tx.Exec(`INSERT INTO pull_reviews (repo, number, sha, base, by_hand, task, ask, asked_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			r.Repo, r.Number, r.SHA, r.Base, r.ByHand, id, string(r.Ask), stamp(at)); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE pull_review_states SET asked = '' WHERE repo = ? AND number = ?`, r.Repo, r.Number)
		return err
	})
}

// PullReviewOfTask is the review the task id runs, or ran.
func (s *Store) PullReviewOfTask(id string) (PullReview, error) {
	r, err := scanPullReview(s.read.QueryRow(`SELECT `+pullReviewColumns+` FROM pull_reviews WHERE task = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return r, fmt.Errorf("%w: a review by task %s", ErrNotFound, id)
	}
	return r, err
}

// PullReviews are the reviews asked of a pull request, the last first.
func (s *Store) PullReviews(repo string, number int) ([]PullReview, error) {
	return many(s.read, `SELECT `+pullReviewColumns+` FROM pull_reviews WHERE repo = ? AND number = ? ORDER BY id DESC`, scanPullReview, repo, number)
}

// OpenPullReviews are the reviews that wait or run, the oldest first.
func (s *Store) OpenPullReviews() ([]PullReview, error) {
	return many(s.read, `SELECT `+pullReviewColumns+` FROM pull_reviews WHERE state = ? ORDER BY id`, scanPullReview, ReviewOpen)
}

// PullReviewsDone are the reviews that ended with a verdict from from until to, the oldest first. It may also give a few of
// a moment before or after.
func (s *Store) PullReviewsDone(from, to time.Time) ([]PullReview, error) {
	return many(s.read, `SELECT `+pullReviewColumns+` FROM pull_reviews WHERE state = ? AND ended_at >= ? AND ended_at <= ? ORDER BY ended_at, id`, scanPullReview,
		ReviewDone, fromStamp(from), stamp(to.Add(margin)))
}

const pullReviewStateColumns = `repo, number, sha, base, state, reason, why, until, asked`

func scanPullReviewState(row scanner) (PullReviewState, error) {
	var v PullReviewState
	var until, asked string
	err := row.Scan(&v.Repo, &v.Number, &v.SHA, &v.Base, &v.State, &v.Reason, &v.Why, &until, &asked)
	v.Until, v.Asked = parse(until), parse(asked)
	return v, err
}

// PullReviewStateOf is where the review of a pull request stands, and whether kamar keeps one.
func (s *Store) PullReviewStateOf(repo string, number int) (PullReviewState, bool, error) {
	v, err := scanPullReviewState(s.read.QueryRow(`SELECT `+pullReviewStateColumns+` FROM pull_review_states WHERE repo = ? AND number = ?`, repo, number))
	if errors.Is(err, sql.ErrNoRows) {
		return v, false, nil
	}
	return v, err == nil, err
}

// SetPullReviewState keeps where the review of a pull request stands, but for Asked, which stays as it is, and says
// whether that changed.
func (s *Store) SetPullReviewState(v PullReviewState) (bool, error) {
	until := ""
	if !v.Until.IsZero() {
		until = stamp(v.Until)
	}
	n, err := rows(s.db.Exec(`INSERT INTO pull_review_states (repo, number, sha, base, state, reason, why, until) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (repo, number) DO UPDATE SET sha = excluded.sha, base = excluded.base, state = excluded.state, reason = excluded.reason,
			why = excluded.why, until = excluded.until
		WHERE sha != excluded.sha OR base != excluded.base OR state != excluded.state OR reason != excluded.reason OR why != excluded.why OR until != excluded.until`,
		v.Repo, v.Number, v.SHA, v.Base, v.State, v.Reason, v.Why, until))
	return n > 0, err
}

// DropPullReviewState forgets where the review of a pull request stands, as once it is merged or its author is no longer
// one of those kamar reviews; the reviews it had stay.
func (s *Store) DropPullReviewState(repo string, number int) error {
	_, err := s.db.Exec(`DELETE FROM pull_review_states WHERE repo = ? AND number = ?`, repo, number)
	return err
}

// PullReviewStates are where the reviews of the pull requests of a repository stand, or of every one when empty.
func (s *Store) PullReviewStates(repo string) ([]PullReviewState, error) {
	return many(s.read, `SELECT `+pullReviewStateColumns+` FROM pull_review_states WHERE ? IN ('', repo) ORDER BY repo, number`, scanPullReviewState, repo)
}

// AskPullReview keeps that the user asked at to have a pull request reviewed as it is now.
func (s *Store) AskPullReview(repo string, number int, at time.Time) error {
	_, err := s.db.Exec(`INSERT INTO pull_review_states (repo, number, asked) VALUES (?, ?, ?)
		ON CONFLICT (repo, number) DO UPDATE SET asked = excluded.asked`, repo, number, stamp(at))
	return err
}

// StoppedByKamar says kamar stopped the review on its own, as when its pull request changed, and Why says for what; one
// a person stopped has no Why.
func (r PullReview) StoppedByKamar() bool { return r.State == ReviewStopped && r.Why != "" }

// settleReviews takes the tasks that review a pull request and ended, however they did, out of the tasks, once their
// reviews have what came of them: they are work kamar does on a pull request, which keeps it, and no task of the user's
// to read, decide on or go on with.
func settleReviews(db execer) error {
	if _, err := db.Exec(`UPDATE pull_reviews SET ended_at = ?, state = CASE t.state WHEN 'done' THEN 'done' WHEN 'cancelled' THEN 'stopped' ELSE 'failed' END,
		why = CASE WHEN t.state = 'done' THEN ''
			WHEN t.state = 'cancelled' THEN CASE WHEN json_valid(t.stopped) AND json_extract(t.stopped, '$.by') = 'kamar' THEN coalesce(json_extract(t.stopped, '$.reason'), 'kamar') ELSE '' END
			WHEN t.error != '' THEN t.error
			WHEN json_valid(t.report) THEN coalesce(json_extract(t.report, '$.Why'), '') ELSE '' END,
		result = CASE WHEN json_valid(t.report) THEN coalesce(json_extract(t.report, '$.PullReview'), '') ELSE '' END
		FROM tasks t WHERE t.id = pull_reviews.task AND pull_reviews.state = 'open' AND t.state IN `+endedStates, stamp(time.Now())); err != nil {
		return err
	}
	const over = `(SELECT t.id FROM tasks t JOIN pull_reviews r ON r.task = t.id WHERE r.state != 'open')`
	for _, table := range []string{"live_changes", "task_costs", "task_measures"} {
		if _, err := db.Exec(`DELETE FROM ` + table + ` WHERE task IN ` + over); err != nil {
			return err
		}
	}
	_, err := db.Exec(`DELETE FROM tasks WHERE id IN ` + over)
	return err
}

// NoReviewsWorker is the flag that keeps, by computer, the version of a kamar worker there of before the reviews of pull
// requests, which would take one for any other task: it is handed none until it is updated.
func NoReviewsWorker(machine string) string { return "no-reviews-worker:" + machine }
