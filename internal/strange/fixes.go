package strange

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"slices"
	"strings"

	"github.com/17tayyy/wong/memory/note"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/memory/noteuse"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// The fixes kamar proposes rather than leave a mistake to a note, all for the user to decide: the issue for a defect of
// the code, which carries the note that works around it, and the task that turns what agents repeat into a check.

// teamOf is the Linear team kamar.yaml gives the repository at source, or "".
func (s *Strange) teamOf(source string) string {
	for _, rp := range s.Config.Get().Repos {
		if rp.Source == source {
			return rp.Linear.Team
		}
	}
	return ""
}

// repoName is how a proposal names the repository at source: owner/name, or its clone's name.
func (s *Strange) repoName(ctx context.Context, source string) string {
	if name := s.remoteName(ctx, source); name != "" {
		return name
	}
	return repo.Name(source)
}

// issueWith is the issue that fixes what a note of a task's works around, with the note.
func (s *Strange) issueWith(ctx context.Context, t store.Task, fix memory.Fix, n store.Item) store.Item {
	return store.Item{Kind: store.ItemIssue, Target: t.ID, Repo: s.repoName(ctx, t.Source), Source: t.Source, Team: s.teamOf(t.Source),
		Title: fix.Title, Body: fix.Body, Shelf: n.Shelf, Path: n.Path, Sha: n.Sha, Note: n.Note}
}

// noteOf is the note that goes with an issue, as an item of its own.
func noteOf(it store.Item) store.Item {
	name, description := NoteHead(it)
	return store.Item{Kind: store.ItemNote, Shelf: it.Shelf, Path: it.Path, Sha: it.Sha, Note: it.Note, Task: name + ": " + description}
}

// issueWaiting is the proposal that waits for the user with an issue whose note is the one n is about, or "".
func (s *Strange) issueWaiting(n store.Item) string {
	at := notePath(n)
	ps, err := s.Store.Proposals("", true, 1000)
	if err != nil || at == "" {
		return ""
	}
	for _, p := range ps {
		if slices.ContainsFunc(p.Items, func(it store.Item) bool {
			return it.Kind == store.ItemIssue && it.Note != "" && notePath(noteOf(it)) == at
		}) {
			return p.ID
		}
	}
	return ""
}

// issueKey names, among the fixes of a task, the issue that carries a note it learned.
func issueKey(shelf, stem string) string { return "issue:" + shelf + "/" + stem }

// proposeIssues proposes the issues that fix what a task's notes work around, and returns the proposal's id, or "" when
// it could not. It keeps their keys, for the task to propose each once, however often it ends.
func (s *Strange) proposeIssues(t store.Task, items []store.Item, keys []string) string {
	if len(items) == 0 {
		return ""
	}
	why := fmt.Sprintf("Defects of the code task %s (%s) ran into: an issue for each, with the note that works around it until it is closed.", t.ID, clip(firstLine(t.Text), 80))
	if s.speaksSpanish() {
		why = fmt.Sprintf("Defectos del código con los que se topó el trabajo %s (%s): una issue para cada uno, con la nota que lo esquiva hasta que se cierre.", t.ID, clip(firstLine(t.Text), 80))
	}
	p, err := s.Store.Propose(store.Proposal{Why: why, Items: items})
	if err != nil {
		log.Printf("proposing the issues of task %s: %v", t.ID, err)
		return ""
	}
	if err := s.Store.AddFixes(t.ID, keys...); err != nil {
		log.Printf("keeping what task %s proposed: %v", t.ID, err)
	}
	return p.ID
}

// defectOf is the issue for the defect a verdict says a note works around, made from the note when it gives none.
func defectOf(issue *memory.Fix, why, description string) memory.Fix {
	if issue = issue.Clean(); issue != nil {
		return *issue
	}
	return memory.Fix{Title: strings.TrimSpace(description), Body: strings.TrimSpace(why)}
}

// withFix is why a note is kept with the fix it calls for, for a repository with no Linear team to take the issue to.
func (s *Strange) withFix(why string, fix memory.Fix) string {
	label := "The fix: "
	if s.speaksSpanish() {
		label = "El arreglo: "
	}
	said := label + strings.TrimSuffix(fix.Title, ".") + "."
	if fix.Body != "" {
		said += " " + fix.Body
	}
	if why = strings.TrimSpace(why); why == "" {
		return said
	}
	return strings.TrimSuffix(why, ".") + ". " + said
}

// reviewedDefect is the issue for a change the reviewer of the notes says works around a defect of the code: a note a
// task learned, whose repository has a Linear team, unless the user turned that issue down before.
func (s *Strange) reviewedDefect(ctx context.Context, p store.Proposal, c []store.Item, v verdict) *store.Item {
	head := c[0]
	if p.Task == "" || len(c) != 1 || head.Archive || head.Rename != "" || head.NoIssue || onMe(c) || s.mine(head) {
		return nil
	}
	t, err := s.Store.Get(p.Task)
	if err != nil || s.teamOf(t.Source) == "" {
		return nil
	}
	_, description := NoteHead(head)
	it := s.issueWith(ctx, t, defectOf(v.Issue, v.Why, description), head)
	return &it
}

