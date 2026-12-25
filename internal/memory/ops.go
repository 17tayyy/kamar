package memory

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	wongmemory "github.com/17tayyy/wong/memory"
	memcheck "github.com/17tayyy/wong/memory/check"
	"github.com/17tayyy/wong/memory/graph"
	"github.com/17tayyy/wong/memory/note"
	"github.com/17tayyy/wong/memory/secrets"
	"github.com/17tayyy/wong/memory/shelfindex"

	"github.com/17tayyy/kamar/internal/store"
)

// The note operations wong's server and dashboard had: each one writes the note and the indexes it touches as one
// operation, which the history shows and undoes as one.

// Reasons a note operation is refused; NoteError carries one with a message to show as it is.
var (
	ErrNoNote    = errors.New("no such note")
	ErrInvalid   = errors.New("invalid note")
	ErrTaken     = errors.New("path taken")
	ErrChanged   = errors.New("changed meanwhile")
	ErrSimilar   = errors.New("similar note exists")
	ErrState     = errors.New("holds state")
	ErrSecret    = errors.New("holds a secret")
	ErrNotLatest = errors.New("a later change replaced it")
)

const keepSecretsOut = "Take it out: secrets do not belong in the brain, which kamar's server and every computer keep."

// NoteError is a note operation refused for a reason the user or agent can act on.
type NoteError struct {
	Kind error
	Msg  string
}

func (e *NoteError) Error() string { return e.Msg }
func (e *NoteError) Unwrap() error { return e.Kind }

func refuse(kind error, format string, args ...any) error {
	return &NoteError{kind, fmt.Sprintf(format, args...)}
}

// Checks are what a write must pass besides a frontmatter that parses: the tags in use, links that reach a note, no
// note on the same subject, no secret, sources for a note of a kind that needs them, and no state without sources.
type Checks struct {
	Tags, Links, Duplicates, Secrets, Sources, State bool
}

// Agent is every check, as the lint of the notes an agent writes has them: what creates a note passes them, whoever
// writes it.
var Agent = Checks{Tags: true, Links: true, Duplicates: true, Secrets: true, Sources: true, State: true}

// Snapshot is the brain at one moment, to find notes and change them.
type Snapshot struct {
	Files map[string]store.BrainFile
	names map[string]string
	graph *graph.Graph
	// before, when set, is the brain before the writes the snapshot already holds, whose tags are those in use.
	before *Snapshot
	// parsed are the notes read from the files, by their version, to read each once.
	parsed map[string]parsedNote
}

type parsedNote struct {
	note *note.Note
	err  error
	// links are the names its text links to, once linked says they were read.
	links  []string
	linked bool
}

// parse is the note of a file, which is shared: nobody changes it. A file that is not in the brain yet has no version to
// keep its note by.
func (sn *Snapshot) parse(f store.BrainFile) (*note.Note, error) {
	if f.Sha == "" {
		return note.Parse(f.Content)
	}
	p, ok := sn.parsed[f.Sha]
	if !ok {
		p.note, p.err = note.Parse(f.Content)
		sn.parsed[f.Sha] = p
	}
	return p.note, p.err
}

// linksOf are the names the text of a file's note links to, read once for each version as parse reads the note.
func (sn *Snapshot) linksOf(f store.BrainFile, n *note.Note) []string {
	p := sn.parsed[f.Sha]
	if p.linked {
		return p.links
	}
	var names []string
	for _, m := range note.WikiLinkRE.FindAllStringSubmatch(note.WithoutCode(n.Description+"\n"+n.Body), -1) {
		names = append(names, m[1])
	}
	if f.Sha != "" {
		p.links, p.linked = names, true
		sn.parsed[f.Sha] = p
	}
	return names
}

// Snapshot reads the brain's files as they are now.
func (b Brain) Snapshot() (*Snapshot, error) {
	files, err := b.Store.BrainFiles()
	if err != nil {
		return nil, err
	}
	return snapshotOf(files), nil
}

// SnapshotAfter is Snapshot reading only the notes that last, which may be nil, did not have as they are.
func (b Brain) SnapshotAfter(last *Snapshot) (*Snapshot, error) {
	files, err := b.Store.BrainFiles()
	if err != nil {
		return nil, err
	}
	parsed := map[string]parsedNote{}
	if last != nil {
		for _, f := range files {
			if p, ok := last.parsed[f.Sha]; ok {
				parsed[f.Sha] = p
			}
		}
	}
	return snapshotWith(files, parsed), nil
}

