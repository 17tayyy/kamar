package memory

import (
	"path/filepath"
	"slices"

	"github.com/17tayyy/kamar/internal/memory/note"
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
	_, project, _ := b.workNotes(shelves, repo)
	return rank(text, repo, project)
}

// RankNotes is Rank over any notes, such as those of a shelf on disk.
func RankNotes(text, repo string, notes []*note.Note) []Ranked { return rank(text, repo, notes) }

func rank(text, repo string, notes []*note.Note) []Ranked {
	return order(notes, search.Notes(notes).Scores(search.Query{Text: text, Repo: repo}))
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
	out := order(notes, search.New(docs).Scores(q))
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
