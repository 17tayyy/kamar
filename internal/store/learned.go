package store

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// What came of a note a task learned.
const (
	// NoteKept is a note kamar wrote in the brain on its own, once the reviewer of the notes approved it.
	NoteKept = "kept"
	// NoteDropped is a note the reviewer of the notes judged not worth keeping, for its Reason.
	NoteDropped = "dropped"
	// NoteWaiting is a note that waits on a proposal, for the reviewer of the notes or, with review_notes off, for the
	// user: a preference of theirs, a note that takes the name of one the brain has, or one nobody reviewed.
	NoteWaiting = "waiting"
	// NoteAccepted and NoteRejected are a note that waited and the user approved, which is in the brain, or did not.
	NoteAccepted = "accepted"
	NoteRejected = "rejected"
)

// Why a note waits, besides memory.Defect, for one that waits with the issue that fixes what it works around.
const (
	WaitsPreference = "preference"
	WaitsChange     = "changes-note"
	WaitsMerge      = "merges-notes"
	WaitsUnreviewed = "not-reviewed"
)

// FailsChecks is why kamar drops a note a task learned that does not pass the checks the brain makes of a note an
// agent writes, which Why says.
const FailsChecks = "checks"

// NoteTooLong is why kamar drops a new version of a note too long for the agents to be shown it whole.
const NoteTooLong = "larga"

// Why kamar does not keep what a task learned for what the user said: the note it changes is one they corrected since the
// task was given the brain, or it says again what they had forgotten.
const (
	UserCorrected = "corregida"
	UserForgot    = "olvidada"
)

// Replaced is why a note a task learned is not kept when a proposal on the same note that no task learned, such as a fix
// or an archive of it, took its place while it waited.
const Replaced = "replaced"

// LearnedNote is what came of a note a task learned: kept in the brain at Path, dropped for Reason, or waiting for
// the user on Proposal, Reason saying why; Why is the reviewer's line on it. Stale is when kamar's check of the brain
// first found a note it kept on its own out of date.
type LearnedNote struct {
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	Shelf       string    `json:"shelf"`
	Outcome     string    `json:"outcome"`
	Reason      string    `json:"reason,omitempty"`
	Why         string    `json:"why,omitempty"`
	Path        string    `json:"path,omitempty"`
	Proposal    string    `json:"proposal,omitempty"`
	At          time.Time `json:"at"`
	Stale       time.Time `json:"stale,omitzero"`
	// Unjudged says that it was dropped with nobody judging it not worth keeping, because the brain had a note of its name
	// or could not take it once the user approved it: when its task ends again it may still go in or be proposed.
	Unjudged bool `json:"unjudged,omitempty"`
}

// learnedFlag is the flag that keeps what came of the notes of a task, after its id.
const learnedFlag = "learned:"

// LearnedOf is what came of the notes a task learned, none before kamar settled them.
func (s *Store) LearnedOf(task string) ([]LearnedNote, error) {
	v, _, err := s.Flag(learnedFlag + task)
	if err != nil || v == "" {
		return nil, err
	}
	var out []LearnedNote
	return out, json.Unmarshal([]byte(v), &out)
}

// SetLearned keeps what came of the notes a task learned.
func (s *Store) SetLearned(task string, notes []LearnedNote) error {
	data, err := json.Marshal(notes)
	if err != nil {
		return err
	}
	return s.SetFlag(learnedFlag+task, string(data))
}

// Learned is what came of the notes every task learned, by the task's id.
func (s *Store) Learned() (map[string][]LearnedNote, error) {
	flags, err := s.FlagsWith(learnedFlag)
	if err != nil {
		return nil, err
	}
	out := map[string][]LearnedNote{}
	for id, v := range flags {
		var notes []LearnedNote
		if json.Unmarshal([]byte(v), &notes) == nil {
			out[id] = notes
		}
	}
	return out, nil
}

// fixesFlag is the flag that keeps the fixes kamar proposed of a task, or of a note of the brain by its path, after it.
const fixesFlag = "fixes:"

// FixesOf are the fixes kamar proposed of a task or a note, which it does not propose again.
func (s *Store) FixesOf(of string) ([]string, error) {
	v, _, err := s.Flag(fixesFlag + of)
	if err != nil || v == "" {
		return nil, err
	}
	var out []string
	return out, json.Unmarshal([]byte(v), &out)
}

// AddFixes keeps that kamar proposed these fixes of a task or a note.
func (s *Store) AddFixes(of string, fixes ...string) error {
	had, err := s.FixesOf(of)
	if err != nil {
		return err
	}
	for _, f := range fixes {
		if !slices.Contains(had, f) {
			had = append(had, f)
		}
	}
	data, err := json.Marshal(had)
	if err != nil {
		return err
	}
	return s.SetFlag(fixesFlag+of, string(data))
}

// LearnedIn is what came of the notes the tasks of ids learned, by task.
func (s *Store) LearnedIn(ids []string) (map[string][]LearnedNote, error) {
	type kept struct {
		task  string
		notes []LearnedNote
	}
	found, err := many(s.read, `SELECT f.name, f.value FROM json_each(?) t CROSS JOIN flags f ON f.name = ? || t.value WHERE f.value != ''`, func(row scanner) (kept, error) {
		var name, value string
		if err := row.Scan(&name, &value); err != nil {
			return kept{}, err
		}
		k := kept{task: strings.TrimPrefix(name, learnedFlag)}
		// One that does not parse is of no use, and Learned leaves it out too.
		_ = json.Unmarshal([]byte(value), &k.notes)
		return k, nil
	}, jsonList(ids), learnedFlag)
	out := make(map[string][]LearnedNote, len(found))
	for _, k := range found {
		out[k.task] = k.notes
	}
	return out, err
}