func snapshotOf(files []store.BrainFile) *Snapshot {
	return snapshotWith(files, map[string]parsedNote{})
}

func snapshotWith(files []store.BrainFile, parsed map[string]parsedNote) *Snapshot {
	sn := &Snapshot{Files: map[string]store.BrainFile{}, names: map[string]string{}, parsed: parsed}
	var archived []store.BrainFile
	for _, f := range files {
		sn.Files[f.Path] = f
		if !IsNote(f.Path) {
			continue
		}
		if _, arch := ShelfOf(f.Path); arch {
			archived = append(archived, f)
			continue
		}
		if n, err := sn.parse(f); err == nil {
			sn.names[n.Name] = f.Path
		}
		sn.names[strings.TrimSuffix(path.Base(f.Path), ".md")] = f.Path
	}
	for _, f := range archived {
		names := []string{strings.TrimSuffix(path.Base(f.Path), ".md")}
		if n, err := sn.parse(f); err == nil {
			names = append(names, n.Name)
		}
		for _, name := range names {
			if _, taken := sn.names[name]; !taken {
				sn.names[name] = f.Path
			}
		}
	}
	return sn
}

// Pushed is a file of the brain as a computer sends it to kamar's server: its content, or that it removed it.
type Pushed struct {
	Path    string
	Content []byte
	Removed bool
}

// Refused checks the notes a computer pushes with the checks a note an agent writes passes, against the brain as it
// will be once they are all written, and says why each note it refuses is, by path: a new note passes them all, and an
// edit what it adds. A note moved within the push is checked as an edit of the one it was.
func (b Brain) Refused(files []Pushed) (map[string]error, error) {
	checked := func(f Pushed) bool {
		_, archived := ShelfOf(f.Path)
		return !f.Removed && !archived && IsNote(f.Path)
	}
	refused := map[string]error{}
	if !slices.ContainsFunc(files, checked) {
		return refused, nil
	}
	now, err := b.Store.BrainFiles()
	if err != nil {
		return nil, err
	}
	current, after := map[string][]byte{}, map[string]store.BrainFile{}
	for _, f := range now {
		current[f.Path], after[f.Path] = f.Content, f
	}
	gone := map[string][]byte{}
	for _, f := range files {
		if f.Removed {
			gone[path.Base(f.Path)] = current[f.Path]
			delete(after, f.Path)
		} else {
			after[f.Path] = store.BrainFile{Path: f.Path, Content: f.Content}
		}
	}
	sn := snapshotOf(slices.SortedFunc(maps.Values(after), func(a, b store.BrainFile) int { return strings.Compare(a.Path, b.Path) }))
	sn.before = snapshotOf(now)
	for _, f := range files {
		if !checked(f) {
			continue
		}
		n, err := note.Parse(f.Content)
		if err != nil {
			continue
		}
		var before *note.Note
		old, had := current[f.Path]
		if !had {
			old = gone[path.Base(f.Path)]
		}
		if old != nil {
			if before, err = note.Parse(old); err != nil {
				before = &note.Note{Body: string(old)}
			}
		}
		if err := sn.guard(Checks{Tags: true, Links: true, Duplicates: true, Sources: true, State: true}, n, f.Path, before); err != nil {
			refused[f.Path] = err
		}
	}
	return refused, nil
}

// Graph sees the snapshot's notes as a graph of links, tags and sources.
func (sn *Snapshot) Graph() *graph.Graph {
	if sn.graph == nil {
		var notes, archived []graph.Note
		for _, p := range slices.Sorted(maps.Keys(sn.Files)) {
			if !IsNote(p) {
				continue
			}
			n, err := sn.parse(sn.Files[p])
			if err != nil {
				continue
			}
			if _, arch := ShelfOf(p); arch {
				archived = append(archived, graph.Note{Path: p, Note: n})
			} else {
				notes = append(notes, graph.Note{Path: p, Note: n})
			}
		}
		sn.graph = graph.New(notes).WithArchive(archived)
	}
	return sn.graph
}

// Resolve finds a note by its path, its name or its file name.
func (sn *Snapshot) Resolve(ref string) (string, bool) {
	ref = strings.TrimSpace(ref)
	for _, p := range []string{ref, ref + ".md"} {
		if _, ok := sn.Files[p]; ok && IsNote(p) {
			return p, true
		}
	}
	p, ok := sn.names[ref]
	return p, ok
}

