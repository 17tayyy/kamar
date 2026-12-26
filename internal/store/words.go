package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/memory/lead"
)

// The kinds of what the user says of a note.
const (
	Corrected = "corrected"
	Forgotten = "forgotten"
)

// How the rewriting of a note the user corrected goes: it waits for the plan or for its next try, an agent is at it, it
// is done, or it could not be done and the note stays with the user's words in front.
const (
	WordsWaiting   = "waiting"
	WordsRewriting = "rewriting"
	WordsDone      = "done"
	WordsFailed    = "failed"
)

// Words is what the user said of the note at Path, which Origin says where it was then: Said, their words correcting it,
// or none for a note they had forgotten. Before is the note as it was, or as they taught it for one that is Taught, Sha and Seq the last version kamar wrote of it,
// also while its rewriting is undone, SaidSeq the one that brought the words, and Links what forgetting it changed in
// other notes.
type Words struct {
	ID        int64
	Path      string
	Origin    string
	Kind      string
	Said      string
	At        time.Time
	State     string
	Tries     int
	Next      time.Time
	Why       string
	Before    []byte
	BeforeSha string
	LeadSha   string
	Sha       string
	Op        string
	SaidSeq   int64
	Seq       int64
	Links     []Relinked
	Replaces  int64
}

// TeachOp is the kind of the operation with which the user teaches a note.
const TeachOp = "teach"

// Taught says whether the words are a whole note the user taught, and not what they said of one there was. An agent puts it
// in order as it writes again one they corrected.
func (w Words) Taught() bool { return w.Kind == Corrected && strings.HasPrefix(w.Op, TeachOp+":") }

// asSaid says whether a note's content is still as the user's words left it, before any agent wrote it from them.
func (w Words) asSaid(content []byte) bool {
	if w.Taught() {
		return Sha(content) == w.LeadSha
	}
	return lead.Leads(content, w.Said)
}

// Relinked is a note that linked to one the user had forgotten: as it was, and the version left without the links.
type Relinked struct {
	Path   string `json:"path"`
	Before string `json:"before"`
	Sha    string `json:"sha"`
}

const wordsColumns = `id, path, origin, kind, said, at, state, tries, next_at, why, before, before_sha, lead_sha, sha, op, said_seq, seq, links, replaces`

func scanWords(row scanner) (Words, error) {
	var w Words
	var at, next, links string
	err := row.Scan(&w.ID, &w.Path, &w.Origin, &w.Kind, &w.Said, &at, &w.State, &w.Tries, &next, &w.Why, &w.Before, &w.BeforeSha, &w.LeadSha,
		&w.Sha, &w.Op, &w.SaidSeq, &w.Seq, &links, &w.Replaces)
	w.At, w.Next = parse(at), parse(next)
	if err == nil && links != "" {
		err = json.Unmarshal([]byte(links), &w.Links)
	}
	return w, err
}

// NoteWords are what the user said that holds now, the oldest first.
func (s *Store) NoteWords() ([]Words, error) { return liveWords(s.read) }

func liveWords(q queries) ([]Words, error) {
	return many(q, `SELECT `+wordsColumns+` FROM note_words WHERE ended = '' ORDER BY id`, scanWords)
}

// WordsOn is what the user said of the note at path that holds now, or nil.
func (s *Store) WordsOn(path string) (*Words, error) {
	w, err := scanWords(s.read.QueryRow(`SELECT `+wordsColumns+` FROM note_words WHERE path = ? AND ended = ''`, path))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &w, err
}

