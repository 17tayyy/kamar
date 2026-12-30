package memory

import (
	"time"

	wongmemory "github.com/17tayyy/wong/memory"
	"github.com/17tayyy/wong/memory/note"
	"github.com/17tayyy/wong/memory/search"

	"github.com/17tayyy/kamar/internal/memory/notemarks"
)

// Rank is the pitfalls, preferences and decisions of these shelves for a text on the repository named repo: those
// that have to do with it first, by score, and the rest as ForWork orders them when there is no text. A note scores as
// the search scores it.
func (b Brain) Rank(text string, shelves []string, repo string) []wongmemory.Ranked {
	_, project, paths, _ := b.workNotes(shelves, repo)
	return b.rank(text, repo, project, paths)
}

// rank orders notes for a text as the search scores them, each moved by its utility when b.Use says so.
func (b Brain) rank(text, repo string, notes []*note.Note, paths map[*note.Note]string) []wongmemory.Ranked {
	scores := search.Notes(notes).Scores(search.Query{Text: text, Repo: repo})
	if u := b.utilities(); u.Weight > 0 {
		of := make([]string, len(notes))
		for i, n := range notes {
			of[i] = paths[n]
		}
		search.Nudge(scores, u.For(of), u.Weight)
	}
	return wongmemory.Order(notes, scores)
}

// utilities are the notes' utilities kamar keeps, for its search to move each note by, when b.Use says so; none
// otherwise.
func (b Brain) utilities() search.Utilities {
	if b.Use == nil || b.Store == nil || b.Use.Weight() == 0 {
		return search.Utilities{}
	}
	of, err := notemarks.Load(b.Store, *b.Use, time.Now())
	if err != nil {
		return search.Utilities{}
	}
	return notemarks.Utilities(of, *b.Use)
}