// Note is a note's file and parsed form, refusing a missing note or one whose frontmatter does not parse.
func (sn *Snapshot) Note(ref string) (store.BrainFile, *note.Note, error) {
	p, ok := sn.Resolve(ref)
	if !ok {
		return store.BrainFile{}, nil, refuse(ErrNoNote, "There is no note %q in the brain.", ref)
	}
	f := sn.Files[p]
	n, err := note.Parse(f.Content)
	if err != nil {
		return f, nil, refuse(ErrInvalid, "The frontmatter of %s does not parse (%v). Fix it first.", p, err)
	}
	return f, n, nil
}

// reindex is the write that brings a shelf's index in step with its notes once ws are written, or false when it
// stays as it is.
func (sn *Snapshot) reindex(folder string, ws []store.BrainWrite, maxBytes int) (store.BrainWrite, bool) {
	notes := map[string][]byte{}
	for p, f := range sn.Files {
		if path.Dir(p) == folder && IsNote(p) {
			notes[p] = f.Content
		}
	}
	for _, w := range ws {
		switch {
		case path.Dir(w.Path) != folder || !IsNote(w.Path):
		case w.Content == nil:
			delete(notes, w.Path)
		default:
			notes[w.Path] = w.Content
		}
	}
	cur, had := sn.Files[folder+"/"+Index]
	if !had && len(notes) == 0 {
		return store.BrainWrite{}, false
	}
	var entries []shelfindex.Entry
	for _, p := range slices.Sorted(maps.Keys(notes)) {
		if n, err := note.Parse(notes[p]); err == nil {
			entries = append(entries, shelfindex.Entry{File: path.Base(p), Note: n})
		}
	}
	text := shelfindex.Build(string(cur.Content), entries, maxBytes)
	if had && text == string(cur.Content) {
		return store.BrainWrite{}, false
	}
	return store.BrainWrite{Path: folder + "/" + Index, Base: cur.Sha, Content: []byte(text)}, true
}

// withIndex adds to ws the writes that bring the indexes of these shelves in step with their notes.
func (sn *Snapshot) withIndex(ws []store.BrainWrite, folders ...string) []store.BrainWrite {
	notes := ws
	for _, folder := range folders {
		if w, ok := sn.reindex(folder, notes, 0); ok {
			ws = append(ws, w)
		}
	}
	return ws
}

// guard applies the checks to a note about to be written over before, which is nil for a new note.
func (sn *Snapshot) guard(checks Checks, n *note.Note, target string, before *note.Note) error {
	g := sn.Graph()
	if before == nil || n.Pending != before.Pending {
		if err := note.CheckPending(n.Pending); err != nil {
			return refuse(ErrInvalid, "%v.", err)
		}
	}
	if before == nil || n.Visibility != before.Visibility {
		if err := note.CheckVisibility(n.Visibility); err != nil {
			return refuse(ErrInvalid, "%v.", err)
		}
		if n.Visibility == note.Local {
			return refuse(ErrInvalid, "visibility: local keeps a note on the computer that saves it, and this one is saved on kamar's server, "+
				"where every computer gets it. Leave visibility out here; a note that must stay on one computer is written on that computer.")
		}
	}
	if checks.Tags {
		var fresh, kept []string
		for _, t := range n.Tags {
			if before != nil && slices.Contains(before.Tags, t) {
				kept = append(kept, t)
				continue
			}
			norm, err := note.NormalizeTag(t)
			if err != nil {
				return refuse(ErrInvalid, "%v.", err)
			}
			if norm != t && before != nil {
				return refuse(ErrInvalid, "Write the tag %q as %q.", t, norm)
			}
			if !slices.Contains(kept, norm) {
				kept = append(kept, norm)
				fresh = append(fresh, norm)
			}
		}
		// The tags in use are the brain's before the write: neither the note's own nor those of the notes written
		// with it, as in a push, count.
		inUse := g
		if sn.before != nil {
			inUse = sn.before.Graph()
		}
		if self := func(o graph.Note) bool { return o.Path == target }; slices.ContainsFunc(inUse.Notes, self) {
			inUse = graph.New(slices.DeleteFunc(slices.Clone(inUse.Notes), self))
		}
		if _, err := inUse.CheckTags(fresh); err != nil {
			return refuse(ErrInvalid, "%v. Tags in use: %s.", err, strings.Join(inUse.TagList(30), ", "))
		}
		n.Tags = kept
	}
	if checks.Links {
		old := ""
		if before != nil {
			old = before.Description + "\n" + before.Body
		}
		added := *n
		if before != nil {
			added.Supersedes = slices.DeleteFunc(slices.Clone(n.Supersedes), func(s string) bool { return slices.Contains(before.Supersedes, s) })
		}
		if missing := append(g.Missing(n.Description+"\n"+n.Body, old), g.UnknownSupersedes(&added)...); len(missing) > 0 {
			return refuse(ErrInvalid, "%s. Link only to notes that exist, by their name or file name; write the missing note first if it is needed.", strings.Join(missing, "; "))
		}
	}
	if checks.Sources && note.Cited(n.Kind) && len(n.Sources) == 0 && (before == nil || len(before.Sources) > 0 || before.Kind != n.Kind) {
		return refuse(ErrInvalid, "A %s needs `sources`, what it relies on (file:<repo>/<path>, commit:<repo>@<sha>, linear:<ID>, note:<name> or a URL), "+
			"so kamar notices when it stops being true.", n.Kind)
	}
	if checks.State && (before == nil || note.State(before) == "") {
		if says := note.State(n); says != "" {
			return refuse(ErrState, "It reads as how work stands (%s), with no sources: that lives in the issue tracker, git and kamar, not in the brain. "+
				"Keep only what outlasts it, as a pitfall or a decision with its sources.", says)
		}
	}
	if checks.Duplicates && before == nil {
		var same []string
		for _, o := range Similar(g, graph.Note{Path: target, Note: n}) {
			same = append(same, fmt.Sprintf("%s (%q: %s)", o.Path, o.Name, o.Description))
		}
		if len(same) > 0 {
			return refuse(ErrSimilar, "This looks like the same subject as %s. Update that note instead.", strings.Join(same, "; "))
		}
	}
	return nil
}

