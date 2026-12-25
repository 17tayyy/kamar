package memory

import (
	"log"
	"path"
	"slices"
	"strings"

	"github.com/17tayyy/wong/memory/graph"
	"github.com/17tayyy/wong/memory/note"

	"github.com/17tayyy/kamar/internal/store"
)

// Trail tells where the notes the user spoke of have been and what they were called there: who was given the brain
// before they spoke, or proposed a change then, may know a note by a path or a name it has no more.
type Trail struct {
	sn    *Snapshot
	lives *Lives
}

// Trail reads the history of the brain that sn is of.
func (b Brain) Trail(sn *Snapshot) Trail {
	vs, err := b.NoteVersions(0)
	if err != nil {
		log.Printf("following the notes of the brain through its history: %v", err)
	}
	return Trail{sn: sn, lives: LivesOf(vs)}
}

// of are the lives of the note with the words w: the one where it is now, and the one it had when the user spoke, which
// is another when a computer moved the note and changed it at once, or when it is gone.
func (tr Trail) of(w store.Words) []*Life {
	var out []*Life
	if life := tr.lives.Now(w.Path); life != nil {
		out = append(out, life)
	}
	if life := tr.lives.Known(w.Origin, w.SaidSeq); life != nil && life.Gone {
		out = append(out, life)
	}
	return out
}

// Paths are those the note with the words w has had, the one where it is now first.
func (tr Trail) Paths(w store.Words) []string {
	out := []string{w.Path, w.Origin}
	for _, life := range tr.of(w) {
		out = append(out, life.Paths()...)
	}
	var once []string
	for _, p := range out {
		if !slices.Contains(once, p) {
			once = append(once, p)
		}
	}
	return once
}

// Near says whether the note with the words w is or has been among those a note of shelf goes with.
func (tr Trail) Near(w store.Words, shelf string) bool {
	return goesWith(w.Path, shelf) || slices.ContainsFunc(tr.Paths(w), func(p string) bool { return goesWith(p, shelf) })
}

// goesWith says whether the note at p is read with those of a shelf: the shelf's own, and the user's with any project's.
func goesWith(p, shelf string) bool {
	on, _ := ShelfOf(p)
	return on == shelf || on == "me" || shelf == "me"
}

// names are those the note with the words w has: its file's, and the one it gives itself, which may not be the same.
// Archived, it has none that a note still on its shelf has, as that is the one they name.
func (tr Trail) names(w store.Words) []string {
	content := w.Before
	if f, ok := tr.sn.Files[w.Path]; ok {
		content = f.Content
	}
	names := []string{stemOf(w.Path)}
	if n, err := note.Parse(content); err == nil && n.Name != "" && n.Name != names[0] {
		names = append(names, n.Name)
	}
	if on, archived := ShelfOf(w.Path); archived {
		names = slices.DeleteFunc(names, func(name string) bool { return tr.sn.named(on, name, w.Path) })
	}
	return names
}

// NamesFor are the names by which a note of shelf that supersedes them would take the place of the note with the words w,
// or bring back what it said: those it has, when it goes with that shelf's, and those it had while it did, unless another
// note of the shelf it had them on has them now.
func (tr Trail) NamesFor(w store.Words, shelf string) []string {
	var names []string
	if goesWith(w.Path, shelf) {
		names = tr.names(w)
	}
	had := func(p, name string) {
		on, _ := ShelfOf(p)
		if name != "" && !slices.Contains(names, name) && goesWith(p, shelf) && !tr.sn.named(on, name, w.Path) {
			names = append(names, name)
		}
	}
	had(w.Origin, stemOf(w.Origin))
	if was, err := note.Parse(w.Before); err == nil {
		had(w.Origin, was.Name)
	}
	for _, life := range tr.of(w) {
		for _, v := range life.Versions {
			had(v.Path, stemOf(v.Path))
			had(v.Path, v.Name)
		}
	}
	return names
}

// superseded is the path of the first note of all that one of shelf superseding the notes with these names reaches.
func (tr Trail) superseded(all []store.Words, shelf string, supersedes []string) string {
	for _, w := range all {
		if slices.ContainsFunc(tr.NamesFor(w, shelf), func(name string) bool { return slices.Contains(supersedes, name) }) {
			return w.Path
		}
	}
	return ""
}

// Knew is what the user said of the note that a path meant to who knew the brain up to the change seq, wherever it is
// now, among the words said; nil when they said nothing.
func (tr Trail) Knew(said []store.Words, p string, seq int64) *store.Words {
	life := tr.lives.Known(p, seq)
	if life == nil {
		return nil
	}
	for _, w := range said {
		if w.Path == life.Path || slices.Contains(tr.of(w), life) {
			return &w
		}
	}
	return nil
}

// named says whether a note of a shelf, other than the one at except and those archived, has a name.
func (sn *Snapshot) named(shelf, name, except string) bool {
	for p, f := range sn.Files {
		if on, archived := ShelfOf(p); on != shelf || archived || p == except || !IsNote(p) {
			continue
		}
		if stemOf(p) == name {
			return true
		}
		if n, err := sn.parse(f); err == nil && n.Name == name {
			return true
		}
	}
	return false
}

// Alike says how much the file at to, which reads data, is the note that was at from, last at the version sha, once a
// computer moved it: 1 when it has its name, or says what it said under another; less when it has neither but is still on
// its subject; and 0 when it is another note. was are the versions to know it by, each with the name the note had in it,
// which may not be its file's.
func Alike(to string, data []byte, from, sha string, was ...[]byte) float64 {
	if path.Base(to) == path.Base(from) || store.Sha(data) == sha {
		return 1
	}
	n, err := note.Parse(data)
	if err != nil {
		return 0
	}
	if n.Name == stemOf(from) {
		return 1
	}
	says := func(name string) string {
		as := *n
		as.Name = name
		text, err := as.Marshal()
		if err != nil {
			return ""
		}
		return store.Sha(text)
	}
	if says(stemOf(from)) == sha {
		return 1
	}
	most := 0.0
	for _, v := range was {
		o, err := note.Parse(v)
		if err != nil {
			continue
		}
		if text, err := o.Marshal(); n.Name == o.Name || err == nil && says(o.Name) == store.Sha(text) {
			return 1
		}
		// It is compared as if it had stayed on its shelf, and though it says that it supersedes the note.
		now := *n
		now.Supersedes = nil
		if len(Similar(graph.New([]graph.Note{{Path: from, Note: o}}), graph.Note{Path: path.Join(path.Dir(from), path.Base(to)), Note: &now})) == 0 {
			continue
		}
		words := func(n *note.Note) map[string]bool { return graph.Words(n.Name + " " + n.Description + " " + n.Body) }
		most = max(most, min(graph.Jaccard(words(o), words(n)), 0.99))
	}
	return most
}

func stemOf(p string) string { return strings.TrimSuffix(path.Base(p), ".md") }
