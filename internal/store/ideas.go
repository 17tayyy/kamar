package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Capture is a file kept with an idea, an issue of kamar's own or the task of one: ID is its name in CapturesDir.
type Capture struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
	Size int    `json:"size"`
}

// CapturesDir is where kamar keeps the captures, under its data.
func CapturesDir(data string) string { return filepath.Join(data, "captures") }

// IdeaState is what became of an idea.
type IdeaState string

const (
	IdeaOpen    IdeaState = "open"
	IdeaIssue   IdeaState = "issue"
	IdeaDropped IdeaState = "dropped"
)

// Where an idea was noted down.
const (
	FromApp     = "app"
	FromSession = "session"
)

// Idea is something half thought: what the user wrote, with its captures, and of which project, if they said.
type Idea struct {
	ID      string
	Text    string
	Files   []Capture
	Project string
	// Origin is FromApp or FromSession, with Session the one it came from.
	Origin  string
	Session string
	State   IdeaState
	// Issue is the reference of the issue it became, when it did.
	Issue    string
	Position int
	Created  time.Time
	Edited   time.Time
}

var (
	// ErrNoIdea and ErrNoIssue mark an idea and an issue of its own kamar does not have.
	ErrNoIdea  = errors.New("no such idea")
	ErrNoIssue = errors.New("no such issue of kamar's own")
	// ErrState marks what cannot be done to an idea or an issue as it stands.
	ErrState = errors.New("not as it stands")
)

const ideaColumns = `id, text, files, project, origin, session, state, coalesce((SELECT ref FROM own_issues WHERE idea = ideas.id ORDER BY created_at DESC, rowid DESC LIMIT 1), ''),
	position, created_at, edited`

func scanIdea(row scanner) (Idea, error) {
	var i Idea
	var files, created, edited string
	err := row.Scan(&i.ID, &i.Text, &files, &i.Project, &i.Origin, &i.Session, &i.State, &i.Issue, &i.Position, &created, &edited)
	_ = json.Unmarshal([]byte(files), &i.Files)
	i.Created, i.Edited = parse(created), parse(edited)
	return i, err
}

// Ideas are all the ideas in their order, whatever became of each.
func (s *Store) Ideas() ([]Idea, error) {
	return many(s.read, `SELECT `+ideaColumns+` FROM ideas ORDER BY position, created_at, rowid`, scanIdea)
}

// OpenIdeas are the ideas that wait to be made an issue or dropped, in their order.
func (s *Store) OpenIdeas() ([]Idea, error) {
	return many(s.read, `SELECT `+ideaColumns+` FROM ideas WHERE state = ? ORDER BY position, created_at, rowid`, scanIdea, IdeaOpen)
}

func (s *Store) GetIdea(id string) (Idea, error) {
	i, err := scanIdea(s.read.QueryRow(`SELECT `+ideaColumns+` FROM ideas WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return i, fmt.Errorf("%w: %s", ErrNoIdea, id)
	}
	return i, err
}

// AddIdea notes an idea down, the first of them all.
func (s *Store) AddIdea(i Idea) (Idea, error) {
	if strings.TrimSpace(i.Text) == "" && len(i.Files) == 0 {
		return i, errors.New("say what the idea is")
	}
	if i.Origin == "" {
		i.Origin = FromApp
	}
	now := time.Now().UTC()
	i.State, i.Created, i.Edited = IdeaOpen, now.Truncate(time.Second), now
	var err error
	for range 5 {
		i.ID = newID()
		err = s.db.QueryRow(`INSERT INTO ideas (id, text, files, project, origin, session, state, created_at, edited, position)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, (SELECT coalesce(min(position), 1) - 1 FROM ideas)) RETURNING position`,
			i.ID, i.Text, asJSON(i.Files), i.Project, i.Origin, i.Session, i.State, stamp(now), exactly(now)).Scan(&i.Position)
		if err == nil || !isUnique(err) {
			break
		}
	}
	return i, err
}

// EditIdea rewrites what an open idea says, its captures and its project.
func (s *Store) EditIdea(id, text string, files []Capture, project string) error {
	if strings.TrimSpace(text) == "" && len(files) == 0 {
		return errors.New("say what the idea is")
	}
	res, err := s.db.Exec(`UPDATE ideas SET text = ?, files = ?, project = ?, edited = ? WHERE id = ? AND state = ?`,
		text, asJSON(files), project, exactly(time.Now()), id, IdeaOpen)
	return affected(res, err, s.ideaIs(id, "only an open idea can be edited"))
}

// DropIdea puts an open idea aside, and RestoreIdea takes it back.
func (s *Store) DropIdea(id string) error {
	return s.setIdea(id, IdeaOpen, IdeaDropped, "only an open idea can be dropped")
}

func (s *Store) RestoreIdea(id string) error {
	return s.setIdea(id, IdeaDropped, IdeaOpen, "only a dropped idea can be taken back")
}

func (s *Store) setIdea(id string, from, to IdeaState, why string) error {
	res, err := s.db.Exec(`UPDATE ideas SET state = ?, edited = ? WHERE id = ? AND state = ?`, to, exactly(time.Now()), id, from)
	return affected(res, err, s.ideaIs(id, why))
}

// ideaIs is why nothing was done to an idea: it is not there, or how it stands, with why.
func (s *Store) ideaIs(id, why string) error {
	i, err := s.GetIdea(id)
	if err != nil {
		return err
	}
	switch i.State {
	case IdeaIssue:
		return fmt.Errorf("%w: the idea is the issue %s now, and %s", ErrState, i.Issue, why)
	case IdeaDropped:
		return fmt.Errorf("%w: the idea is dropped, and %s", ErrState, why)
	}
	return fmt.Errorf("%w: %s", ErrState, why)
}

// MoveIdea puts an open idea at index of the open ones, from 0; one past the end puts it last.
func (s *Store) MoveIdea(id string, index int) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	type placed struct {
		id string
		at int
	}
	all, err := many(tx, `SELECT id, position FROM ideas WHERE state = ? ORDER BY position, created_at, rowid`, func(row scanner) (placed, error) {
		var p placed
		return p, row.Scan(&p.id, &p.at)
	}, IdeaOpen)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(all, func(p placed) bool { return p.id == id })
	if at < 0 {
		return fmt.Errorf("%w: %s is no open idea", ErrState, id)
	}
	first, moved := all[0].at, all[at]
	all = slices.Delete(all, at, at+1)
	all = slices.Insert(all, min(max(index, 0), len(all)), moved)
	for i, p := range all {
		if _, err := tx.Exec(`UPDATE ideas SET position = ? WHERE id = ?`, first+i, p.id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// CaptureUsed says whether an idea, an issue or a task still has the capture id.
func (s *Store) CaptureUsed(id string) (bool, error) {
	var n int
	like := `%"id":"` + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(id) + `"%`
	err := s.read.QueryRow(`SELECT (SELECT count(*) FROM ideas WHERE files LIKE ?1 ESCAPE '\') + (SELECT count(*) FROM own_issues WHERE files LIKE ?1 ESCAPE '\')
		+ (SELECT count(*) FROM tasks WHERE files LIKE ?1 ESCAPE '\')`, like).Scan(&n)
	return n > 0, err
}

func asJSON[T any](list []T) string {
	if list == nil {
		return "[]"
	}
	data, _ := json.Marshal(list)
	return string(data)
}

// exactly is a stamp that tells two changes of the same second apart, for Version to, always as long, for the latest to sort last.
func exactly(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000000000Z") }