// secretsIn refuses a note with what looks like a secret in its fields, saying where without repeating it.
func secretsIn(n *note.Note) error {
	var where []string
	for _, f := range []struct{ field, text string }{
		{"name", n.Name}, {"description", n.Description}, {"tags", strings.Join(n.Tags, "\n")}, {"sources", strings.Join(n.Sources, "\n")},
	} {
		for _, s := range secrets.Scan([]byte(f.text)) {
			where = append(where, fmt.Sprintf("its %s (%s)", f.field, s.Kind))
		}
	}
	for _, s := range secrets.Scan([]byte(strings.TrimLeft(n.Body, "\n"))) {
		where = append(where, fmt.Sprintf("line %d of its body (%s)", s.Line, s.Kind))
	}
	if len(where) == 0 {
		return nil
	}
	return refuse(ErrSecret, "The note did not save: it holds what looks like a secret, in %s. %s", strings.Join(where, ", "), keepSecretsOut)
}

// commit writes the files as one operation.
func (b Brain) commit(machine, op string, ws []store.BrainWrite) error {
	apply := b.Store.ApplyBrain
	if b.back != nil {
		apply = func(ws []store.BrainWrite, machine, op string) ([]string, error) {
			return b.Store.ApplyBrainHeld(ws, machine, op, b.back.path, b.back.held)
		}
	}
	conflicts, err := apply(ws, machine, op)
	if err != nil {
		return err
	}
	if len(conflicts) > 0 {
		return refuse(ErrChanged, "%s changed since it was read, so nothing was saved. Read it again and redo the change.", conflicts[0])
	}
	return nil
}

// shelfFolder is the folder and scope of me or a project id.
func shelfFolder(to string) (string, string, error) {
	folder, err := wongmemory.Folder(to)
	if err != nil {
		return "", "", refuse(ErrInvalid, "%q is not a shelf: use me or a project id.", to)
	}
	if to == "me" {
		return folder, "global", nil
	}
	return folder, "project:" + to, nil
}

func validSources(sources []string) error {
	if bad := slices.IndexFunc(sources, func(s string) bool { return !memcheck.ValidSource(s) }); bad >= 0 {
		return refuse(ErrInvalid, "Source %q not understood: use linear:<ID>, file:<repo>/<path>, commit:<repo>@<sha>, note:<name> or a URL.", sources[bad])
	}
	return nil
}

