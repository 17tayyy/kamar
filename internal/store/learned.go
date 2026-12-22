package store

import (
	"encoding/json"
	"slices"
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