// linked is a note as it stays once the user approved the issue that fixes what it works around: the issue is among its
// sources, and a line says that it goes when the issue closes, which package memory leaves out when it looks for notes on
// the same subject.
func (s *Strange) linked(it store.Item, issue string) (string, error) {
	n, err := note.Parse([]byte(it.Note))
	if err != nil {
		return "", err
	}
	if src := "linear:" + issue; !slices.Contains(n.Sources, src) {
		n.Sources = append(slices.Clone(n.Sources), src)
	}
	line := "Delete this note once " + issue + " is closed: it only works around the defect that issue fixes."
	if it.Path != "" {
		line = "Once " + issue + " is closed, delete what this note says of the defect that issue fixes."
	}
	if s.speaksSpanish() {
		line = "Esta nota se borra al cerrarse " + issue + ": solo esquiva el defecto que arregla esa issue."
		if it.Path != "" {
			line = "Al cerrarse " + issue + " se borra lo que esta nota dice del defecto que arregla esa issue."
		}
	}
	n.Body = strings.TrimRight(n.Body, "\n") + "\n\n" + line + "\n"
	content, err := n.Marshal()
	return string(content), err
}

// keepWithIssue writes the note that goes with an issue the user approved, created as issue, and says what came of it.
func (s *Strange) keepWithIssue(ctx context.Context, it store.Item, issue string) (withNote, string) {
	c, _ := s.ontoSimilar([]store.Item{noteOf(it)})
	n := c[0]
	content, err := s.linked(n, issue)
	if err != nil {
		return withNote{note: n}, "its note was not written: " + err.Error()
	}
	n.Note = content
	said, _ := s.do(ctx, "", n, false)
	p, wrote := strings.CutPrefix(said, "wrote the note ")
	if !wrote {
		if p, wrote = strings.CutPrefix(said, "rewrote the note "); !wrote {
			return withNote{note: n}, "its note was " + said
		}
	}
	// The issue is the note's fix: a finding that repeats the note asks for no other.
	if err := s.Store.AddFixes(p, issue); err != nil {
		log.Printf("keeping that %s fixes what %s works around: %v", issue, p, err)
	}
	return withNote{n, p}, said
}

// withNote is the note of an issue the user decided on: as an item, and the path it was written at, "" when it was not.
type withNote struct {
	note store.Item
	path string
}

// notesOfIssues settles the notes that went with the issues of a proposal the user decided, those kept with their issue
// by its index. The rest, whose issue the user turned down or Linear did not take, go to the reviewer of the notes, as
// any other a task learned.
func (s *Strange) notesOfIssues(ctx context.Context, p store.Proposal, kept map[int]withNote) {
	var t store.Task
	var left []store.Item
	var all []withNote
	for i, it := range p.Items {
		if it.Kind != store.ItemIssue || it.Note == "" {
			continue
		}
		// The issues of a proposal that carry a note are all of one task.
		if t.ID == "" {
			var err error
			if t, err = s.Store.Get(it.Target); err != nil {
				log.Printf("settling the notes of the issues of proposal %s: %v", p.ID, err)
				return
			}
		}
		n, ok := kept[i]
		if !ok {
			n.note = noteOf(it)
		}
		if n.path == "" {
			n.note.NoIssue = true
			left = append(left, n.note)
		}
		all = append(all, n)
	}
	if len(all) == 0 {
		return
	}
	project, known := s.shelfFor(ctx, t.Source)
	if !known && len(left) < len(all) {
		s.linkShelf(ctx, t.Source, project)
	}
	waits := ""
	if len(left) > 0 {
		waits = s.proposeLearned(ctx, t, left, project, known)
	}
	for _, n := range all {
		s.settledWithIssue(t.ID, p.ID, n.note, n.path, waits)
	}
}

// settledWithIssue keeps what came of a note a task learned once the user decided on its issue, on proposal: written at
// path, or waiting for the reviewer of the notes on waits.
func (s *Strange) settledWithIssue(task, proposal string, it store.Item, path, waits string) {
	notes, err := s.Store.LearnedOf(task)
	if err != nil {
		return
	}
	name, _ := NoteHead(it)
	stem, _ := memory.Stem(name)
	for i, n := range notes {
		if n.Outcome != store.NoteWaiting || n.Proposal != proposal || !(n.Path != "" && n.Path == it.Path || n.Name == stem) {
			continue
		}
		if path != "" {
			notes[i].Outcome, notes[i].Reason, notes[i].Path = store.NoteAccepted, "", path
			continue
		}
		notes[i].Reason, notes[i].Proposal = store.WaitsUnreviewed, waits
		if it.Path != "" {
			notes[i].Reason = store.WaitsChange
		}
	}
	if err := s.Store.SetLearned(task, notes); err != nil {
		log.Printf("keeping what came of the notes task %s learned: %v", task, err)
	}
}