// CreateNote writes a new note on a shelf, me or a project id, and adds it to that shelf's index.
func (b Brain) CreateNote(machine, to string, n *note.Note, checks Checks) (string, string, error) {
	folder, scope, err := shelfFolder(to)
	if err != nil {
		return "", "", err
	}
	n.Name = strings.Join(strings.Fields(n.Name), " ")
	n.Description = strings.Join(strings.Fields(n.Description), " ")
	if n.Name == "" || strings.ContainsAny(n.Name, "[]|#") {
		return "", "", refuse(ErrInvalid, "A note needs a name, without [ ] | or #, which links use.")
	}
	if n.Description == "" {
		return "", "", refuse(ErrInvalid, "A note needs a one-line description.")
	}
	n.Scope = scope
	stem, err := Stem(n.Name)
	if err != nil {
		return "", "", refuse(ErrInvalid, "The name needs at least one letter or digit to make a file name from.")
	}
	n.Alias(stem)
	if err := validSources(n.Sources); err != nil {
		return "", "", err
	}
	if checks.Secrets {
		if err := secretsIn(n); err != nil {
			return "", "", err
		}
	}
	data, err := n.Marshal()
	if err != nil {
		return "", "", err
	}
	if _, err := note.Parse(data); err != nil {
		return "", "", refuse(ErrInvalid, "The note is not valid: %v.", err)
	}
	sn, err := b.Snapshot()
	if err != nil {
		return "", "", err
	}
	target := folder + "/" + stem + ".md"
	if _, taken := sn.Files[target]; taken {
		return "", "", refuse(ErrTaken, "There is already a note at %s: give this one another name, or edit that one.", target)
	}
	if err := sn.guard(checks, n, target, nil); err != nil {
		return "", "", err
	}
	if data, err = n.Marshal(); err != nil {
		return "", "", err
	}
	ws := sn.withIndex([]store.BrainWrite{{Path: target, Content: data}}, folder)
	op := store.NewOp("create")
	return target, op, b.commit(machine, op, ws)
}

// EditNote replaces a note's file with data, unless it changed since base or the new file does not parse, and keeps
// its line in the index in step with its name and description.
func (b Brain) EditNote(machine, ref, base string, data []byte, checks Checks) (string, error) {
	sn, err := b.Snapshot()
	if err != nil {
		return "", err
	}
	p, ok := sn.Resolve(ref)
	if !ok {
		return "", refuse(ErrNoNote, "There is no note %q in the brain.", ref)
	}
	n, err := note.Parse(data)
	if err != nil {
		return "", refuse(ErrInvalid, "The note did not save: %v. Fix the frontmatter and save again.", err)
	}
	if found := secrets.Scan(data); len(found) > 0 {
		return "", refuse(ErrSecret, "%s did not save: it would hold what looks like a secret, at %s of the file. %s", p, secrets.List(found), keepSecretsOut)
	}
	before, err := note.Parse(sn.Files[p].Content)
	if err != nil {
		before = &note.Note{Body: string(sn.Files[p].Content)}
	}
	if err := sn.guard(checks, n, p, before); err != nil {
		return "", err
	}
	if checks.Tags && !slices.Equal(n.Tags, before.Tags) {
		if data, err = n.Marshal(); err != nil {
			return "", err
		}
	}
	ws := []store.BrainWrite{{Path: p, Base: base, Content: data}}
	if _, arch := ShelfOf(p); !arch {
		ws = sn.withIndex(ws, path.Dir(p))
	}
	return store.Sha(data), b.commit(machine, store.NewOp("edit"), ws)
}

// SetDescription changes a note's description, and its line in the index.
func (b Brain) SetDescription(machine, ref, base, description string) (string, error) {
	description = strings.Join(strings.Fields(description), " ")
	if description == "" {
		return "", refuse(ErrInvalid, "A note needs a one-line description.")
	}
	sn, err := b.Snapshot()
	if err != nil {
		return "", err
	}
	f, n, err := sn.Note(ref)
	if err != nil {
		return "", err
	}
	n.Description = description
	data, err := n.Marshal()
	if err != nil {
		return "", err
	}
	return b.EditNote(machine, f.Path, base, data, Checks{})
}

// SetBody puts text in place of lines from up to to of a note's body, or after it when from is -1.
func (b Brain) SetBody(machine, ref, base string, from, to int, text string) (string, error) {
	sn, err := b.Snapshot()
	if err != nil {
		return "", err
	}
	f, n, err := sn.Note(ref)
	if err != nil {
		return "", err
	}
	body, fits := SpliceBody(n.Body, from, to, text)
	if base != f.Sha || !fits {
		return "", refuse(ErrChanged, "This note changed since you opened it, so your text was not saved.")
	}
	data := append([]byte(nil), f.Content[:len(f.Content)-len(n.Body)]...)
	data = append(data, body...)
	return b.EditNote(machine, f.Path, base, data, Checks{})
}

// RenameNote gives a note a new name and file name, rewriting its index line and the links to it in other notes.
func (b Brain) RenameNote(machine, ref, name string) (string, string, error) {
	return b.renameNote(machine, "rename", ref, name, nil)
}

