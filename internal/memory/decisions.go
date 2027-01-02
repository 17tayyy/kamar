package memory

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/17tayyy/wong/memory/graph"
	"github.com/17tayyy/wong/memory/note"

	"github.com/17tayyy/kamar/internal/memory/lead"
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

// Decisions are the decision notes of these shelves that are not archived, those of the project's own, the first of
// shelves, before those of the ones it shares, each by path, but the shared ones that one of its own takes the place of.
func (b Brain) Decisions(shelves []string) []DecisionNote {
	files, err := b.Store.BrainFiles()
	if err != nil {
		return nil
	}
	overruled := Overruled(files, shelves)
	var out, shared []DecisionNote
	for _, f := range files {
		shelf, archived := ShelfOf(f.Path)
		if archived || !IsNote(f.Path) || !slices.Contains(shelves, shelf) || overruled[f.Path] != "" {
			continue
		}
		if d, ok := DecisionOf(f.Path, f.Content); ok && shelf == shelves[0] {
			out = append(out, d)
		} else if ok {
			shared = append(shared, d)
		}
	}
	return append(out, shared...)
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

// issueLineRE is the line that ends a note kept until the issue that fixes what it works around closes, as package
// strange writes it, the same in every such note but for its issue.
var issueLineRE = regexp.MustCompile(`(?m)^(?:Delete this note once \S+ is closed: it only works around the defect that issue fixes\.|` +
	`Once \S+ is closed, delete what this note says of the defect that issue fixes\.|` +
	`Esta nota se borra al cerrarse \S+: solo esquiva el defecto que arregla esa issue\.|` +
	`Al cerrarse \S+ se borra lo que esta nota dice del defecto que arregla esa issue\.)$`)

// SaysIssue says whether a paragraph of a note is the line that says when it goes, which heads nothing that comes after.
func SaysIssue(paragraph string) bool { return issueLineRE.MatchString(paragraph) }

var decidedOnRE = regexp.MustCompile(`(?m)^(?:Decided on reviewing|Decidido al repasar) (\S+) \(`)

// DecidedOn are the addresses of the pull requests a note says it was decided on, as package strange writes it. Those it
// was only confirmed on are not among them.
func DecidedOn(n *note.Note) []string {
	var out []string
	for _, m := range decidedOnRE.FindAllStringSubmatch(n.Body, -1) {
		out = append(out, m[1])
	}
	return out
}

// own is a note with only its own words, without those kamar writes the same in many: a decision with only what was
// decided, and a note kept with its issue without the line that says so.
func own(n graph.Note) graph.Note {
	description, body := lead.RE.ReplaceAllString(n.Description, ""), lead.RE.ReplaceAllString(n.Body, "")
	body = issueLineRE.ReplaceAllString(body, "")
	if n.Kind == note.Decision {
		body = pullWordsRE.ReplaceAllString(body, "")
	}
	if description == n.Description && body == n.Body {
		return n
	}
	bare := *n.Note
	bare.Description, bare.Body = description, body
	return graph.Note{Path: n.Path, Note: &bare}
}

// Similar returns the notes of g that look like the same subject as n, compared by their own words and not by those
// kamar writes the same in the notes of every pull request's decision, or in those kept until an issue closes.
func Similar(g *graph.Graph, n graph.Note) []graph.Note {
	whole := map[string]graph.Note{}
	notes := make([]graph.Note, len(g.Notes))
	for i, o := range g.Notes {
		whole[o.Path], notes[i] = o, own(o)
	}
	similar := graph.New(notes).Similar(own(n))
	for i, o := range similar {
		similar[i] = whole[o.Path]
	}
	return similar
}
