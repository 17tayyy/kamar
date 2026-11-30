package memory

import (
	"path"
	"path/filepath"
	"slices"
	"time"

	"github.com/17tayyy/kamar/internal/memory/note"
	"github.com/17tayyy/kamar/internal/memory/noteuse"
	"github.com/17tayyy/kamar/internal/memory/search"
)

// Ranked is a note of a project's shelves with how much it has to do with a text.
type Ranked struct {
	Note  *note.Note
	Score float64
	// Path is the note's file, when it was read from one.
	Path string
}

// relevantScore is the score from which a note has to do with the text.
const relevantScore = 2

// Relevant says whether the note has to do with the text it was ranked for.
func (r Ranked) Relevant() bool { return r.Score >= relevantScore }

// Rank is the pitfalls, preferences and decisions of these shelves for a text on the repository named repo: those
// that have to do with it first, by score, and the rest as ForWork orders them when there is no text. A note scores as
// the search scores it.
func (b Brain) Rank(text string, shelves []string, repo string) []Ranked {
	_, project, paths, _ := b.workNotes(shelves, repo)
	return b.rank(text, repo, project, paths)
}

// RankNotes is Rank over any notes, such as those of a shelf on disk, by the search alone.
func RankNotes(text, repo string, notes []*note.Note) []Ranked {
	return Brain{}.rank(text, repo, notes, nil)
}

// rank orders notes for a text as the search scores them, each moved by its utility when b.Use says so.
func (b Brain) rank(text, repo string, notes []*note.Note, paths map[*note.Note]string) []Ranked {
	scores := search.Notes(notes).Scores(search.Query{Text: text, Repo: repo})
	if u := b.utilities(); u.Weight > 0 {
		of := make([]string, len(notes))
		for i, n := range notes {
			of[i] = paths[n]
		}
		search.Nudge(scores, u.For(of), u.Weight)
	}
	return order(notes, scores)
}

// utilities are the notes' utilities kamar keeps, for its search to move each note by, when b.Use says so; none
// otherwise.
func (b Brain) utilities() search.Utilities {
	if b.Use == nil || b.Store == nil || b.Use.Weight() == 0 {
		return search.Utilities{}
	}
	of, err := noteuse.Load(b.Store, *b.Use, time.Now())
	if err != nil {
		return search.Utilities{}
	}
	return noteuse.Utilities(of, *b.Use)
}

// RankFolder is RankNotes over the notes of a folder of the brain on disk, such as projects/<id>, read as search.Folder
// keeps them, each with its path.
func RankFolder(brainDir, folder string, q search.Query) ([]Ranked, error) {
	entries, err := search.Folder(brainDir, folder)
	if err != nil {
		return nil, err
	}
	notes := make([]*note.Note, len(entries))
	docs := make([]search.Doc, len(entries))
	where := map[*note.Note]string{}
	for i, e := range entries {
		notes[i], docs[i] = e.Note(), e.Doc
		where[notes[i]] = filepath.Join(brainDir, folder, e.File)
	}
	scores := search.New(docs).Scores(q)
	if u := search.LoadUtilities(brainDir); u.Weight > 0 {
		of := make([]string, len(entries))
		for i, e := range entries {
			of[i] = path.Join(filepath.ToSlash(folder), e.File)
		}
		search.Nudge(scores, u.For(of), u.Weight)
	}
	out := order(notes, scores)
	for i := range out {
		out[i].Path = where[out[i].Note]
	}
	return out, nil
}

// order puts the notes that have to do with the text first, by score, and leaves the rest as they came.
func order(notes []*note.Note, scores []float64) []Ranked {
	out := make([]Ranked, len(notes))
	for i, n := range notes {
		out[i] = Ranked{Note: n, Score: scores[i]}
	}
	slices.SortStableFunc(out, func(a, b Ranked) int {
		switch {
		case a.Relevant() != b.Relevant():
			if a.Relevant() {
				return -1
			}
			return 1
		case !a.Relevant() || a.Score == b.Score:
			return 0
		case a.Score > b.Score:
			return -1
		}
		return 1
	})
	return out
}
