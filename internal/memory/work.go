package memory

import (
	"fmt"
	"slices"
	"strings"
	"time"

	wongmemory "github.com/17tayyy/wong/memory"
	"github.com/17tayyy/wong/memory/note"
	"go.yaml.in/yaml/v3"

	"github.com/17tayyy/kamar/internal/store"
)

// What the brain tells kamar's agents: before a task, what the user prefers and what the project's notes say; after
// it, the notes they propose from what they learned.

// workBudget is about how much of an agent's prompt the brain takes, in bytes.
const workBudget = 12000

// ForWork is what the brain says for work on the repository named repo, whose project's shelves are these, on a
// task that says text: the user's preferences that hold everywhere, by name and description, and the pitfalls,
// preferences and decisions of the project's shelves as Rank orders them for the text, those that have to do with it
// whole and the rest by name and description, as far as the budget goes. When none has to do with it, they go whole
// as far as the budget goes and by name and description after. Empty when it says nothing.
func (b Brain) ForWork(shelves []string, repo, text string) string {
	return b.ForTask(shelves, repo, text).Text
}

// Work is what the brain says for a task, as ForWork, and the notes it names, by path. Repo, when set, is the name of
// the folder the notes cite the files of the task's repository by.
type Work struct {
	Text  string
	Paths []string
	Repo  string
}

// NoteCopy is a note of the brain as a task gets it to read on its own: its text, and when it was last written.
type NoteCopy struct {
	Content string    `json:"content"`
	Written time.Time `json:"written"`
}

// ForTask is ForWork with the paths of the notes it names, whole or in a line. A note b.Doubts finds to review says
// so, and the block ends saying how many notes it left out and how to search for them.
func (b Brain) ForTask(shelves []string, repo, text string) Work {
	everywhere, notes, paths, written := b.workNotes(shelves, repo)
	if len(everywhere)+len(notes) == 0 {
		return Work{}
	}
	doubt := func(n *note.Note) string {
		if b.Doubts == nil {
			return ""
		}
		return b.Doubts(n, written[n])
	}
	var named []string
	project := b.rank(text, repo, notes, paths)
	var prefs strings.Builder
	leftPrefs, leftNotes := 0, 0
	if len(everywhere) > 0 {
		prefs.WriteString("\nWhat the user prefers everywhere:\n")
		for i, n := range everywhere {
			line := fmt.Sprintf("- %s: %s\n", n.Name, clip(n.Description, 200))
			if prefs.Len()+len(line) > workBudget/3 {
				leftPrefs = len(everywhere) - i
				break
			}
			prefs.WriteString(line)
			named = append(named, paths[n])
		}
	}
	var out strings.Builder
	out.WriteString("What the user's brain says for this work: notes kamar keeps on what the user prefers and what earlier work " +
		"on this project learned. Follow them. When one disagrees with the code, the code wins: say so in your summary.\n")
	room := workBudget - prefs.Len() - 300
	if len(project) > 0 {
		out.WriteString("\nThe project's notes:\n")
		someRelevant := project[0].Relevant()
		var short strings.Builder
		for i, r := range project {
			n := r.Note
			mark := doubt(n)
			whole := "\n### " + n.Name + " (" + string(n.Kind) + ")\n" + n.Description + "\n"
			if mark != "" {
				whole += "(" + mark + ": check it against its sources before relying on it)\n"
			}
			if len(n.AppliesTo) > 0 {
				whole += "It holds for " + strings.Join(n.AppliesTo, ", ") + ".\n"
			}
			whole += clip(strings.TrimSpace(n.Body), 1500) + "\n"
			if (!someRelevant || r.Relevant()) && short.Len() == 0 && out.Len()+len(whole) <= room*3/4 {
				out.WriteString(whole)
				named = append(named, paths[n])
				continue
			}
			line := fmt.Sprintf("- %s (%s): %s", n.Name, n.Kind, n.Description)
			if mark != "" {
				line += " (" + mark + ")"
			}
			line += "\n"
			if out.Len()+short.Len()+len(line) > room {
				leftNotes = len(project) - i
				break
			}
			short.WriteString(line)
			named = append(named, paths[n])
		}
		if short.Len() > 0 {
			out.WriteString("\nAnd, in a line each:\n" + short.String())
		}
	}
	out.WriteString(prefs.String())
	if left := leftOut(leftNotes, leftPrefs); left != "" {
		out.WriteString("\nLeft out of this block for room: " + left + ". Search the brain's notes for the ones your work needs, " +
			"where and as kamar tells you.\n")
	}
	return Work{Text: out.String(), Paths: named}
}