// WordsHeld are the words with this id wherever their note is now, or nil when they hold no more.
func (s *Store) WordsHeld(id int64) (*Words, error) {
	w, err := scanWords(s.read.QueryRow(`SELECT `+wordsColumns+` FROM note_words WHERE id = ? AND ended = ''`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &w, err
}

// heldAt is the correction that held at a version of the note at a path, 0 when none did.
const heldAt = `SELECT COALESCE(MAX(h.words), 0) FROM note_held h JOIN note_words w ON w.id = h.words AND w.kind = '` + Corrected + `'
	WHERE h.path = ? AND h.from_seq <= ? AND (h.to_seq = 0 OR h.to_seq > ?)`

// WordsAt is the correction that held at the version seq of the note at path, or 0.
func (s *Store) WordsAt(path string, seq int64) (int64, error) {
	var id int64
	err := s.read.QueryRow(heldAt, path, seq, seq).Scan(&id)
	return id, err
}

// WordsBefore is what the user had said of a note that w took the place of, or nil.
func (s *Store) WordsBefore(w Words) (*Words, error) {
	was, err := scanWords(s.read.QueryRow(`SELECT `+wordsColumns+` FROM note_words WHERE id = ?`, w.Replaces))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &was, err
}

// SayOfNote writes files as one operation, as ApplyBrain does, and with them what the user said of the note at w.Path, in the
// place of what they had said of it.
func (s *Store) SayOfNote(writes []BrainWrite, machine, op string, w Words) ([]string, error) {
	return s.sayOfNote(writes, machine, op, w, nil)
}

// SayTaught is SayOfNote for what the user taught with the words id, which was of the note at w.Path: the one they taught
// goes. It writes nothing and returns ErrUnsaid when no agent is at those words any more.
func (s *Store) SayTaught(id int64, writes []BrainWrite, machine, op string, w Words) ([]string, error) {
	return s.sayOfNote(writes, machine, op, w, func(tx *sql.Tx) error {
		// Brought back, as undoing this does, the note stays as they taught it.
		res, err := tx.Exec(`UPDATE note_words SET state = ?, rev = rev + 1 WHERE id = ? AND ended = '' AND state = ?`, WordsDone, id, WordsRewriting)
		return affected(res, err, ErrUnsaid)
	})
}

func (s *Store) sayOfNote(writes []BrainWrite, machine, op string, w Words, first func(*sql.Tx) error) ([]string, error) {
	links := ""
	if len(w.Links) > 0 {
		data, err := json.Marshal(w.Links)
		if err != nil {
			return nil, err
		}
		links = string(data)
	}
	w.Op, w.BeforeSha = op, Sha(w.Before)
	if w.Taught() {
		// There was no note before it.
		w.BeforeSha = ""
	}
	return s.applyBrain(writes, machine, op, func(tx *sql.Tx) error {
		if first != nil {
			if err := first(tx); err != nil {
				return err
			}
		}
		var replaces int64
		err := tx.QueryRow(`SELECT id FROM note_words WHERE path = ? AND ended = ''`, w.Path).Scan(&replaces)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		now := stamp(time.Now())
		if _, err := tx.Exec(`UPDATE note_words SET ended = ?, rev = rev + 1 WHERE id = ?`, now, replaces); err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO note_words (path, origin, kind, said, at, state, before, before_sha, lead_sha, sha, op, said_seq, seq, links, replaces)
			SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, seq, seq, ?, ? FROM (SELECT MAX(seq) AS seq FROM brain_history WHERE path = ?)`,
			w.Path, w.Path, w.Kind, w.Said, now, w.State, w.Before, w.BeforeSha, w.Sha, w.Sha, op, links, replaces, w.Path)
		return err
	})
}

// RewritingUndone is why a note stays as the user's words left it when somebody undid what an agent made of them.
const RewritingUndone = "its rewriting was undone"

// ErrUnsaid is how a rewriting ends when the user undid or replaced their words, or had the note forgotten, meanwhile.
var ErrUnsaid = errors.New("what the user said no longer holds")

// Rewritten writes files as one operation, as ApplyBrain does, once the agent at the words with this id rewrote their
// note, now at version sha, or none when it had changed since kamar last wrote it: the words then keep the version with
// them in front, which is not the note's, so that they are not undone over that change. It writes nothing and returns
// ErrUnsaid when they hold no more.
func (s *Store) Rewritten(id int64, sha string, writes []BrainWrite, machine, op string) ([]string, error) {
	return s.applyBrain(writes, machine, op, func(tx *sql.Tx) error {
		res, err := tx.Exec(`UPDATE note_words SET state = ?, sha = COALESCE(NULLIF(?, ''), lead_sha), why = '', next_at = '', rev = rev + 1,
			seq = (SELECT MAX(seq) FROM brain_history WHERE path = note_words.path) WHERE id = ? AND ended = '' AND state = ?`,
			WordsDone, sha, id, WordsRewriting)
		return affected(res, err, ErrUnsaid)
	})
}

// SetRewriting keeps how the rewriting of the note with these words goes, and returns ErrUnsaid when they hold no more.
func (s *Store) SetRewriting(id int64, state, why string, tries int, next time.Time) error {
	res, err := s.db.Exec(`UPDATE note_words SET state = ?, why = ?, tries = ?, next_at = ?, rev = rev + 1 WHERE id = ? AND ended = ''`,
		state, why, tries, stampOrNone(next), id)
	return affected(res, err, ErrUnsaid)
}

// WordsHold says whether the words with this id still hold.
func (s *Store) WordsHold(id int64) bool {
	var n int
	return s.read.QueryRow(`SELECT COUNT(*) FROM note_words WHERE id = ? AND ended = ''`, id).Scan(&n) != nil || n > 0
}

// ResumeRewriting has the rewritings that were under way when kamar stopped wait to start again.
func (s *Store) ResumeRewriting() error {
	_, err := s.db.Exec(`UPDATE note_words SET state = ?, rev = rev + 1 WHERE ended = '' AND state = ?`, WordsWaiting, WordsRewriting)
	return err
}

// PutMoved writes a note a computer moved, the file it made and the one it removed, both or none, and what the user said of
// the note goes with it. When either file is now another version than the computer had, gone too, it writes nothing and
// returns the paths of those that are.
func (s *Store) PutMoved(made, removed BrainWrite, machine string) ([]string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var there bool
	if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM brain_files WHERE path = ? AND sha = ?)`, removed.Path, removed.Base).Scan(&there); err != nil {
		return nil, err
	} else if !there {
		return []string{removed.Path}, nil
	}
	at := stamp(time.Now())
	if _, conflict, err := putBrain(tx, made, at, machine, "push"); err != nil {
		return nil, err
	} else if conflict {
		return []string{made.Path}, nil
	}
	if _, _, err := putBrain(tx, removed, at, machine, "remove"); err != nil {
		return nil, err
	}
	if err := followNotes(tx, []BrainWrite{made, removed}, ""); err != nil {
		return nil, err
	}
	return nil, tx.Commit()
}

// followNotes keeps what the user said in step with the files an operation wrote. Their words go where their note goes.
// They no longer hold once the note is again as it was before them, nor a note's being forgotten once it is written
// again, and hold again once the note is back at what they left it. A note back at a version with the words in front of its
// text had its rewriting undone, and back at the one the agent left it is rewritten again; and one written anew with the
// words still in front, as by a computer that had it so while an agent wrote it again, there or where it moved it, is
// still to rewrite. What the user taught no longer holds once its note is gone, which was all of it. The note that was at
// settled, if any, has already the words it is to have.
func followNotes(tx *sql.Tx, writes []BrainWrite, settled string) error {
	written, made := filesOf(writes)
	live, err := liveWords(tx)
	if err != nil {
		return err
	}
	// moved are the words of the notes the operation took elsewhere, by where.
	moved := map[string]Words{}
	for _, w := range live {
		if content, wrote := written[w.Path]; wrote && content == nil && w.Kind == Corrected {
			if to := wentTo(w.Path, made); to != "" {
				moved[to] = w
			}
		}
	}
	for _, w := range writes {
		if settled != "" && (w.Path == settled || w.Path == wentTo(settled, made)) {
			continue
		}
		// A note that comes with words of its own keeps them, unless it is back with those the user said of it after them.
		m, came := moved[w.Path]
		held := m.ID
		if !came {
			if err := tx.QueryRow(`SELECT id FROM note_words WHERE path = ? AND ended = ''`, w.Path).Scan(&held); err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		if again, err := holdAgain(tx, w, held); err != nil {
			return err
		} else if again {
			delete(moved, w.Path)
		}
	}
	if live, err = liveWords(tx); err != nil {
		return err
	}
	for _, w := range live {
		content, wrote := written[w.Path]
		if content == nil {
			if goes := slices.ContainsFunc(slices.Collect(maps.Values(moved)), func(m Words) bool { return m.ID == w.ID }); wrote && w.Taught() && !goes {
				if err := endWords(tx, w, false); err != nil {
					return err
				}
			}
			continue
		}
		sha := Sha(content)
		switch {
		case sha == w.BeforeSha || w.Kind == Forgotten:
			if err := endWords(tx, w, sha == w.BeforeSha); err != nil {
				return err
			}
		case w.State == WordsDone && w.asSaid(content):
			// sha and seq stay at the agent's version, to know it if the note comes back to it.
			state, why := WordsWaiting, ""
			if had, err := hadVersion(tx, w.Path, sha, w.Seq-1); err != nil {
				return err
			} else if had || sha == w.LeadSha {
				state, why = WordsFailed, RewritingUndone
			}
			if err := setState(tx, w.ID, state, why); err != nil {
				return err
			}
		case w.State != WordsDone && !w.asSaid(content):
			var left string
			if err := tx.QueryRow(`SELECT sha FROM brain_history WHERE seq = ?`, w.Seq).Scan(&left); err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if left != sha {
				continue
			}
			if err := setState(tx, w.ID, WordsDone, ""); err != nil {
				return err
			}
		}
	}
	for to, w := range moved {
		if _, err := tx.Exec(`UPDATE note_words SET ended = ?, rev = rev + 1 WHERE path = ? AND ended = ''`, stamp(time.Now()), to); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE note_words SET path = ?, rev = rev + 1 WHERE id = ? AND ended = ''`, to, w.ID); err != nil {
			return err
		}
		if w.State == WordsDone && !w.Taught() && w.asSaid(written[to]) {
			if err := setState(tx, w.ID, WordsWaiting, ""); err != nil {
				return err
			}
		}
	}
	return nil
}

// filesOf is what an operation writes in each file, nil where it removes it, and the files it makes, but for the indexes.
func filesOf(writes []BrainWrite) (map[string][]byte, []string) {
	written := map[string][]byte{}
	var made []string
	for _, w := range writes {
		written[w.Path] = w.Content
		if w.Content != nil && w.Base == "" && path.Base(w.Path) != "MEMORY.md" {
			made = append(made, w.Path)
		}
	}
	return written, made
}

// hadVersion says whether the file at path had the version sha up to the change seq.
func hadVersion(tx *sql.Tx, path, sha string, seq int64) (bool, error) {
	var had bool
	err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM brain_history WHERE path = ? AND sha = ? AND seq <= ?)`, path, sha, seq).Scan(&had)
	return had, err
}

func setState(tx *sql.Tx, id int64, state, why string) error {
	_, err := tx.Exec(`UPDATE note_words SET state = ?, why = ?, tries = 0, next_at = '', rev = rev + 1 WHERE id = ?`, state, why, id)
	return err
}

// heldBefore is the correction that held the last time a note said what it was just written with, or 0, and whether it had
// said it before.
func heldBefore(tx *sql.Tx, w BrainWrite) (int64, bool, error) {
	var seq sql.NullInt64
	if err := tx.QueryRow(`SELECT MAX(seq) FROM brain_history WHERE path = ?1 AND sha = ?2 AND seq < (SELECT MAX(seq) FROM brain_history WHERE path = ?1)`,
		w.Path, Sha(w.Content)).Scan(&seq); err != nil || !seq.Valid {
		return 0, false, err
	}
	var id int64
	err := tx.QueryRow(heldAt, w.Path, seq.Int64, seq.Int64).Scan(&id)
	return id, true, err
}

// holdAgain has a correction that was undone hold again when a write brings its note back to a version it had while it
// held, as undoing the undoing does, in the place of those that hold now, live, or 0, and says whether it does. One the
// user gave later stays, though it leaves the note as one they undid did, and one of a note that is elsewhere by now stays
// with it: what is written where that note was is another.
func holdAgain(tx *sql.Tx, w BrainWrite, live int64) (bool, error) {
	if w.Content == nil {
		return false, nil
	}
	id, _, err := heldBefore(tx, w)
	if err != nil || id <= live {
		return false, err
	}
	if gone, err := ofAnother(tx, id, w.Path); err != nil || gone {
		return false, err
	}
	return true, holdInstead(tx, w.Path, id, Sha(w.Content), live)
}

// ofAnother says whether the correction with this id is of a note at another path than this one, as it holds there, or one
// that took its place does.
func ofAnother(tx *sql.Tx, id int64, path string) (bool, error) {
	var is bool
	err := tx.QueryRow(`WITH RECURSIVE after (id) AS (SELECT ? UNION SELECT w.id FROM note_words w JOIN after a ON w.replaces = a.id)
		SELECT EXISTS (SELECT 1 FROM note_words w JOIN after a ON a.id = w.id WHERE w.ended = '' AND w.path != ?)`, id, path).Scan(&is)
	return is, err
}

// holdInstead has the correction with this id hold of the note at path, now at version sha, in the place of those that do.
// It holds from this version on: who read the note in between did not know of it.
func holdInstead(tx *sql.Tx, path string, id int64, sha string, live int64) error {
	if _, err := tx.Exec(`UPDATE note_words SET ended = ?, rev = rev + 1 WHERE ended = '' AND (id = ? OR path = ?)`, stamp(time.Now()), live, path); err != nil {
		return err
	}
	_, err := tx.Exec(`UPDATE note_words SET ended = '', path = ?3, state = CASE state WHEN ?1 THEN ?2 ELSE state END, rev = rev + 1,
		said_seq = (SELECT MAX(seq) FROM brain_history WHERE path = ?3),
		seq = CASE sha WHEN ?4 THEN (SELECT MAX(seq) FROM brain_history WHERE path = ?3) ELSE seq END WHERE id = ?5`,
		WordsRewriting, WordsWaiting, path, sha, id)
	return err
}

// settle has just the correction with this id hold of the note at path, or none when it is 0 or of a note elsewhere.
func settle(tx *sql.Tx, path string, id int64, content []byte) error {
	var live int64
	if err := tx.QueryRow(`SELECT id FROM note_words WHERE path = ? AND ended = ''`, path).Scan(&live); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if live == id {
		return nil
	}
	if gone, err := ofAnother(tx, id, path); err != nil {
		return err
	} else if gone {
		id = 0
	}
	return holdInstead(tx, path, id, Sha(content), live)
}

// settleUndone leaves the notes an undoing wrote with the correction each had when it last said that, or with none. Those
// it brought back hold already; what is left are the ones that did not hold then.
func settleUndone(tx *sql.Tx, writes []BrainWrite) error {
	for _, w := range writes {
		if w.Content == nil {
			continue
		}
		id, was, err := heldBefore(tx, w)
		if err != nil {
			return err
		}
		if !was {
			continue
		}
		if err := settle(tx, w.Path, id, w.Content); err != nil {
			return err
		}
	}
	return nil
}

// wentTo is which of the files an operation made is the note it took from a path: the one of its name, as when it is
// archived or moves to another shelf, or the only one, as when it is renamed.
func wentTo(from string, made []string) string {
	for _, p := range made {
		if path.Base(p) == path.Base(from) {
			return p
		}
	}
	if len(made) == 1 && strings.HasSuffix(made[0], ".md") {
		return made[0]
	}
	return ""
}

// endWords ends what the user said, and with back has what it took the place of hold again.
func endWords(tx *sql.Tx, w Words, back bool) error {
	if _, err := tx.Exec(`UPDATE note_words SET ended = ?, rev = rev + 1 WHERE id = ?`, stamp(time.Now()), w.ID); err != nil {
		return err
	}
	if !back || w.Replaces == 0 {
		return nil
	}
	_, err := tx.Exec(`UPDATE note_words SET ended = '', path = ?, state = CASE state WHEN ? THEN ? ELSE state END, rev = rev + 1 WHERE id = ?`,
		w.Path, WordsRewriting, WordsWaiting, w.Replaces)
	return err
}

// EndWords ends what the user said of the note at path, as they decided otherwise since.
func (s *Store) EndWords(path string) error {
	_, err := s.db.Exec(`UPDATE note_words SET ended = ?, rev = rev + 1 WHERE path = ? AND ended = ''`, stamp(time.Now()), path)
	return err
}

// GiveBrain keeps that a task's agent is given the brain as it is now.
func (s *Store) GiveBrain(task string) error {
	_, err := s.db.Exec(`INSERT INTO brain_given (task, seq) SELECT ?, COALESCE(MAX(seq), 0) FROM brain_history WHERE true
		ON CONFLICT(task) DO UPDATE SET seq = excluded.seq`, task)
	return err
}

// BrainGiven is the latest version of the brain when a task was last given it, and whether kamar kept it.
func (s *Store) BrainGiven(task string) (int64, bool, error) {
	var seq int64
	err := s.read.QueryRow(`SELECT seq FROM brain_given WHERE task = ?`, task).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return seq, err == nil, err
}
