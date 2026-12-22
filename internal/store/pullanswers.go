package store

import (
	"errors"
	"fmt"
	"time"
)

// What the user answers to a decision of a pull request: leave it as it is, change it, or talk it over first.
const (
	AnswerKeep   = "keep"
	AnswerChange = "change"
	AnswerTalk   = "talk"
)

// PullAnswer is what the user answered to a decision a pull request's brief found, by the decision's id: their choice
// and why, the proposal of the note it made, the task it had go on, and, on someone else's pull request, the review
// comment kamar drafted, which goes to GitHub only once the user says so, and when it went, or that they dropped it.
type PullAnswer struct {
	Repo     string    `json:"repo"`
	Number   int       `json:"number"`
	ID       string    `json:"id"`
	What     string    `json:"what"`
	Instead  string    `json:"instead,omitempty"`
	Kind     string    `json:"kind,omitempty"`
	Choice   string    `json:"choice"`
	Note     string    `json:"note,omitempty"`
	Proposal string    `json:"proposal,omitempty"`
	Task     string    `json:"task,omitempty"`
	Draft    string    `json:"draft,omitempty"`
	Posted   time.Time `json:"posted,omitzero"`
	Dropped  bool      `json:"dropped,omitempty"`
	// ByKamar says kamar answered it alone with the recommended option, and the user may still change it.
	ByKamar bool `json:"by_kamar,omitempty"`
	// Cites is the decision note of the brain the question cited when it was answered, if any.
	Cites string    `json:"cites,omitempty"`
	At    time.Time `json:"at"`
}

// Drafted says whether the answer has a review comment that waits for the user's OK to go to GitHub.
func (a PullAnswer) Drafted() bool { return a.Draft != "" && a.Posted.IsZero() && !a.Dropped }

// ErrAnswered marks a decision of a pull request the user already settled.
var ErrAnswered = errors.New("already answered")

// AnswerPull keeps what the user answered to a decision of a pull request. Only a decision left to talk over, or one
// kamar answered alone, may be answered again; one settled returns ErrAnswered.
func (s *Store) AnswerPull(a PullAnswer) error {
	if a.At.IsZero() {
		a.At = time.Now()
	}
	a.At = a.At.UTC().Truncate(time.Second)
	res, err := s.db.Exec(`INSERT INTO pull_answers (repo, number, id, what, instead, kind, choice, note, proposal, task, draft, by_kamar, cites, at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (repo, number, id) DO UPDATE SET what = excluded.what, instead = excluded.instead, kind = excluded.kind,
			choice = excluded.choice, note = excluded.note,
			proposal = excluded.proposal, task = excluded.task, draft = excluded.draft, by_kamar = excluded.by_kamar, cites = excluded.cites, at = excluded.at
		WHERE pull_answers.choice = ? OR (pull_answers.by_kamar = 1 AND excluded.by_kamar = 0)`,
		a.Repo, a.Number, a.ID, a.What, a.Instead, a.Kind, a.Choice, a.Note, a.Proposal, a.Task, a.Draft, a.ByKamar, a.Cites, stamp(a.At), AnswerTalk)
	return affected(res, err, fmt.Errorf("the decision %s of %s#%d is %w", a.ID, a.Repo, a.Number, ErrAnswered))
}

// SetPullAnswerDone keeps what came of an answer once kamar acted on it: the proposal of its note and the task it had
// go on.
func (s *Store) SetPullAnswerDone(repo string, number int, id, proposal, task string) error {
	res, err := s.db.Exec(`UPDATE pull_answers SET proposal = ?, task = ? WHERE repo = ? AND number = ? AND id = ?`, proposal, task, repo, number, id)
	return affected(res, err, fmt.Errorf("no answer to the decision %s of %s#%d: %w", id, repo, number, ErrNotFound))
}

// PostedDraft keeps that the review comment of an answer went to GitHub as body.
func (s *Store) PostedDraft(repo string, number int, id, body string, at time.Time) error {
	res, err := s.db.Exec(`UPDATE pull_answers SET draft = ?, posted = ? WHERE repo = ? AND number = ? AND id = ? AND posted = '' AND dropped = 0`,
		body, stamp(at), repo, number, id)
	return affected(res, err, fmt.Errorf("the decision %s of %s#%d has no draft that waits: %w", id, repo, number, ErrNotFound))
}

// DropDraft keeps that the user does not want the review comment of an answer to go to GitHub.
func (s *Store) DropDraft(repo string, number int, id string) error {
	res, err := s.db.Exec(`UPDATE pull_answers SET dropped = 1 WHERE repo = ? AND number = ? AND id = ? AND draft != '' AND posted = ''`, repo, number, id)
	return affected(res, err, fmt.Errorf("the decision %s of %s#%d has no draft that waits: %w", id, repo, number, ErrNotFound))
}

// PullAnswers are the answers to the decisions of a pull request, or of every pull request when number is 0, by the
// pull request as "owner/name#n" and the decision's id.
func (s *Store) PullAnswers(repo string, number int) (map[string]map[string]PullAnswer, error) {
	rows, err := s.read.Query(`SELECT repo, number, id, what, instead, kind, choice, note, proposal, task, draft, posted, dropped, by_kamar, cites, at FROM pull_answers
		WHERE (? = '' OR repo = ?) AND (? = 0 OR number = ?)`, repo, repo, number, number)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[string]PullAnswer{}
	for rows.Next() {
		var a PullAnswer
		var posted, at string
		if err := rows.Scan(&a.Repo, &a.Number, &a.ID, &a.What, &a.Instead, &a.Kind, &a.Choice, &a.Note, &a.Proposal, &a.Task, &a.Draft, &posted, &a.Dropped, &a.ByKamar, &a.Cites, &at); err != nil {
			return nil, err
		}
		a.Posted, a.At = parse(posted), parse(at)
		k := fmt.Sprintf("%s#%d", a.Repo, a.Number)
		if out[k] == nil {
			out[k] = map[string]PullAnswer{}
		}
		out[k][a.ID] = a
	}
	return out, rows.Err()
}
