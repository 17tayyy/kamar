package strange

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/store"
)

// What the user decides of the decisions of pull requests, kept as notes of kind decision of the project's shelf.

// pullSource is the source of the repository "owner/name" as kamar.yaml has it, or its address on GitHub.
func (s *Strange) pullSource(name string) string {
	for _, r := range s.Config.Get().Repos {
		if gr, ok := github.ParseRemote(r.Source); ok && strings.EqualFold(gr.String(), name) {
			return r.Source
		}
	}
	return "https://github.com/" + name + ".git"
}

// pullShelves are the shelves of the brain of the repository "owner/name", with the one where what is learned on it
// goes, which is me when the repository has no project; and that one.
func (s *Strange) pullShelves(ctx context.Context, name string) (shelves []string, home string) {
	shelves = memory.Brain{Store: s.Store}.ShelvesOf([]string{name})
	home, _ = s.shelfFor(ctx, s.pullSource(name))
	if !slices.Contains(shelves, home) {
		shelves = append(shelves, home)
	}
	return slices.DeleteFunc(shelves, func(shelf string) bool { return shelf == "me" }), home
}

// DecisionNotes are the decisions the user's brain keeps for the project of the repository "owner/name".
func (s *Strange) DecisionNotes(ctx context.Context, name string) []memory.DecisionNote {
	shelves, _ := s.pullShelves(ctx, name)
	return memory.Brain{Store: s.Store}.Decisions(shelves)
}

// DecisionsFor are the decision notes of a task's project, by path, which reach its agent on the files they apply to
// and its reviewer on the change, whatever kamar.yaml says of learning.
func (s *Strange) DecisionsFor(ctx context.Context, t store.Task) map[string]string {
	notes := memory.Brain{Store: s.Store}.Decisions(s.ShelvesFor(ctx, t))
	if len(notes) == 0 {
		return nil
	}
	out := map[string]string{}
	for _, n := range notes {
		out[n.Path] = n.Content
	}
	return out
}

// Decided is what the user decided of a decision of a pull request: what stays, what they turned down, whether they
// changed what the pull request decided, why, and the files it applies to.
type Decided struct {
	Pull     store.Pull
	Kept     string
	Rejected string
	Changed  bool
	Why      string
	Files    []string
}

// ProposeDecision proposes what the user decided of a decision of a pull request as a note of kind decision of the
// project's shelf, with the pull request as its source, for them to approve as they do the notes tasks learn. When the
// shelf has a note of that name, it proposes rewriting it. It returns the proposal's id.
func (s *Strange) ProposeDecision(ctx context.Context, d Decided) (string, error) {
	p := d.Pull
	_, shelf := s.pullShelves(ctx, p.Repo)
	if shelf == "" {
		shelf = "me"
	}
	es := s.speaksSpanish()
	body := fmt.Sprintf("Decided on reviewing %s (%q).\n\nIt stays: %s\nTurned down: %s\n", p.Pull.URL, p.Pull.Title, d.Kept, d.Rejected)
	if es {
		body = fmt.Sprintf("Decidido al repasar %s («%s»).\n\nSe queda: %s\nDescartado: %s\n", p.Pull.URL, p.Pull.Title, d.Kept, d.Rejected)
	}
	if why := strings.TrimSpace(d.Why); why != "" {
		if es {
			body += "\nPor qué: " + why + "\n"
		} else {
			body += "\nWhy: " + why + "\n"
		}
	}
	var sources []string
	if p.Pull.URL != "" {
		sources = []string{p.Pull.URL}
	}
	files := d.Files
	if len(files) == 0 {
		for _, f := range p.Files {
			files = append(files, f.Path)
		}
	}
	if len(files) > 10 {
		files = files[:10]
	}
	desc := firstLine(d.Kept)
	if d.Changed {
		desc = fmt.Sprintf("%s, instead of: %s", strings.TrimSuffix(desc, "."), firstLine(d.Rejected))
		if es {
			desc = fmt.Sprintf("%s, en vez de: %s", strings.TrimSuffix(firstLine(d.Kept), "."), firstLine(d.Rejected))
		}
	}
	l := memory.Lesson{Name: noteName(d.Kept), Description: clip(desc, 200), Kind: "decision", Body: body,
		Sources: sources, AppliesTo: files, Tags: []string{"decisions"}}
	shelf, content, err := l.Note(shelf)
	if err != nil {
		return "", err
	}
	it := store.Item{Kind: store.ItemNote, Shelf: shelf, Note: string(content), Task: l.Name + ": " + l.Description}
	folder, _ := memory.Folder(shelf)
	if f, err := s.Store.BrainFile(folder + "/" + l.Name + ".md"); err == nil {
		it.Path, it.Sha = f.Path, f.Sha
	}
	why := fmt.Sprintf("What you decided on pull request %s#%d (%s), to keep in your brain.", p.Repo, p.Pull.Number, clip(p.Pull.Title, 80))
	if es {
		why = fmt.Sprintf("Lo que decidiste en el PR %s#%d (%s), para guardarlo en tu cerebro.", p.Repo, p.Pull.Number, clip(p.Pull.Title, 80))
	}
	made, err := s.Store.Propose(store.Proposal{Why: why, Items: []store.Item{it}})
	if err != nil {
		return "", err
	}
	return made.ID, nil
}

// noteName is a note's name from what it decided: its first words, as a file name.
func noteName(text string) string {
	words := strings.FieldsFunc(strings.ToLower(firstLine(text)), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	name := ""
	for _, w := range words {
		next := strings.Trim(name+"-"+w, "-")
		if stem, err := memory.Stem(next); err != nil || len(stem) > 60 {
			break
		}
		name = next
	}
	stem, err := memory.Stem(name)
	if err != nil {
		return "decision"
	}
	return stem
}
