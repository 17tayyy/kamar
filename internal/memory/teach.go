package memory

import (
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/17tayyy/wong/memory/note"
	"github.com/17tayyy/wong/memory/search"
	"github.com/17tayyy/wong/memory/secrets"

	"github.com/17tayyy/kamar/internal/memory/lead"
	"github.com/17tayyy/kamar/internal/store"
)

// The user teaches the brain something in their own words. It is a note at once, as they wrote it, and holds as what they
// say of a note does; an agent then gives it a title, a kind and tags, or takes it into the note there was of the same.

const (
	taughtNameWords = 7
	taughtNameMost  = 60
	taughtTitleMost = 160
)

// Teach writes a note on a shelf with what the user says, whatever it is on or looks like: they are its source. Taught
// again as it is, it is the same note. It returns the note's path and the operation.
func (b Brain) Teach(machine, shelf, said string, es bool) (string, string, error) {
	said = strings.TrimSpace(strings.ReplaceAll(said, "\r\n", "\n"))
	switch {
	case said == "":
		return "", "", refuse(ErrInvalid, "Say what the brain should know.")
	case len(said) > maxSaid:
		return "", "", refuse(ErrInvalid, "What you teach takes up to %d bytes, and this has %d.", maxSaid, len(said))
	}
	if found := secrets.Scan([]byte(said)); len(found) > 0 {
		return "", "", refuse(ErrSecret, "It was not saved: it holds what looks like a secret, at %s. %s", secrets.List(found), keepSecretsOut)
	}
	folder, scope, err := shelfFolder(shelf)
	if err != nil {
		return "", "", err
	}
	sn, err := b.Snapshot()
	if err != nil {
		return "", "", err
	}
	all, err := b.Store.NoteWords()
	if err != nil {
		return "", "", err
	}
	for _, w := range all {
		if on, _ := ShelfOf(w.Path); w.Taught() && w.Said == said && on == shelf && sn.Files[w.Path].Sha != "" {
			return w.Path, w.Op, nil
		}
	}
	name := sn.freeName(folder, taughtName(said, es), all)
	n := note.New(name, "", note.Preference, scope, "\n"+said+"\n")
	if n.Description = FirstSentence(n, taughtTitleMost); n.Description == "" {
		n.Description = clipped(strings.Join(strings.Fields(said), " "), taughtTitleMost)
	}
	p := folder + "/" + name + ".md"
	data, err := saved(p, n)
	if err != nil {
		return "", "", err
	}
	op := store.NewOp(OpTeach)
	return p, op, changed(b.Store.SayOfNote(sn.reindexed([]store.BrainWrite{{Path: p, Content: data}}), machine, op,
		store.Words{Path: p, Kind: store.Corrected, Said: said, State: store.WordsWaiting, Before: data, Sha: store.Sha(data)}))
}