// Checks proposes, once a task ended, the tasks that turn into a check the mistakes its agent says agents repeat and the
// notes its reviewer's findings repeated: a note that did not keep the mistake from happening again needs more than a
// note. Each is proposed once, a note's for all the tasks that repeat it; none is made before the user approves it.
func (s *Strange) Checks(ctx context.Context, id string) {
	cfg := s.Config.Get()
	t, err := s.Store.Get(id)
	if err != nil || len(t.Report) == 0 || !cfg.Learns() || !slices.ContainsFunc(cfg.Repos, func(r config.Repo) bool { return r.Source == t.Source }) {
		return
	}
	var r struct {
		Checks   []memory.Fix
		Received *struct {
			Block []string `json:"block"`
			Files []string `json:"files"`
		}
	}
	if json.Unmarshal(t.Report, &r) != nil || len(r.Checks) == 0 && r.Received == nil {
		return
	}
	files, err := s.Store.BrainFiles()
	if err != nil {
		return
	}
	brain := noteuse.NewBrain(files)
	proposed, err := s.Store.FixesOf(t.ID)
	if err != nil {
		return
	}
	var items []store.Item
	var keys []string
	name := s.repoName(ctx, t.Source)
	add := func(key, text, path string) {
		if slices.Contains(proposed, key) || slices.Contains(keys, key) {
			return
		}
		if path != "" {
			if fixes, err := s.Store.FixesOf(checkKey(path, name)); err != nil || len(fixes) > 0 || slices.ContainsFunc(items, func(it store.Item) bool { return it.Path == path }) {
				return
			}
		}
		shelf, _ := memory.ShelfOf(path)
		items = append(items, store.Item{Kind: store.ItemTask, Target: t.ID, Repo: name, Source: t.Source, Task: text, PR: true, Path: path, Shelf: shelf})
		keys = append(keys, key)
	}
	var received []string
	if r.Received != nil {
		received = slices.Concat(r.Received.Block, r.Received.Files)
	}
	for _, c := range r.Checks {
		if c := c.Clean(); c != nil {
			add("check:"+c.Title, c.Title+"\n\n"+c.Body, noteuse.Named(c.Note, received, brain))
		}
	}
	for _, m := range noteuse.Marks(t, brain, cfg.NoteUse.Score()) {
		if m.Kind != noteuse.Repeated {
			continue
		}
		f, err := s.Store.BrainFile(m.Path)
		if err != nil {
			continue
		}
		called, description := NoteHead(store.Item{Note: string(f.Content)})
		add("check:"+m.Path, s.checkOf(t, called, description, m), m.Path)
	}
	if len(items) == 0 {
		return
	}
	why := fmt.Sprintf("Checks so that what happened to task %s (%s) does not happen again.", t.ID, clip(firstLine(t.Text), 80))
	if s.speaksSpanish() {
		why = fmt.Sprintf("Checks para que no se repita lo que le pasó al trabajo %s (%s).", t.ID, clip(firstLine(t.Text), 80))
	}
	p, err := s.Store.Propose(store.Proposal{Why: why, Items: items})
	if err != nil {
		log.Printf("proposing the checks of task %s: %v", t.ID, err)
		return
	}
	err = s.Store.AddFixes(t.ID, keys...)
	for _, it := range items {
		if it.Path != "" && err == nil {
			err = s.Store.AddFixes(checkKey(it.Path, name), p.ID)
		}
	}
	if err != nil {
		log.Printf("keeping what task %s proposed: %v", t.ID, err)
	}
}

// checkKey names a note among those whose check was proposed: a project's once, and one of the user's, which holds in all
// their projects, once for each repository.
func checkKey(path, repo string) string {
	if shelf, _ := memory.ShelfOf(path); shelf == "me" {
		return path + "@" + repo
	}
	return path
}

// checkOf is the task that turns into a check a note of the brain that a finding of a task's reviewer repeated.
func (s *Strange) checkOf(t store.Task, name, description string, m store.NoteMark) string {
	if s.speaksSpanish() {
		return fmt.Sprintf(`Convertir en un check la nota «%s»

Por qué: el revisor del trabajo %s volvió a encontrar lo que esa nota ya avisa. Una nota solo recuerda el error; un check lo evita.
- La nota (%s): %s
- Lo que encontró: %s

Qué cambiar: añade lo más sencillo que cace ese error: un lint con un mensaje que diga el remedio, un test, un hook o, si ninguna herramienta puede verlo, una regla en REVIEW.md.

Hecho cuando:
1. El check falla con el error que encontró el revisor y pasa cuando está bien; si es una regla de REVIEW.md, dice qué mirar y qué pedir.
2. Su mensaje dice cómo arreglarlo.`, name, t.ID, m.Path, description, m.Why)
	}
	return fmt.Sprintf(`Turn the note %s into a check

Why: the reviewer of task %s found again what that note already warns of. A note only reminds of the mistake; a check keeps it from happening.
- The note (%s): %s
- What it found: %s

What to change: add the simplest thing that catches the mistake: a lint whose message says the remedy, a test, a hook or, when no tool can see it, a rule of REVIEW.md.

Done when:
1. The check fails on the mistake the reviewer found and passes once it is right; a rule of REVIEW.md says what to look at and what to ask for.
2. Its message says how to fix it.`, name, t.ID, m.Path, description, m.Why)
}