// RewriteRenamed writes a note again, over the version r starts from, and gives it a new name, as one operation of
// kind. It returns the note's new path and the operation.
func (b Brain) RewriteRenamed(machine, kind string, r Rewrite, name string) (string, string, error) {
	return b.renameNote(machine, kind, r.Path, name, &r)
}

func (b Brain) renameNote(machine, kind, ref, name string, over *Rewrite) (string, string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || strings.ContainsAny(name, "[]|#") {
		return "", "", refuse(ErrInvalid, "A note needs a name, without [ ] | or #, which links use.")
	}
	sn, err := b.Snapshot()
	if err != nil {
		return "", "", err
	}
	f, n, err := sn.Note(ref)
	if err != nil {
		return "", "", err
	}
	if name == n.Name && over == nil {
		return f.Path, "", nil
	}
	stem, err := Stem(name)
	if err != nil {
		return "", "", refuse(ErrInvalid, "The name needs at least one letter or digit to make a file name from.")
	}
	folder, file := path.Dir(f.Path), path.Base(f.Path)
	target := folder + "/" + stem + ".md"
	if _, taken := sn.Files[target]; taken && target != f.Path {
		return "", "", refuse(ErrTaken, "There is already a note at %s. Pick another name.", target)
	}
	oldName, oldStem := n.Name, strings.TrimSuffix(file, ".md")
	rename := func(m string) string {
		at := note.WikiLinkRE.FindStringSubmatchIndex(m)
		linked := strings.TrimSpace(m[at[2]:at[3]])
		if p, ok := sn.Resolve(linked); !ok || p != f.Path {
			return m
		}
		to := name
		if linked == oldStem && linked != oldName {
			to = stem
		}
		return m[:at[2]] + to + m[at[3]:]
	}
	relink := func(text string) string {
		return note.OutsideCode(text, func(text string) string { return note.WikiLinkRE.ReplaceAllStringFunc(text, rename) })
	}
	if over != nil {
		if over.Base != f.Sha {
			return "", "", refuse(ErrChanged, "%s changed since it was read, so nothing was saved. Read it again and redo the change.", f.Path)
		}
		if n, err = Valid(over.Content); err != nil {
			return "", "", refuse(ErrInvalid, "%s: %v", f.Path, err)
		}
	}
	n.Name, n.Description, n.Body = name, relink(n.Description), relink(n.Body)
	n.Alias(stem)
	data, err := n.Marshal()
	if err != nil {
		return "", "", err
	}
	ws := []store.BrainWrite{{Path: target, Content: data}}
	if target == f.Path {
		ws[0].Base = f.Sha
	} else {
		ws = append(ws, store.BrainWrite{Path: f.Path, Base: f.Sha})
	}
	for _, p := range slices.Sorted(maps.Keys(sn.Files)) {
		o := sn.Files[p]
		if !IsNote(p) || p == f.Path {
			continue
		}
		if text := relink(string(o.Content)); text != string(o.Content) {
			ws = append(ws, store.BrainWrite{Path: p, Base: o.Sha, Content: []byte(text)})
		}
	}
	if _, arch := ShelfOf(f.Path); !arch {
		ws = sn.withIndex(ws, folder)
	}
	op := store.NewOp(kind)
	return target, op, b.commit(machine, op, ws)
}

// MoveNote puts a note on another shelf, with that shelf's scope, and moves its index line along.
func (b Brain) MoveNote(machine, ref, to string) (string, string, error) {
	folder, scope, err := shelfFolder(to)
	if err != nil {
		return "", "", err
	}
	sn, err := b.Snapshot()
	if err != nil {
		return "", "", err
	}
	f, n, err := sn.Note(ref)
	if err != nil {
		return "", "", err
	}
	if _, arch := ShelfOf(f.Path); arch {
		return "", "", refuse(ErrInvalid, "%s is archived: bring it back before you move it.", f.Path)
	}
	from, file := path.Dir(f.Path), path.Base(f.Path)
	target := folder + "/" + file
	if folder == from {
		return "", "", refuse(ErrInvalid, "%s is already on that shelf.", f.Path)
	}
	if _, taken := sn.Files[target]; taken {
		return "", "", refuse(ErrTaken, "There is already a note at %s. Rename one of them first.", target)
	}
	n.Scope = scope
	data, err := n.Marshal()
	if err != nil {
		return "", "", err
	}
	ws := sn.withIndex([]store.BrainWrite{{Path: target, Content: data}, {Path: f.Path, Base: f.Sha}}, from, folder)
	op := store.NewOp("move")
	return target, op, b.commit(machine, op, ws)
}