// taughtName is the name of a note, and of its file, from the first words of what the user taught.
func taughtName(said string, es bool) string {
	words := strings.FieldsFunc(search.Fold(said), func(r rune) bool { return r > unicode.MaxASCII || !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	name := ""
	for _, w := range words[:min(len(words), taughtNameWords)] {
		if name != "" && len(name)+len(w) >= taughtNameMost {
			break
		}
		name += "-" + w
	}
	name = strings.Trim(name[:min(len(name), taughtNameMost)], "-")
	if stem, err := Stem(name); err == nil {
		return stem
	}
	if es {
		return "lo-que-dijiste"
	}
	return "what-you-said"
}

// freeName is a name no note of the brain has, archived ones and those the user had forgotten too: this one, or else with
// a number after it.
func (sn *Snapshot) freeName(folder, name string, said []store.Words) string {
	taken := func(name string) bool {
		_, named := sn.names[name]
		return named || sn.Files[folder+"/"+name+".md"].Sha != "" || slices.ContainsFunc(said, func(w store.Words) bool { return path.Base(w.Path) == name+".md" })
	}
	free := name
	for i := 2; taken(free); i++ {
		free = name + "-" + strconv.Itoa(i)
	}
	return free
}

func clipped(s string, most int) string {
	if r := []rune(s); len(r) > most {
		return strings.TrimSpace(string(r[:most-1])) + "…"
	}
	return s
}

func normalTags(tags []string) []string {
	var out []string
	for _, t := range tags {
		if t, err := note.NormalizeTag(t); err == nil && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

// startsTasks says whether the note at p would be among those tasks start with, were it of a kind: of the user's own,
// only their preferences are, for all their projects.
func startsTasks(p string, kind note.Kind) bool {
	shelf, _ := ShelfOf(p)
	_, starts := startOrder[kind]
	return starts && (shelf != "me" || kind == note.Preference)
}

// forEveryone says whether every task gets the note at p, whatever its project.
func forEveryone(p string, n *note.Note) bool {
	everyone, _ := StartsWork(p, n)
	return everyone
}

// wasTaught says whether the note the words w are of is one the user taught, or took in something they did.
func (b Brain) wasTaught(w store.Words) bool {
	for was := &w; was != nil; {
		if was.Taught() || strings.HasPrefix(was.Op, OpTeachInto+":") {
			return true
		}
		var err error
		if was, err = b.Store.WordsBefore(*was); err != nil {
			return false
		}
	}
	return false
}

// AsTaught says whether a note's text is still what the user taught.
func AsTaught(n *note.Note, w store.Words) bool {
	return strings.TrimSpace(n.Body) == strings.TrimSpace(w.Said)
}

// NearTaught are the notes of these shelves that have the most to do with what the user taught: up to most of them, the
// closest first, for an agent to say whether one is of the same. Archived ones are not among them, nor those of the user's
// own that not every task gets: what is taught would not reach the tasks from there, or would take the rest with it.
func (b Brain) NearTaught(w store.Words, shelves []string, most int) ([]store.BrainFile, error) {
	sn, err := b.Snapshot()
	if err != nil {
		return nil, err
	}
	var files []store.BrainFile
	var docs []search.Doc
	for _, e := range sn.Library() {
		f := sn.Files[e.Path]
		if e.Archived || e.Error != "" || e.Path == w.Path || !slices.Contains(shelves, e.Shelf) || len(f.Content) > WholeNote ||
			e.Shelf == "me" && !forEveryone(e.Path, e.Note) {
			continue
		}
		files, docs = append(files, f), append(docs, search.FileDoc(e.Note, e.Path))
	}
	var out []store.BrainFile
	for _, h := range search.Hits(search.New(docs).Scores(search.Query{Text: w.Said})) {
		if out = append(out, files[h.I]); len(out) == most {
			break
		}
	}
	return out, nil
}

// OrderTaught writes over its version base what an agent made of a note the user taught: its title, its kind, its tags and
// its text. It keeps its name, and the user as its source.
func (b Brain) OrderTaught(machine string, w store.Words, base string, r Rewritten) error {
	sn, err := b.Snapshot()
	if err != nil {
		return err
	}
	f, n, err := sn.Note(w.Path)
	switch {
	case err != nil:
		return err
	case f.Sha != base:
		return refuse(ErrChanged, "%s changed while it was put in order.", w.Path)
	}
	before := *n
	n.Description, n.Body = strings.Join(strings.Fields(r.Description), " "), "\n"+strings.TrimSpace(r.Body)+"\n"
	if n.Description == "" || strings.TrimSpace(r.Body) == "" {
		return refuse(ErrInvalid, "The note was left without a title or a text.")
	}
	if kind, err := note.ParseKind(strings.TrimSpace(r.Kind)); err == nil && startsTasks(w.Path, kind) {
		n.Kind = kind
	}
	n.Tags = normalTags(r.Tags)
	if err := sn.guard(Checks{Links: true}, n, w.Path, &before); err != nil {
		return err
	}
	if err := secretsIn(n); err != nil {
		return err
	}
	data, err := saved(w.Path, n)
	if err != nil {
		return err
	}
	return changed(b.Store.Rewritten(w.ID, store.Sha(data), sn.reindexed([]store.BrainWrite{{Path: w.Path, Base: base, Content: data}}),
		machine, store.NewOp(OpRewrite)))
}

// TeachInto takes what the user taught into the note there was of the same, over the version base of each, as a correction
// of theirs, and the note they taught goes. What they had said of the other that no agent wrote into it yet stays with it.
func (b Brain) TeachInto(machine string, w store.Words, base, into, intoBase string, es bool) error {
	sn, err := b.Snapshot()
	if err != nil {
		return err
	}
	f, n, err := sn.Note(into)
	switch {
	case err != nil:
		return err
	case f.Sha != intoBase || sn.Files[w.Path].Sha != base:
		return refuse(ErrChanged, "%s or %s changed while an agent read them.", w.Path, f.Path)
	}
	was, err := b.Store.WordsOn(f.Path)
	if err != nil {
		return err
	}
	said := w.Said
	if was != nil && was.Kind == store.Corrected {
		if bare, waits := lead.Without(n, was.Said); waits {
			n, said = bare, was.Said+"\n\n"+said
		}
	}
	putInFront(n, said, es)
	if !startsTasks(f.Path, n.Kind) {
		// What the user teaches reaches every task from the start, also from here.
		n.Kind = note.Preference
	}
	data, err := saved(f.Path, n)
	if err != nil {
		return err
	}
	ws := []store.BrainWrite{{Path: f.Path, Base: f.Sha, Content: data}, {Path: w.Path, Base: base}}
	for _, o := range sn.unlinking(w.Path) {
		if o.Path != f.Path {
			ws = append(ws, o)
		}
	}
	return changed(b.Store.SayTaught(w.ID, sn.reindexed(ws), machine, store.NewOp(OpTeachInto), store.Words{Path: f.Path, Kind: store.Corrected,
		Said: said, State: store.WordsWaiting, Before: f.Content, Sha: store.Sha(data)}))
}
