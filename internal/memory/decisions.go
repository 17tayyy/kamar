package memory

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/17tayyy/wong/memory/graph"
	"github.com/17tayyy/wong/memory/note"

	"github.com/17tayyy/kamar/internal/store"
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

// Overruled are the decisions of the shelves a project shares with others that a decision of its own, on the first of
// shelves, takes the place of for its repositories, by path, with the name of the one that does. The others that read
// those shelves still go by them.
func Overruled(files []store.BrainFile, shelves []string) map[string]string {
	if len(shelves) < 2 {
		return nil
	}
	replaced := map[string]string{}
	shared := map[string][]string{}
	for _, f := range files {
		shelf, archived := ShelfOf(f.Path)
		if archived || !IsNote(f.Path) || !slices.Contains(shelves, shelf) {
			continue
		}
		n, err := note.Parse(f.Content)
		if err != nil || n.Kind != note.Decision {
			continue
		}
		if shelf != shelves[0] {
			stem := strings.TrimSuffix(path.Base(f.Path), ".md")
			shared[f.Path] = []string{strings.ToLower(n.Name), strings.ToLower(stem)}
			continue
		}
		for _, name := range n.Supersedes {
			replaced[strings.ToLower(name)] = n.Name
		}
	}
	out := map[string]string{}
	for p, names := range shared {
		for _, name := range names {
			if by := replaced[name]; by != "" {
				out[p] = by
			}
		}
	}
	return out
}

// Decisions are the decision notes of these shelves that are not archived, by path, but those of a shared one that a
// decision of the project's own, the first of shelves, takes the place of.
func (b Brain) Decisions(shelves []string) []DecisionNote {
	files, err := b.Store.BrainFiles()
	if err != nil {
		return nil
	}
	overruled := Overruled(files, shelves)
	var out []DecisionNote
	for _, f := range files {
		shelf, archived := ShelfOf(f.Path)
		if archived || !IsNote(f.Path) || !slices.Contains(shelves, shelf) || overruled[f.Path] != "" {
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

// pullWordsRE is what the notes of the decisions of pull requests all say, as package strange writes them: the pull
// request each was decided or confirmed on, with its address and title, and the labels of its parts.
var pullWordsRE = regexp.MustCompile(`(?m)^(?:(?:Decided|Confirmed) on reviewing \S* \(".*?"\)\.|(?:Decidido|Confirmado) al repasar \S* \(«.*?»\)\.)|` +
	`^(?:It stays|Turned down|Why|It said before|Se queda|Descartado|Por qué|Antes decía):`)

// decided is a decision note with only what was decided in its body, and any other note as it is.
func decided(n graph.Note) graph.Note {
	if n.Kind != note.Decision {
		return n
	}
	bare := *n.Note
	bare.Body = pullWordsRE.ReplaceAllString(n.Body, "")
	return graph.Note{Path: n.Path, Note: &bare}
}

// Similar returns the notes of g that look like the same subject as n, with decisions compared by what was decided and
// not by the words the notes of every pull request's decision share.
func Similar(g *graph.Graph, n graph.Note) []graph.Note {
	whole := map[string]graph.Note{}
	notes := make([]graph.Note, len(g.Notes))
	for i, o := range g.Notes {
		whole[o.Path], notes[i] = o, decided(o)
	}
	similar := graph.New(notes).Similar(decided(n))
	for i, o := range similar {
		similar[i] = whole[o.Path]
	}
	return similar
}