// leftOut says how many notes of the project and preferences of the user a block left out; empty when none.
func leftOut(notes, prefs int) string {
	count := func(n int, one, many string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %s", n, many)
	}
	var parts []string
	if notes > 0 {
		parts = append(parts, count(notes, "note of the project", "notes of the project"))
	}
	if prefs > 0 {
		parts = append(parts, count(prefs, "preference of the user", "preferences of the user"))
	}
	return strings.Join(parts, " and ")
}

// Audience is the frontmatter field that says who a note is for, and Sessions its value for a note that only serves
// the user's sessions, such as how to talk to the user, and not an agent that works a task.
const (
	Audience = "audience"
	Sessions = "sessions"
)

// SessionsOnly says whether the note at path p is only for the user's sessions, so that no task gets it: a preference
// of me/ that says audience: sessions.
func SessionsOnly(p string, n *note.Note) bool {
	shelf, archived := ShelfOf(p)
	return shelf == "me" && !archived && n.Kind == note.Preference && forSessions(n)
}

// forSessions says whether a note says audience: sessions, at the top of its frontmatter or, as an edit of Claude
// Code's may leave it, inside its metadata.
func forSessions(n *note.Note) bool {
	for i := 0; i+1 < len(n.Extra); i += 2 {
		key, value := n.Extra[i], n.Extra[i+1]
		switch {
		case key.Value == Audience && value.Kind == yaml.ScalarNode:
			return value.Value == Sessions
		case key.Value == "metadata" && value.Kind == yaml.MappingNode:
			for j := 0; j+1 < len(value.Content); j += 2 {
				if value.Content[j].Value == Audience && value.Content[j+1].Kind == yaml.ScalarNode {
					return value.Content[j+1].Value == Sessions
				}
			}
		}
	}
	return false
}

// startOrder are the kinds of the notes a task starts with, in the order they come.
var startOrder = map[note.Kind]int{note.Pitfall: 0, note.Preference: 1, note.Decision: 2}

// StartsWork says whether the note at path p is one a task may start with, those of its project's shelves, and whether
// every task is, whatever its project: a preference of the user's own.
func StartsWork(p string, n *note.Note) (everyone, starts bool) {
	shelf, archived := ShelfOf(p)
	if _, ok := startOrder[n.Kind]; !ok || archived || SessionsOnly(p, n) {
		return false, false
	}
	return shelf == "me" && n.Kind == note.Preference, true
}

// ReachesFiles says whether an agent gets the note at path p as it touches the files it cites or applies to: one of a
// project's shelf, whatever its kind.
func ReachesFiles(p string) bool {
	shelf, archived := ShelfOf(p)
	return shelf != "" && shelf != "me" && !archived
}

