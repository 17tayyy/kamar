package strange

import (
	"context"
	"fmt"
	"log"
	"path"
	"slices"
	"strings"
	"unicode"

	wongmemory "github.com/17tayyy/wong/memory"
	"github.com/17tayyy/wong/memory/note"
	"github.com/17tayyy/wong/memory/search"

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
	r, _ := github.Named(name)
	return r.CloneURL()
}

// pullShelves are the shelves of the brain of the repository "owner/name", with the one where what is learned on it
// goes, which is me when the repository has no project; and that one.
func (s *Strange) pullShelves(ctx context.Context, name string) (shelves []string, home string) {
	shelves = memory.Brain{Store: s.Store}.ShelvesOf([]string{name})
	home, _ = s.shelfFor(ctx, s.pullSource(name))
	return slices.DeleteFunc(ownFirst(home, shelves), func(shelf string) bool { return shelf == "me" }), home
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

// Decided is what the user decided of a decision of a pull request: what it was about, what stays, what they turned
// down, whether they changed what the pull request decided, why, and the files it applies to. Cites is the decision of
// their brain the question cited, which the pull request went against when Against.
type Decided struct {
	Pull     store.Pull
	Subject  string
	Kept     string
	Rejected string
	Changed  bool
	Why      string
	Files    []string
	Cites    *memory.DecisionNote
	Against  bool
	// ByKamar says kamar answered it alone with the recommended option.
	ByKamar bool
	// overrules is the decision of a shelf the repository shares with others that this one takes the place of in it.
	overrules *memory.DecisionNote
}

// Contradicts says whether what the user decided goes against the decision of their brain the question cited: they
// kept what goes against it, or changed what keeps to it.
func (d Decided) Contradicts() bool { return d.Cites != nil && d.Against != d.Changed }

// ProposeDecision proposes what the user decided of a decision of a pull request as a note of kind decision of the
// project's shelf, with the pull request as its source, for the reviewer of the notes to settle soon. When the
// question cited a decision of the brain, it proposes rewriting that note rather than writing a second one: with what
// they decided now when it goes against it, or with the pull request among its sources when it keeps to it. A new
// note is named after what the decision is about; when the shelf has one of that name, it proposes rewriting it. A
// decision of a shelf the repository shares with others stays as it is: what goes against it is a new note of the
// project's, which says it takes its place there, and what keeps to it proposes nothing. It returns the proposal's id,
// or none when it proposed nothing, when the note would bring back one the user had forgotten, or when kamar decided it
// alone and it would write over one they corrected.
func (s *Strange) ProposeDecision(ctx context.Context, d Decided) (string, error) {
	p := d.Pull
	if d.Cites != nil {
		_, home := s.pullShelves(ctx, p.Repo)
		if shelf, _ := memory.ShelfOf(d.Cites.Path); shelf != home {
			if !d.Contradicts() {
				return "", nil
			}
			d.overrules, d.Cites = d.Cites, nil
		}
	}
	es := s.speaksSpanish()
	if d.ByKamar {
		// Only what stays true: the note lives on after the user looks at it and leaves it, and nothing rewrites it.
		alone := "kamar decided it alone with the recommended option."
		if es {
			alone = "Lo decidió kamar sola con la opción recomendada."
		}
		d.Why = strings.TrimSpace(alone + " " + d.Why)
	}
	var it store.Item
	var err error
	if d.Cites != nil && !d.Contradicts() {
		it, err = s.confirmDecision(d, es)
	} else {
		it, err = s.newDecision(ctx, d, es)
	}
	if err != nil {
		return "", err
	}
	if err := s.brain().MayWrite(notePath(it), []byte(it.Note)); err != nil {
		log.Printf("the decision on %s#%d is not proposed for the brain: %v", p.Repo, p.Pull.Number, err)
		return "", nil
	}
	if w, err := s.Store.WordsOn(it.Path); it.Path != "" && d.ByKamar && (err != nil || w != nil) {
		log.Printf("what kamar decided alone on %s#%d is not proposed for the brain: the user corrected %s", p.Repo, p.Pull.Number, it.Path)
		return "", err
	}
	why := fmt.Sprintf("What you decided on pull request %s#%d (%s), to keep in your brain.", p.Repo, p.Pull.Number, clip(p.Pull.Title, 80))
	if es {
		why = fmt.Sprintf("Lo que decidiste en el PR %s#%d (%s), para guardarlo en tu cerebro.", p.Repo, p.Pull.Number, clip(p.Pull.Title, 80))
	}
	if d.ByKamar {
		why = fmt.Sprintf("What kamar decided alone, with the recommended option, on pull request %s#%d (%s); you can change it there.", p.Repo, p.Pull.Number, clip(p.Pull.Title, 80))
		if es {
			why = fmt.Sprintf("Lo que kamar decidió sola, con la opción recomendada, en el PR %s#%d (%s); puedes cambiarlo allí.", p.Repo, p.Pull.Number, clip(p.Pull.Title, 80))
		}
	}
	it.Mine, it.Alone, it.Overturns = true, d.ByKamar, !d.ByKamar && d.Contradicts()
	made, err := s.propose(store.Proposal{Why: why, Items: []store.Item{it}})
	if err != nil {
		return "", err
	}
	s.reviewSoon()
	return made.ID, nil
}

// newDecision is the item that writes what the user decided as a note: over the note the question cited when it goes
// against it, or as a new note named after what the decision is about, or over the one the shelf has of that name.
func (s *Strange) newDecision(ctx context.Context, d Decided, es bool) (store.Item, error) {
	if d.Contradicts() {
		return s.overturnDecision(d, es)
	}
	p := d.Pull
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
	if o := d.overrules; o != nil {
		if es {
			body += fmt.Sprintf("\nEn este proyecto deja de valer la decisión común [[%s]]: %s\n", noteStem(o.Path), o.Description)
		} else {
			body += fmt.Sprintf("\nIn this project it takes the place of the shared decision [[%s]]: %s\n", noteStem(o.Path), o.Description)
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
	desc := d.description(es)
	name := noteName(d.subject())
	_, shelf := s.pullShelves(ctx, p.Repo)
	if shelf == "" {
		shelf = "me"
	}
	if o := d.overrules; o != nil && strings.EqualFold(name, noteStem(o.Path)) {
		// A name of its own, or the note would say that it replaces itself.
		name += "-" + shelf
	}
	l := memory.Lesson{Name: name, Description: clip(desc, 200), Kind: "decision", Body: body,
		Sources: sources, AppliesTo: files, Tags: []string{"decisions"}}
	shelf, content, err := l.Note(shelf)
	if err != nil {
		return store.Item{}, err
	}
	stem, _ := memory.Stem(name)
	it := store.Item{Kind: store.ItemNote, Shelf: shelf, Task: stem + ": " + l.Description}
	folder, _ := wongmemory.Folder(shelf)
	if f, err := s.Store.BrainFile(folder + "/" + stem + ".md"); err == nil {
		it.Path, it.Sha = f.Path, f.Sha
		it.Note, err = d.superseding(content, f.Content)
		return it, err
	}
	broken := brokenName(d.subject())
	if f, err := s.Store.BrainFile(folder + "/" + broken + ".md"); err == nil {
		// The note keeps its name until the rename, which changes it with the file's and the links to it.
		l.Name = broken
		if _, content, err = l.Note(shelf); err != nil {
			return store.Item{}, err
		}
		it.Path, it.Sha, it.Rename = f.Path, f.Sha, stem
		it.Note, err = d.superseding(content, f.Content)
		return it, err
	}
	it.Note, err = d.superseding(content, nil)
	return it, err
}

// superseding is the note of a decision with the notes it takes the place of: those the version it writes over did,
// and the shared decision it overrules.
func (d Decided) superseding(content, over []byte) (string, error) {
	var names []string
	if was, err := note.Parse(over); err == nil {
		names = slices.Clone(was.Supersedes)
	}
	if d.overrules != nil {
		if name := noteStem(d.overrules.Path); !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return string(content), nil
	}
	n, err := note.Parse(content)
	if err != nil {
		return "", err
	}
	n.Supersedes = names
	content, err = n.Marshal()
	return string(content), err
}

// noteStem is the file name of the note at p, which links reach it by.
func noteStem(p string) string { return strings.TrimSuffix(path.Base(p), ".md") }

func (d Decided) subject() string {
	if d.Subject != "" {
		return d.Subject
	}
	return d.Kept
}

// description is the line of the note of what the user decided: what stays, and, when they changed it, what it takes
// the place of.
func (d Decided) description(es bool) string {
	desc := firstLine(d.Kept)
	if !d.Changed {
		return desc
	}
	if es {
		return fmt.Sprintf("%s, en vez de: %s", strings.TrimSuffix(desc, "."), firstLine(d.Rejected))
	}
	return fmt.Sprintf("%s, instead of: %s", strings.TrimSuffix(desc, "."), firstLine(d.Rejected))
}

// overturnDecision is the item that rewrites the note the question cited with what the user decided now, which goes
// against it: from the note as it is, keeping its tags and sources and the files it applies to beside this pull
// request's, with what it said before under the new decision. It renames the note after what the decision is about,
// as its old name may say the opposite.
func (s *Strange) overturnDecision(d Decided, es bool) (store.Item, error) {
	f, err := s.Store.BrainFile(d.Cites.Path)
	if err != nil {
		return store.Item{}, err
	}
	n, err := note.Parse(f.Content)
	if err != nil {
		return store.Item{}, err
	}
	p := d.Pull
	body := fmt.Sprintf("Decided on reviewing %s (%q).\n\nIt stays: %s\nTurned down: %s\n", p.Pull.URL, p.Pull.Title, d.Kept, d.Rejected)
	before := "It said before"
	if es {
		body = fmt.Sprintf("Decidido al repasar %s («%s»).\n\nSe queda: %s\nDescartado: %s\n", p.Pull.URL, p.Pull.Title, d.Kept, d.Rejected)
		before = "Antes decía"
	}
	if why := strings.TrimSpace(d.Why); why != "" {
		if es {
			body += "\nPor qué: " + why + "\n"
		} else {
			body += "\nWhy: " + why + "\n"
		}
	}
	body += "\n" + before + ": " + n.Description + "\n"
	if old := strings.TrimSpace(n.Body); old != "" {
		body += "\n" + old + "\n"
	}
	n.Description, n.Body = clip(d.description(es), 200), "\n"+body
	if p.Pull.URL != "" && !slices.Contains(n.Sources, p.Pull.URL) {
		n.Sources = append(n.Sources, p.Pull.URL)
	}
	for _, file := range d.Files {
		if !slices.Contains(n.AppliesTo, file) {
			n.AppliesTo = append(n.AppliesTo, file)
		}
	}
	content, err := n.Marshal()
	if err != nil {
		return store.Item{}, err
	}
	if _, err := memory.Valid(content); err != nil {
		return store.Item{}, err
	}
	shelf, _ := memory.ShelfOf(f.Path)
	it := store.Item{Kind: store.ItemNote, Shelf: shelf, Path: f.Path, Sha: f.Sha, Note: string(content), Task: n.Name + ": " + n.Description}
	if name := noteName(d.subject()); name != strings.TrimSuffix(path.Base(f.Path), ".md") {
		it.Rename, it.Task = name, name+": "+n.Description
	}
	return it, nil
}

// confirmDecision is the item that rewrites the note the question cited, which what the user decided keeps to, with
// the pull request among its sources and a line on it.
func (s *Strange) confirmDecision(d Decided, es bool) (store.Item, error) {
	f, err := s.Store.BrainFile(d.Cites.Path)
	if err != nil {
		return store.Item{}, err
	}
	n, err := note.Parse(f.Content)
	if err != nil {
		return store.Item{}, err
	}
	p := d.Pull
	line := fmt.Sprintf("Confirmed on reviewing %s (%q).", p.Pull.URL, p.Pull.Title)
	if es {
		line = fmt.Sprintf("Confirmado al repasar %s («%s»).", p.Pull.URL, p.Pull.Title)
	}
	if why := strings.TrimSpace(d.Why); why != "" {
		if es {
			line += " Por qué: " + why
		} else {
			line += " Why: " + why
		}
	}
	n.Body = strings.TrimRight(n.Body, "\n") + "\n\n" + line + "\n"
	if p.Pull.URL != "" && !slices.Contains(n.Sources, p.Pull.URL) {
		n.Sources = append(n.Sources, p.Pull.URL)
	}
	content, err := n.Marshal()
	if err != nil {
		return store.Item{}, err
	}
	shelf, _ := memory.ShelfOf(f.Path)
	return store.Item{Kind: store.ItemNote, Shelf: shelf, Path: f.Path, Sha: f.Sha, Note: string(content), Task: n.Name + ": " + n.Description}, nil
}

// noteName is a note's name from what it decided: its first words without accents, as a file name.
func noteName(text string) string { return firstWords(search.Fold(firstLine(text))) }

// brokenName is the name noteName gave when it broke words at their accents, as notes of the brain still have.
func brokenName(text string) string { return firstWords(strings.ToLower(firstLine(text))) }

func firstWords(text string) string {
	words := strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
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
