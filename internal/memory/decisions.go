package memory

import (
	"slices"

	"github.com/17tayyy/kamar/internal/memory/note"
)

// DecisionNote is a note of kind decision of the brain: what the user decided for a project, where it is kept, and the
// files it applies to.
type DecisionNote struct {
	Path        string   `json:"path"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	AppliesTo   []string `json:"applies_to,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Content     string   `json:"-"`
}

// Decisions are the decision notes of these shelves that are not archived, by path.
func (b Brain) Decisions(shelves []string) []DecisionNote {
	files, err := b.Store.BrainFiles()
	if err != nil {
		return nil
	}
	var out []DecisionNote
	for _, f := range files {
		shelf, archived := ShelfOf(f.Path)
		if archived || !IsNote(f.Path) || !slices.Contains(shelves, shelf) {
			continue
		}
		if d, ok := DecisionOf(f.Path, f.Content); ok {
			out = append(out, d)
		}
	}
	return out
}

// DecisionOf is the note at path as a decision, when it is one.
func DecisionOf(path string, content []byte) (DecisionNote, bool) {
	n, err := note.Parse(content)
	if err != nil || n.Kind != note.Decision || n.Name == "" {
		return DecisionNote{}, false
	}
	return DecisionNote{Path: path, Name: n.Name, Description: n.Description, AppliesTo: n.AppliesTo, Tags: n.Tags, Content: string(content)}, true
}