// workNotes are the user's preferences that hold everywhere, but those only for the user's sessions, with those about
// how code is written first; and the pitfalls, preferences and decisions of these shelves: those about the
// repository's files first, then those about no files, then those about the project's other repositories, and within
// each the pitfalls first; and the path of each, and when it was last written.
func (b Brain) workNotes(shelves []string, repo string) (everywhere, project []*note.Note, paths map[*note.Note]string, written map[*note.Note]time.Time) {
	files, err := b.Store.BrainFiles()
	if err != nil {
		return nil, nil, nil, nil
	}
	paths, written = map[*note.Note]string{}, map[*note.Note]time.Time{}
	type found struct {
		n     *note.Note
		about int
	}
	var mine, theirs []found
	overruled := Overruled(files, shelves)
	for _, f := range files {
		shelf, archived := ShelfOf(f.Path)
		if archived || !IsNote(f.Path) || overruled[f.Path] != "" {
			continue
		}
		n, err := note.Parse(f.Content)
		if err != nil {
			continue
		}
		everyone, starts := StartsWork(f.Path, n)
		if !starts {
			continue
		}
		paths[n], written[n] = f.Path, f.Updated
		switch {
		case everyone:
			mine = append(mine, found{n: n})
		case slices.Contains(shelves, shelf):
			theirs = append(theirs, found{n: n, about: aboutRepo(n, repo)})
		}
	}
	slices.SortStableFunc(theirs, func(a, b found) int {
		if a.about != b.about {
			return a.about - b.about
		}
		return startOrder[a.n.Kind] - startOrder[b.n.Kind]
	})
	slices.SortStableFunc(mine, func(a, b found) int { return forCode(b.n) - forCode(a.n) })
	for _, f := range mine {
		everywhere = append(everywhere, f.n)
	}
	for _, f := range theirs {
		project = append(project, f.n)
	}
	return everywhere, project, paths, written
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
	// Action is what learning made of the lesson against the notes of the brain closest to it: Add it as a new note,
	// which is what an empty one means, Update the note at Target with it, Merge it into Target with the notes it
	// Supersedes, or None when the brain already has it; Why says it in a line.
	Action     string   `json:"action,omitempty"`
	Target     string   `json:"target,omitempty"`
	Supersedes []string `json:"supersedes,omitempty"`
	Why        string   `json:"why,omitempty"`
	// Defect, on a note that only works around a defect of the repository's own code, is the issue that fixes it.
	Defect *Fix `json:"defect,omitempty"`
}

// Fix is what would keep a mistake from happening again better than a note: an issue that fixes a defect of the code, or
// the task that turns a mistake agents repeat into a check. Note, on a check, names the note of the brain it takes over.
type Fix struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Note  string `json:"note,omitempty"`
}

// Clean is the fix without blanks around its texts, or nil when it has no title.
func (f *Fix) Clean() *Fix {
	if f == nil || strings.TrimSpace(f.Title) == "" {
		return nil
	}
	return &Fix{Title: strings.Join(strings.Fields(f.Title), " "), Body: strings.TrimSpace(f.Body), Note: strings.TrimSpace(f.Note)}
}

// What learning makes of a lesson against the notes of the brain closest to it.
const (
	Add    = "add"
	Update = "update"
	Merge  = "merge"
	None   = "none"
)

// Actions are the ones learning may give a lesson.
var Actions = []string{Add, Update, Merge, None}

// Rewrites says whether the lesson is a new version of the note of the brain at Target.
func (l Lesson) Rewrites() bool {
	return (l.Action == Update || l.Action == Merge) && l.Target != ""
}

// NoteVerdict is what the reviewer of a task's notes made of one, by its name: keep it, or drop it for Reason, one of
// DropReasons; Why says it in a line.
type NoteVerdict struct {
	Name   string `json:"name"`
	Keep   bool   `json:"keep"`
	Reason string `json:"reason,omitempty"`
	Why    string `json:"why,omitempty"`
	// Issue, when Reason is Defect, is the one that fixes what the note works around.
	Issue *Fix `json:"issue,omitempty"`
}

// DropReasons are why the reviewer of a task's notes drops one: it no longer holds once the change merges, the code
// says otherwise, the brain, the repository's docs or another note of the task or waiting for the user already says
// it, it is not worth keeping, it tells how work stands, or it works around a defect of the code.
var DropReasons = []string{"obsoleta", "falsa", "ya-en-cerebro", "ya-en-docs", "trivial", "repetida", Stated, store.UserCorrected, Defect}

// Stated is why a note that tells how work stands is dropped: that lives in the issue tracker, git and kamar.
const Stated = "estado"

// Defect is why a note that holds is not kept on its own: it works around a defect of the repository's own code, so it
// goes with the issue that fixes it, once the user approves that one.
const Defect = "defecto"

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
	if _, err := wongmemory.Folder(shelf); err != nil {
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
	if l.Rewrites() {
		n.Supersedes = l.Supersedes
	}
	if content, err = n.Marshal(); err != nil {
		return "", nil, err
	}
	if _, err := check(content); err != nil {
		return "", nil, err
	}
	return shelf, content, nil
}
