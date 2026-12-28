package strange

import (
	"cmp"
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

// repoAt is the repository at source as kamar.yaml has it, or an empty one.
func (s *Strange) repoAt(source string) config.Repo {
	for _, rp := range s.Config.Get().Repos {
		if rp.Source == source {
			return rp
		}
	}
	return config.Repo{}
}

// teamOf is the Linear team the issues of the repository at source go to, or "", as when they go to GitHub.
func (s *Strange) teamOf(source string) string { return s.repoAt(source).LinearTeam() }

// repoName is how a proposal names the repository at source: owner/name, or its clone's name.
func (s *Strange) repoName(ctx context.Context, source string) string {
	if name := s.remoteName(ctx, source); name != "" {
		return name
	}
	return repo.Name(source)
}

// issueWith is the issue in Linear that fixes what a note of a task's works around, with the note. It names no
// repository, which would have it created on GitHub.
func (s *Strange) issueWith(t store.Task, fix memory.Fix, n store.Item) store.Item {
	return store.Item{Kind: store.ItemIssue, Target: t.ID, Source: t.Source, Team: s.teamOf(t.Source),
		Title: fix.Title, Body: fix.Body, Shelf: n.Shelf, Path: n.Path, Sha: n.Sha, Note: n.Note}
}

// noteOf is the note that goes with an issue, as an item of its own.
func noteOf(it store.Item) store.Item {
	name, description := NoteHead(it)
	return store.Item{Kind: store.ItemNote, Shelf: it.Shelf, Path: it.Path, Sha: it.Sha, Note: it.Note, Task: name + ": " + description}
}

// issueKey names, among the fixes of a task, the issues that carry a note it learned; the title of each comes after.
func issueKey(shelf, stem string) string { return "issue:" + shelf + "/" + stem + "\n" }

// proposedBefore says whether a task proposed already, as its fixes have it, the issue a note it learned goes with: that
// of the same defect, or any when the note says none now.
func proposedBefore(fixes []string, key string, fix *memory.Fix) bool {
	return slices.ContainsFunc(fixes, func(f string) bool {
		title, ok := strings.CutPrefix(f, key)
		return ok && (fix == nil || alike(title, "", fix.Title, "", false))
	})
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

// issueOf is the issue for the defect a verdict says a note a task learned works around, with the note. was is the note as
// it waited, which cites the files the defect was found in, before it went into one on its subject.
func (s *Strange) issueOf(t store.Task, head, was store.Item, v verdict) store.Item {
	_, description := NoteHead(head)
	it := s.issueWith(t, defectOf(v.Issue, v.Why, description), head)
	if it.Files = citedBy([]byte(was.Note)); was.Path != "" {
		it.Files = brought(it.Files, citedBy(s.version(was.Path, was.Sha)))
	}
	return it
}

// reviewedDefect is the issue for a change the reviewer of the notes says works around a defect of the code: a note a
// task learned, whose repository has a Linear team, unless the user decided on that issue before: open is then the one they
// approved with no note, which this one is kept until. was is the note as it waited.
func (s *Strange) reviewedDefect(ctx context.Context, p store.Proposal, c []store.Item, was store.Item, v verdict) (issue *store.Item, open string) {
	head := c[0]
	if p.Task == "" || len(c) != 1 || head.Archive || head.Rename != "" || head.NoIssue || head.Issue != "" || onMe(c) || s.mine(head) {
		return nil, ""
	}
	t, err := s.Store.Get(p.Task)
	if err != nil {
		return nil, ""
	}
	it := s.issueOf(t, head, was, v)
	found := s.defectIn(it)
	if open = s.openWithoutNote(ctx, t.Source, found); open != "" || it.Team == "" || s.decided(t.Source, found) {
		return nil, open
	}
	return &it, ""
}

// issueLine is the line that ends a note kept until an issue closes: the note goes then, whole when all of it works around
// the defect that issue fixes, or only what it says of that. Package memory leaves it out when it looks for notes on the
// same subject.
func issueLine(issue string, whole, spanish bool) string {
	switch {
	case whole && spanish:
		return "Esta nota se borra al cerrarse " + issue + ": solo esquiva el defecto que arregla esa issue."
	case spanish:
		return "Al cerrarse " + issue + " se borra lo que esta nota dice del defecto que arregla esa issue."
	case whole:
		return "Delete this note once " + issue + " is closed: it only works around the defect that issue fixes."
	}
	return "Once " + issue + " is closed, delete what this note says of the defect that issue fixes."
}

// issueLines are the lines a note kept until an issue closes may end with.
func issueLines(issue string) []string {
	return []string{issueLine(issue, true, false), issueLine(issue, true, true), issueLine(issue, false, false), issueLine(issue, false, true)}
}

// saysUntil says whether a note has the line that keeps it until an issue closes.
func saysUntil(n *note.Note, issue string) bool {
	return slices.ContainsFunc(issueLines(issue), func(line string) bool { return strings.Contains(n.Body, line) })
}

// stillUntil is content, a change to the note now, with the issues that note is kept until, which a task that did not read
// it leaves out: without them the note would outlive its defect, and the defect be proposed again. A note that was to go
// whole with an issue, and now says something else, goes with it no longer, though the change repeats the line that says so,
// nor does it with one the change brings to it.
func stillUntil(now, content []byte) string {
	was, err := note.Parse(now)
	if err != nil {
		return string(content)
	}
	n, err := note.Parse(content)
	if err != nil {
		return string(content)
	}
	type kept struct {
		issue          string
		whole, spanish bool
	}
	var until []kept
	rest, says := was.Body, n.Body
	for _, issue := range linearIn(was) {
		for _, k := range []kept{{issue, true, false}, {issue, true, true}, {issue, false, false}, {issue, false, true}} {
			line := issueLine(k.issue, k.whole, k.spanish)
			if strings.Contains(was.Body, line) {
				until = append(until, k)
			}
			rest, says = strings.ReplaceAll(rest, line, ""), strings.ReplaceAll(says, line, "")
		}
	}
	same, changed := strings.TrimSpace(says) == strings.TrimSpace(rest), false
	for _, issue := range linearIn(n) {
		if slices.Contains(linearIn(was), issue) {
			continue
		}
		for _, spanish := range []bool{false, true} {
			if whole := issueLine(issue, true, spanish); strings.Contains(n.Body, whole) {
				n.Body, changed = strings.ReplaceAll(n.Body, whole, issueLine(issue, false, spanish)), true
			}
		}
	}
	for _, k := range until {
		if src := "linear:" + k.issue; !slices.Contains(n.Sources, src) {
			n.Sources, changed = append(slices.Clone(n.Sources), src), true
		}
		whole, part := issueLine(k.issue, true, k.spanish), issueLine(k.issue, false, k.spanish)
		switch {
		case strings.Contains(n.Body, whole) && !same:
			n.Body, changed = strings.ReplaceAll(n.Body, whole, part), true
		case !strings.Contains(n.Body, whole) && !strings.Contains(n.Body, part):
			n.Body, changed = strings.TrimRight(n.Body, "\n")+"\n\n"+issueLine(k.issue, k.whole && same, k.spanish)+"\n", true
		}
	}
	if !changed {
		return string(content)
	}
	out, err := n.Marshal()
	if err != nil {
		return string(content)
	}
	return string(out)
}

// linked is a note as it stays once the user approved the issue that fixes what it works around: the issue is among its
// sources, and a line says what goes when the issue closes. A note that was to go whole with another issue, and now says
// more than that one's defect, goes with it no longer.
func (s *Strange) linked(it store.Item, issue string) (string, error) {
	n, err := note.Parse([]byte(it.Note))
	if err != nil {
		return "", err
	}
	if it.Path != "" {
		for _, other := range linearIn(n) {
			for _, spanish := range []bool{false, true} {
				n.Body = strings.ReplaceAll(n.Body, issueLine(other, true, spanish), issueLine(other, false, spanish))
			}
		}
	}
	if src := "linear:" + issue; !slices.Contains(n.Sources, src) {
		n.Sources = append(slices.Clone(n.Sources), src)
	}
	if saysUntil(n, issue) {
		content, err := n.Marshal()
		return string(content), err
	}
	n.Body = strings.TrimRight(n.Body, "\n") + "\n\n" + issueLine(issue, it.Path == "", s.speaksSpanish()) + "\n"
	content, err := n.Marshal()
	return string(content), err
}

// without is the item of a note no longer kept until some issues close: as it was before linked.
func (s *Strange) without(it store.Item, issues []string) store.Item {
	untied := func(content []byte, issues []string) string {
		n, err := note.Parse(content)
		if err != nil {
			return string(content)
		}
		for _, issue := range issues {
			n.Sources = slices.DeleteFunc(slices.Clone(n.Sources), func(src string) bool { return src == "linear:"+issue })
			for _, line := range issueLines(issue) {
				n.Body = strings.ReplaceAll(strings.ReplaceAll(n.Body, "\n\n"+line, ""), line, "")
			}
		}
		n.Body = strings.TrimRight(n.Body, "\n") + "\n"
		out, err := n.Marshal()
		if err != nil {
			return string(content)
		}
		return string(out)
	}
	it.Note = untied([]byte(it.Note), issues)
	if slices.Contains(issues, it.Issue) {
		it.Issue = ""
	}
	if it.Path != "" {
		// A change that only had the note kept until then leaves it as the brain has it.
		if f, err := s.Store.BrainFile(it.Path); err == nil && untied(f.Content, nil) == it.Note {
			it.Note = string(f.Content)
		}
	}
	return it
}

// keepWithIssue writes the note that goes with an issue the user approved, created as issue, over the brain as it is now,
// and says what came of it.
func (s *Strange) keepWithIssue(ctx context.Context, it store.Item, issue string) (withNote, string) {
	out := withNote{issue: issue}
	said := ""
	// A note written meanwhile has the change done again.
	for range 3 {
		out.note = s.onLatest(noteOf(it))
		if out.note.Issue = issue; out.note.Note == "" {
			return out, "its note is no longer in the brain"
		}
		content, err := s.linked(out.note, issue)
		if err != nil {
			return out, "its note was not written: " + err.Error()
		}
		out.note.Note = content
		said, _ = s.do(ctx, "", out.note, false)
		p, wrote := strings.CutPrefix(said, "wrote the note ")
		if !wrote {
			p, wrote = strings.CutPrefix(said, "rewrote the note ")
		}
		if !wrote {
			continue
		}
		out.path = p
		return out, said
	}
	return out, "its note was " + said
}

// withNote is the note of an issue the user approved: the issue Linear made, the note as an item, and the path it was
// written at, "" when it was not.
type withNote struct {
	issue string
	note  store.Item
	path  string
}

// notesOfIssues settles the notes that went with the issues of a proposal the user decided, those whose issue was made
// by its index. The notes of the rest, whose issue the user turned down or Linear did not take, go to the reviewer of the
// notes, as any other a task learned, one for each note of the brain with what all of them change in it. One that changes
// nothing in the brain, as when the brain had the note, is left as it is. unjudged are the notes of the proposal that go
// with none, which wait for that reviewer too.
func (s *Strange) notesOfIssues(ctx context.Context, p store.Proposal, made map[int]withNote, unjudged []store.Item) {
	var t store.Task
	var left []store.Item
	for _, it := range unjudged {
		n := s.onLatest(it)
		if n.Note == "" {
			n = it
		}
		// The brain has it when the reviewer kept it as the user decided.
		if s.changes(n) {
			left = s.together(left, n)
		}
	}
	type settled struct {
		was        store.Item
		path, into string
		waits      bool
		after      int
	}
	var all []settled
	for i, it := range p.Items {
		n, ok := made[i]
		// Those approved are settled as each is created.
		if it.Kind != store.ItemIssue || it.Note == "" || ok != it.Kept || len(made) > 0 && !ok {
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
		if !ok {
			n.note = s.onLatest(noteOf(it))
			n.note.NoIssue = true
		}
		waits := n.path == "" && n.note.Note != "" && s.changes(n.note)
		if waits {
			left = s.together(left, n.note)
		}
		all = append(all, settled{noteOf(it), n.path, n.note.Path, waits, stillTold(p.Items[:i], it)})
	}
	if len(all)+len(left) == 0 {
		return
	}
	if t.ID == "" {
		var err error
		if t, err = s.Store.Get(p.Task); err != nil {
			log.Printf("leaving the notes of proposal %s to their reviewer: %v", p.ID, err)
			return
		}
	}
	project, known := s.shelfFor(ctx, t.Source)
	if !known && slices.ContainsFunc(all, func(n settled) bool { return n.path != "" }) {
		s.linkShelf(ctx, t.Source, project)
	}
	waits := ""
	if len(left) > 0 {
		waits = s.proposeLearned(ctx, t, left, nil, nil, project, known)
	}
	for _, n := range all {
		on := ""
		if n.waits {
			on = waits
		}
		s.settledWithIssue(t.ID, p.ID, n.was, n.path, n.into, on, n.after)
	}
	if waits != "" {
		s.waitOn(t.ID, []string{p.ID}, waits, memory.Defect)
	}
}

// catchUp brings the changes to the note at path that still wait on the task's proposal up to what it says now, which the
// note of an issue just changed.
func (s *Strange) catchUp(task, path string) {
	ps, err := s.Store.PendingOf(task)
	if err != nil {
		log.Printf("bringing up to date what waits for %s: %v", path, err)
		return
	}
	for _, p := range ps {
		for i, it := range p.Items {
			if it.Kind != store.ItemNote || it.Archive || it.Path != path {
				continue
			}
			latest := s.onLatest(it)
			if latest.Note == "" {
				continue
			}
			if _, _, err := s.Store.ChangeItem(p.ID, i, func(now *store.Item) bool {
				same := now.Note == it.Note && now.Sha == it.Sha
				if same {
					now.Note, now.Sha = latest.Note, latest.Sha
				}
				return same
			}); err != nil {
				log.Printf("bringing up to date what waits for %s: %v", path, err)
			}
		}
	}
}

// changes says whether a note's item leaves the brain otherwise than it is.
func (s *Strange) changes(it store.Item) bool {
	if it.Path == "" {
		return true
	}
	f, err := s.Store.BrainFile(it.Path)
	return err != nil || string(f.Content) != it.Note
}

// together is items with one more, which goes into the one about the same note when there is one.
func (s *Strange) together(items []store.Item, it store.Item) []store.Item {
	i := slices.IndexFunc(items, func(o store.Item) bool { return notePath(o) == notePath(it) })
	if i < 0 {
		return append(items, it)
	}
	if both, err := redone(s.version(it.Path, it.Sha), []byte(items[i].Note), []byte(it.Note)); err == nil {
		items[i].Note = stillUntil([]byte(items[i].Note), both)
	}
	return items
}

// stillTold is how many of the approved issues before one, not created yet, have a note under the same name as its own.
func stillTold(before []store.Item, it store.Item) int {
	name, _ := NoteHead(noteOf(it))
	n := 0
	for _, o := range before {
		other, _ := NoteHead(noteOf(o))
		if o.Kind == store.ItemIssue && o.Kept && o.Note != "" && o.Made != nil && o.Made.State != store.IssueCreated &&
			(other == name || o.Path != "" && o.Path == it.Path) {
			n++
		}
	}
	return n
}

// settledWithIssue keeps what came of a note a task learned once the user decided on its issue, on proposal: written at
// path, waiting for the reviewer of the notes on waits, or, with neither, left as the brain has it. into is the note of the
// brain it goes into, which may be one like it, for the task to find it by once it is settled. When the task learned
// several for one note, it settles the one that comes after as many as after says, in the order of their issues.
func (s *Strange) settledWithIssue(task, proposal string, was store.Item, path, into, waits string, after int) {
	notes, err := s.Store.LearnedOf(task)
	if err != nil {
		return
	}
	name, _ := NoteHead(was)
	stem, _ := memory.Stem(name)
	i := slices.IndexFunc(notes, func(n store.LearnedNote) bool {
		its := n.Outcome == store.NoteWaiting && n.Reason == memory.Defect && n.Proposal == proposal &&
			(n.Path != "" && n.Path == was.Path || n.Name == stem)
		if its {
			after--
		}
		return its && after < 0
	})
	if i < 0 {
		return
	}
	n := &notes[i]
	switch {
	case path != "":
		n.Outcome, n.Reason, n.Path = store.NoteAccepted, "", path
	case waits == "":
		n.Outcome, n.Reason, n.Proposal, n.Path = store.NoteDropped, inBrainAlready, "", cmp.Or(into, n.Path)
	default:
		n.Reason, n.Proposal, n.Path = store.WaitsUnreviewed, waits, cmp.Or(into, n.Path)
		if into != "" {
			n.Reason = store.WaitsChange
		}
	}
	if err := s.Store.SetLearned(task, notes); err != nil {
		log.Printf("keeping what came of the notes task %s learned: %v", task, err)
	}
}

// waitsWithIssue keeps that a note a task learned, which waited on p, waits now with the issue of p that has it.
func (s *Strange) waitsWithIssue(p store.Proposal, was store.Item) {
	notes, err := s.Store.LearnedOf(p.Task)
	if err != nil {
		return
	}
	name, _ := NoteHead(was)
	stem, _ := memory.Stem(name)
	for i, n := range notes {
		if n.Outcome == store.NoteWaiting && n.Proposal == p.ID && (n.Path != "" && n.Path == was.Path || n.Name == stem) {
			notes[i].Reason = memory.Defect
		}
	}
	if err := s.Store.SetLearned(p.Task, notes); err != nil {
		log.Printf("keeping what came of the notes task %s learned: %v", p.Task, err)
	}
}

// inBrainAlready is why a note is not written: the brain has it.
const inBrainAlready = "ya-en-cerebro"

// Checks proposes, once a task ended, the tasks that turn into a check the mistakes its agent says agents repeat and the
// notes its reviewer's findings repeated: a note that did not keep the mistake from happening again needs more than a
// note. Each is proposed once, a note's for all the tasks that repeat it, and one its agent says unless another like it
// waits, is under way or was turned down; none is made before the user approves it. They go on the task's one proposal.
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
		} else if s.checkProposed(t.Source, text) {
			return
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
	p := s.proposeFor(ctx, t, items, never)
	if p == "" {
		return
	}
	err = s.Store.AddFixes(t.ID, keys...)
	for _, it := range items {
		if it.Path != "" && err == nil {
			err = s.Store.AddFixes(checkKey(it.Path, name), p)
		}
	}
	if err != nil {
		log.Printf("keeping what task %s proposed: %v", t.ID, err)
	}
}

// checkProposed says whether a task like the one of a check was proposed for the repository at source, by any task, and
// it waits for the user, they turned it down, or it is not over yet. Those made from a note are told apart by it.
func (s *Strange) checkProposed(source, text string) bool {
	ps, err := s.Store.Proposals("", false, 1000)
	if err != nil {
		return false
	}
	title, body, _ := strings.Cut(text, "\n")
	for _, p := range ps {
		for _, it := range p.Items {
			if it.Kind != store.ItemTask || it.Source != source || it.Path != "" || p.State == store.Superseded {
				continue
			}
			if other, rest, _ := strings.Cut(it.Task, "\n"); !alike(title, body, other, rest, true) {
				continue
			}
			if p.State != store.Approved || !it.Kept {
				return true
			}
			if t, err := s.Store.Get(it.TaskID); err == nil && !slices.Contains([]store.State{store.Done, store.NotDone, store.Failed, store.Cancelled}, t.State) {
				return true
			}
		}
	}
	return false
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
