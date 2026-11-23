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

// ForWork is what the brain says for work on the repository named repo, whose project's shelves are these: the
// user's preferences that hold everywhere, by name and description, and the pitfalls, preferences and decisions of
// the project's shelves, whole as far as the budget goes and by name and description after. Those about the
// repository's files come first, then those about no files, then those about the project's other repositories, and
// within each the pitfalls first. Empty when it says nothing.
func (b Brain) ForWork(shelves []string, repo string) string {
	files, err := b.Store.BrainFiles()
	if err != nil {
		return ""
	}
	order := map[note.Kind]int{"pitfall": 0, "preference": 1, "decision": 2}
	type found struct {
		n     *note.Note
		about int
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
			everywhere = append(everywhere, found{n: n})
		case slices.Contains(shelves, shelf):
			project = append(project, found{n: n, about: aboutRepo(n, repo)})
		}
	}
	if len(everywhere)+len(project) == 0 {
		return ""
	}
	slices.SortStableFunc(project, func(a, b found) int {
		if a.about != b.about {
			return a.about - b.about
		}
		return order[a.n.Kind] - order[b.n.Kind]
	})
	slices.SortStableFunc(everywhere, func(a, b found) int { return forCode(b.n) - forCode(a.n) })
	var prefs strings.Builder
	if len(everywhere) > 0 {
		prefs.WriteString("\nWhat the user prefers everywhere:\n")
		for _, f := range everywhere {
			line := fmt.Sprintf("- %s: %s\n", f.n.Name, clip(f.n.Description, 200))
			if prefs.Len()+len(line) > workBudget/3 {
				break
			}
			prefs.WriteString(line)
		}
	}
	var out strings.Builder
	out.WriteString("What the user's brain says for this work: notes kamar keeps on what the user prefers and what earlier work " +
		"on this project learned. Follow them. When one disagrees with the code, the code wins: say so in your summary.\n")
	room := workBudget - prefs.Len()
	if len(project) > 0 {
		out.WriteString("\nThe project's notes:\n")
		var short strings.Builder
		for _, f := range project {
			whole := "\n### " + f.n.Name + " (" + string(f.n.Kind) + ")\n" + f.n.Description + "\n"
			if len(f.n.AppliesTo) > 0 {
				whole += "It holds for " + strings.Join(f.n.AppliesTo, ", ") + ".\n"
			}
			whole += clip(strings.TrimSpace(f.n.Body), 1500) + "\n"
			if short.Len() == 0 && out.Len()+len(whole) <= room*3/4 {
				out.WriteString(whole)
				continue
			}
			line := fmt.Sprintf("- %s (%s): %s\n", f.n.Name, f.n.Kind, f.n.Description)
			if out.Len()+short.Len()+len(line) > room {
				break
			}
			short.WriteString(line)
		}
		if short.Len() > 0 {
			out.WriteString("\nAnd, in a line each:\n" + short.String())
		}
	}
	out.WriteString(prefs.String())
	return out.String()
}

// forCode is 1 for a preference tagged as being about how code is written, and 0 for the rest.
func forCode(n *note.Note) int {
	for _, t := range n.Tags {
		switch strings.SplitN(t, "/", 2)[0] {
		case "conventions", "git", "tooling", "code", "testing", "test":
			return 1
		}
	}
	return 0
}

// aboutRepo says what a note is about: 0 for files of the repository named repo, 1 for no files, 2 for files of
// other repositories only.
func aboutRepo(n *note.Note, repo string) int {
	if len(n.AppliesTo) > 0 {
		return 0
	}
	files := 0
	for _, src := range n.Sources {
		rest, ok := strings.CutPrefix(src, "file:")
		if !ok {
			continue
		}
		files++
		if name, _, _ := strings.Cut(rest, "/"); strings.EqualFold(name, repo) {
			return 0
		}
	}
	if files > 0 {
		return 2
	}
	return 1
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

// NoteVerdict is what the reviewer of a task's notes made of one, by its name: keep it, or drop it for Reason, one of
// DropReasons; Why says it in a line.
type NoteVerdict struct {
	Name   string `json:"name"`
	Keep   bool   `json:"keep"`
	Reason string `json:"reason,omitempty"`
	Why    string `json:"why,omitempty"`
}

// DropReasons are why the reviewer of a task's notes drops one: it no longer holds once the change merges, the code
// says otherwise, the brain, the repository's docs or another note of the task or waiting for the user already says
// it, or it is not worth keeping.
var DropReasons = []string{"obsoleta", "falsa", "ya-en-cerebro", "ya-en-docs", "trivial", "repetida"}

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