// ArchiveNote moves a note into its shelf's archive, or with back out of it, moving its index line along.
func (b Brain) ArchiveNote(machine, ref string, back bool) (string, string, error) {
	sn, err := b.Snapshot()
	if err != nil {
		return "", "", err
	}
	p, ok := sn.Resolve(ref)
	if !ok {
		return "", "", refuse(ErrNoNote, "There is no note %q in the brain.", ref)
	}
	f := sn.Files[p]
	from, file := path.Dir(f.Path), path.Base(f.Path)
	_, archived := ShelfOf(f.Path)
	to, kind := from+"/archive", "archive"
	switch {
	case back && !archived:
		return "", "", refuse(ErrInvalid, "%s is not archived.", f.Path)
	case back:
		to, kind = path.Dir(from), "unarchive"
	case archived:
		return "", "", refuse(ErrInvalid, "%s is already archived.", f.Path)
	}
	target := to + "/" + file
	if _, taken := sn.Files[target]; taken {
		return "", "", refuse(ErrTaken, "There is already a note at %s. Rename one of them first.", target)
	}
	shelf := from
	if back {
		shelf = to
	}
	ws := sn.withIndex([]store.BrainWrite{{Path: target, Content: f.Content}, {Path: f.Path, Base: f.Sha}}, shelf)
	op := store.NewOp(kind)
	return target, op, b.commit(machine, op, ws)
}

// DeleteNote removes a note and its index line; both stay in the history.
func (b Brain) DeleteNote(machine, ref string) (string, error) {
	sn, err := b.Snapshot()
	if err != nil {
		return "", err
	}
	p, ok := sn.Resolve(ref)
	if !ok {
		return "", refuse(ErrNoNote, "There is no note %q in the brain.", ref)
	}
	f := sn.Files[p]
	ws := []store.BrainWrite{{Path: p, Base: f.Sha}}
	if _, arch := ShelfOf(p); !arch {
		ws = sn.withIndex(ws, path.Dir(p))
	}
	op := store.NewOp("delete")
	return op, b.commit(machine, op, ws)
}

// VerifyNote adds sources to a note and marks it verified today, unless what the last check found on it is still
// open.
func (b Brain) VerifyNote(machine, ref string, sources, open []string, today time.Time) (string, error) {
	sn, err := b.Snapshot()
	if err != nil {
		return "", err
	}
	f, n, err := sn.Note(ref)
	if err != nil {
		return "", err
	}
	if err := validSources(sources); err != nil {
		return "", err
	}
	if found := secrets.Scan([]byte(strings.Join(sources, "\n"))); len(found) > 0 {
		return "", refuse(ErrSecret, "Source %d holds what looks like a secret (%s), so %s was not verified. Cite it without the secret.", found[0].Line, found[0].Kind, f.Path)
	}
	if len(open) > 0 {
		return "", refuse(ErrInvalid, "%s still has findings open, so it was not verified: %s. Fix them first.", f.Path, strings.Join(open, "; "))
	}
	for _, src := range sources {
		if !slices.Contains(n.Sources, src) {
			n.Sources = append(n.Sources, src)
		}
	}
	n.Verified, _ = time.Parse(time.DateOnly, today.Format(time.DateOnly))
	data, err := n.Marshal()
	if err != nil {
		return "", err
	}
	return store.Sha(data), b.commit(machine, store.NewOp("verify"), []store.BrainWrite{{Path: f.Path, Base: f.Sha, Content: data}})
}

// Changes are the versions one change wrote: its whole operation when it was one, or that version alone.
func (b Brain) Changes(seq int64) ([]store.BrainChange, error) {
	v, err := b.Store.BrainVersion(seq)
	if err != nil {
		return nil, err
	}
	if !strings.Contains(v.Op, ":") {
		return []store.BrainChange{v}, nil
	}
	return b.Store.BrainOp(v.Op)
}

// Latest says whether every version a change wrote is still its file's latest, so that it can be undone. The index of a
// shelf, which every change of its notes writes again, may be behind when the change wrote notes: it is made from them.
// A correction can be once an agent wrote the note again, and a note's being forgotten though those that linked to it changed.
func (b Brain) Latest(vs []store.BrainChange) bool {
	if len(vs) > 0 {
		if w := b.saidBy(vs[0].Op); w != nil {
			f, err := b.Store.BrainFile(w.Path)
			return w.Kind == store.Forgotten || err == nil && b.asCorrected(*w, f)
		}
	}
	notes := slices.ContainsFunc(vs, func(v store.BrainChange) bool { return IsNote(v.Path) })
	for _, v := range vs {
		if notes && path.Base(v.Path) == Index {
			continue
		}
		if latest, err := b.Store.BrainLatest(v.Path); err != nil || latest != v.Seq {
			return false
		}
	}
	return true
}

