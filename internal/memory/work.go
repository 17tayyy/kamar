package memory

import (
	"fmt"
	"slices"
	"strings"

	"github.com/17tayyy/kamar/internal/memory/note"
)

// What the brain tells kamar's agents: before a task, what the user prefers and what the project's notes say; after
// it, the notes they propose from what they learned.

// workBudget is about how much of an agent's prompt the brain takes, in bytes.
const workBudget = 12000

// ForWork is what the brain says for work on a repository whose project's shelves are these: the user's preferences
// that hold everywhere, by name and description, and the pitfalls, preferences and decisions of the project's shelves
// whole, the pitfalls first, as far as the budget goes and by name and description after. Empty when it says nothing.
func (b Brain) ForWork(shelves []string) string {
	files, err := b.Store.BrainFiles()
	if err != nil {
		return ""
	}
	order := map[note.Kind]int{"pitfall": 0, "preference": 1, "decision": 2}
	type found struct {
		path string
		n    *note.Note
	}
	var everywhere, project []found
	for _, f := range files {
		shelf, archived := ShelfOf(f.Path)
		if archived || !IsNote(f.Path) {
			continue
		}
		n, err := note.Parse(f.Content)
		if err != nil {
			continue
		}
		if _, ok := order[n.Kind]; !ok {
			continue
		}
		switch {
		case shelf == "me" && n.Kind == "preference":
			everywhere = append(everywhere, found{f.Path, n})
		case slices.Contains(shelves, shelf):
			project = append(project, found{f.Path, n})
		}
	}
	if len(everywhere)+len(project) == 0 {
		return ""
	}
	slices.SortStableFunc(project, func(a, b found) int { return order[a.n.Kind] - order[b.n.Kind] })
	var out strings.Builder
	out.WriteString("What the user's brain says for this work: notes kamar keeps on what the user prefers and what earlier work " +
		"on this project learned. Follow them. When one disagrees with the code, the code wins: say so in your summary.\n")
	if len(project) > 0 {
		out.WriteString("\nThe project's notes:\n")
		var short []string
		for _, f := range project {
			line := fmt.Sprintf("- %s (%s): %s", f.n.Name, f.n.Kind, f.n.Description)
			if len(f.n.AppliesTo) > 0 {
				line += " For " + strings.Join(f.n.AppliesTo, ", ") + "."
			}
			whole := "\n### " + f.n.Name + " (" + string(f.n.Kind) + ")\n" + f.n.Description + "\n"
			if len(f.n.AppliesTo) > 0 {
				whole += "It holds for " + strings.Join(f.n.AppliesTo, ", ") + ".\n"
			}
			whole += clip(strings.TrimSpace(f.n.Body), 1500) + "\n"
			if out.Len()+len(whole) > workBudget*3/4 {
				short = append(short, line)
				continue
			}
			out.WriteString(whole)
		}
		if len(short) > 0 {
			out.WriteString("\nAnd, in a line each:\n" + strings.Join(short, "\n") + "\n")
		}
	}
	if len(everywhere) > 0 {
		out.WriteString("\nWhat the user prefers everywhere:\n")
		for _, f := range everywhere {
			line := fmt.Sprintf("- %s: %s\n", f.n.Name, f.n.Description)
			if out.Len()+len(line) > workBudget {
				break
			}
			out.WriteString(line)
		}
	}
	return out.String()
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8Start(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

// Lesson is a note an agent proposes from what it learned in a task, before kamar writes it in the brain's format.
type Lesson struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Kind        string   `json:"kind"`
	Body        string   `json:"body"`
	Everywhere  bool     `json:"everywhere,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Sources     []string `json:"sources,omitempty"`
	AppliesTo   []string `json:"applies_to,omitempty"`
}

// Note is a lesson as a note of the brain on a shelf, checked as the brain checks a note before it keeps it: on me
// when it holds everywhere, else on project's shelf.
func (l Lesson) Note(project string) (shelf string, content []byte, err error) {
	kind, err := note.ParseKind(strings.TrimSpace(l.Kind))
	if err != nil {
		return "", nil, err
	}
	shelf, scope := "me", "global"
	if !l.Everywhere {
		shelf = project
		if scope, err = note.ProjectScope(project); err != nil {
			return "", nil, err
		}
	}
	if _, err := Folder(shelf); err != nil {
		return "", nil, err
	}
	stem, err := Stem(strings.TrimSpace(l.Name))
	if err != nil {
		return "", nil, err
	}
	n := note.New(stem, strings.TrimSpace(l.Description), kind, scope, "\n"+strings.TrimSpace(l.Body)+"\n")
	for _, t := range l.Tags {
		if t, err := note.NormalizeTag(t); err == nil && !slices.Contains(n.Tags, t) {
			n.Tags = append(n.Tags, t)
		}
	}
	n.Sources, n.AppliesTo = l.Sources, l.AppliesTo
	if content, err = n.Marshal(); err != nil {
		return "", nil, err
	}
	if _, err := check(content); err != nil {
		return "", nil, err
	}
	return shelf, content, nil
}