// Undo reverts a change, its whole operation when it was one, as a new operation: each file goes back to the
// version before it, or away when the change made it. A later change to any of them stops it, but for a shelf's index,
// which is made again from the notes as they are left. A correction of the user's goes back with its rewriting, and a note
// they had forgotten comes back as Recover does; undoing that has the correction hold again, and the note forgotten.
func (b Brain) Undo(seq int64, machine string) (string, error) {
	vs, err := b.Changes(seq)
	if err != nil {
		return "", err
	}
	if w := b.saidBy(vs[0].Op); w != nil {
		if w.Kind == store.Forgotten {
			return b.recover(machine, *w)
		}
		return b.undoCorrection(machine, *w)
	}
	if !b.Latest(vs) {
		return "", refuse(ErrNotLatest, "A later change replaced part of this, so it was not undone. Restore the versions you want from the history.")
	}
	if kind, _, _ := strings.Cut(vs[0].Op, ":"); kind == OpRecover {
		// The note itself is the first its operation writes.
		_, op, err := b.Forget(machine, slices.MinFunc(vs, func(x, y store.BrainChange) int { return cmp.Compare(x.Seq, y.Seq) }).Path)
		return op, err
	}
	var ws []store.BrainWrite
	var behind []string
	for _, v := range vs {
		if latest, err := b.Store.BrainLatest(v.Path); err != nil {
			return "", err
		} else if latest != v.Seq {
			behind = append(behind, path.Dir(v.Path))
			continue
		}
		prev, ok, err := b.Store.BrainPrevious(v)
		if err != nil {
			return "", err
		}
		w := store.BrainWrite{Path: v.Path, Base: v.Sha}
		if ok && prev.Sha != "" {
			w.Content = prev.Content
		}
		ws = append(ws, w)
	}
	if len(behind) > 0 {
		sn, err := b.Snapshot()
		if err != nil {
			return "", err
		}
		ws = sn.withIndex(ws, behind...)
	}
	op := store.NewOp("undo")
	if err := b.commit(machine, op, ws); err != nil {
		if errors.Is(err, ErrChanged) {
			return "", refuse(ErrNotLatest, "A later change replaced part of this, so it was not undone. Restore the versions you want from the history.")
		}
		return "", err
	}
	return op, nil
}

// RestoreVersion makes a past version of a file its current one, as a new change, unless the file changed since
// base; a note brought back this way gets its line in the index again.
func (b Brain) RestoreVersion(seq int64, base, machine string) (string, error) {
	v, err := b.Store.BrainVersion(seq)
	if err != nil {
		return "", err
	}
	sn, err := b.Snapshot()
	if err != nil {
		return "", err
	}
	w := store.BrainWrite{Path: v.Path, Base: base}
	if v.Sha != "" {
		w.Content = v.Content
	}
	ws := []store.BrainWrite{w}
	if _, arch := ShelfOf(v.Path); IsNote(v.Path) && !arch {
		ws = sn.withIndex(ws, path.Dir(v.Path))
	}
	op := store.NewOp("restore")
	if err := b.commit(machine, op, ws); err != nil {
		return "", err
	}
	return op, nil
}

// SpliceBody puts text in place of lines from up to to of a body, or after its last line when from is -1.
func SpliceBody(body string, from, to int, text string) (string, bool) {
	text = strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if from < 0 {
		if strings.TrimSpace(text) == "" {
			return body, true
		}
		if rest := strings.TrimRight(body, "\n"); strings.TrimSpace(rest) != "" {
			return rest + "\n\n" + text + "\n", true
		}
		return strings.Repeat("\n", min(1, strings.Count(body, "\n"))) + text + "\n", true
	}
	lines := strings.Split(body, "\n")
	if from > to || to > len(lines) {
		return "", false
	}
	var repl []string
	if strings.TrimSpace(text) != "" {
		repl = strings.Split(text, "\n")
	}
	out := slices.Concat(lines[:from], repl, lines[to:])
	if repl == nil && from > 0 && from < len(out) && strings.TrimSpace(out[from-1]) == "" && strings.TrimSpace(out[from]) == "" {
		out = slices.Delete(out, from, from+1)
	}
	s := strings.Join(out, "\n")
	if !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	return s, true
}
