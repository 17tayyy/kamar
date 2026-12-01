package memory

import (
	"cmp"
	"errors"
	"maps"
	"path"
	"slices"

	"github.com/17tayyy/kamar/internal/memory/note"
	"github.com/17tayyy/kamar/internal/memory/shelfindex"
	"github.com/17tayyy/kamar/internal/store"
)

// Rewrite is a note written again over the version Base, as the librarian keeps the brain.
type Rewrite struct {
	Path    string
	Base    string
	Content []byte
}

// RewriteNotes writes the notes again as one operation of kind, with their shelves' indexes in step, and returns the
// operation, "" when it wrote nothing. A note that changed since its base stops the whole of it.
func (b Brain) RewriteNotes(machine, kind string, notes []Rewrite) (string, error) {
	if len(notes) == 0 {
		return "", nil
	}
	sn, err := b.Snapshot()
	if err != nil {
		return "", err
	}
	var ws []store.BrainWrite
	var folders []string
	for _, r := range notes {
		if _, err := Valid(r.Content); err != nil {
			return "", refuse(ErrInvalid, "%s: %v", r.Path, err)
		}
		if _, ok := sn.Files[r.Path]; !ok || !IsNote(r.Path) {
			return "", refuse(ErrNoNote, "There is no note %q in the brain.", r.Path)
		}
		ws = append(ws, store.BrainWrite{Path: r.Path, Base: r.Base, Content: r.Content})
		if _, arch := ShelfOf(r.Path); !arch && !slices.Contains(folders, path.Dir(r.Path)) {
			folders = append(folders, path.Dir(r.Path))
		}
	}
	op := store.NewOp(kind)
	return op, b.commit(machine, op, sn.withIndex(ws, folders...))
}

// ArchiveNotes moves notes into their shelves' archives as one operation of kind, their index lines along, and
// returns the operation and where each went, by its path before. A note archived already, or whose place in the
// archive is taken, stays as it is.
func (b Brain) ArchiveNotes(machine, kind string, paths []string) (string, map[string]string, error) {
	sn, err := b.Snapshot()
	if err != nil {
		return "", nil, err
	}
	moved := map[string]string{}
	var ws []store.BrainWrite
	var folders []string
	for _, p := range paths {
		f, ok := sn.Files[p]
		if _, arch := ShelfOf(p); !ok || arch || !IsNote(p) {
			continue
		}
		target := path.Dir(p) + "/archive/" + path.Base(p)
		if _, taken := sn.Files[target]; taken {
			continue
		}
		ws = append(ws, store.BrainWrite{Path: target, Content: f.Content}, store.BrainWrite{Path: p, Base: f.Sha})
		moved[p] = target
		if !slices.Contains(folders, path.Dir(p)) {
			folders = append(folders, path.Dir(p))
		}
	}
	if len(ws) == 0 {
		return "", moved, nil
	}
	op := store.NewOp(kind)
	return op, moved, b.commit(machine, op, sn.withIndex(ws, folders...))
}

// SetMap writes a shelf's map of its subjects into its index as an operation of kind, and returns it; "" when the
// index already had that map.
func (b Brain) SetMap(machine, kind, shelf string, topics []shelfindex.Topic, maxBytes int) (string, error) {
	folder, err := Folder(shelf)
	if err != nil {
		return "", err
	}
	sn, err := b.Snapshot()
	if err != nil {
		return "", err
	}
	cur := sn.Files[folder+"/"+Index]
	size := maxBytes
	if size <= 0 {
		size = shelfindex.MaxOf(string(cur.Content))
	}
	lines := shelfindex.MapOf(topics, shelfindex.Clamp(size)/3)
	var entries []shelfindex.Entry
	for _, p := range slices.Sorted(maps.Keys(sn.Files)) {
		if path.Dir(p) != folder || !IsNote(p) {
			continue
		}
		if n, err := note.Parse(sn.Files[p].Content); err == nil {
			entries = append(entries, shelfindex.Entry{File: path.Base(p), Note: n})
		}
	}
	text := shelfindex.Build(shelfindex.WithMap(string(cur.Content), lines), entries, maxBytes)
	if text == string(cur.Content) {
		return "", nil
	}
	op := store.NewOp(kind)
	return op, b.commit(machine, op, []store.BrainWrite{{Path: folder + "/" + Index, Base: cur.Sha, Content: []byte(text)}})
}

// OrderCore writes the core of a shelf's index in the order of score, the highest first and, between notes of the
// same score, as the index had them, as an operation of kind; it returns the operation, "" when the index already had
// that order, and how many notes the core has.
func (b Brain) OrderCore(machine, kind, shelf string, score func(path string) float64, maxBytes int) (string, int, error) {
	folder, err := Folder(shelf)
	if err != nil {
		return "", 0, err
	}
	sn, err := b.Snapshot()
	if err != nil {
		return "", 0, err
	}
	cur, had := sn.Files[folder+"/"+Index]
	if !had {
		return "", 0, nil
	}
	var entries []shelfindex.Entry
	for _, p := range slices.Sorted(maps.Keys(sn.Files)) {
		if path.Dir(p) != folder || !IsNote(p) {
			continue
		}
		if n, err := note.Parse(sn.Files[p].Content); err == nil {
			entries = append(entries, shelfindex.Entry{File: path.Base(p), Note: n})
		}
	}
	core := shelfindex.Core(string(cur.Content), entries)
	scores := make(map[string]float64, len(core))
	for _, e := range core {
		scores[e.File] = score(folder + "/" + e.File)
	}
	slices.SortStableFunc(core, func(x, y shelfindex.Entry) int { return cmp.Compare(scores[y.File], scores[x.File]) })
	text := shelfindex.Build(shelfindex.WithCore(string(cur.Content), core), entries, maxBytes)
	if text == string(cur.Content) {
		return "", len(core), nil
	}
	op := store.NewOp(kind)
	return op, len(core), b.commit(machine, op, []store.BrainWrite{{Path: folder + "/" + Index, Base: cur.Sha, Content: []byte(text)}})
}

// indexAfter brings the index of each shelf a note of ws is on in step with its notes once ws are written, starting
// from the index ws writes, when it writes one.
func (b Brain) indexAfter(ws []store.BrainWrite) ([]store.BrainWrite, error) {
	sn, err := b.Snapshot()
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	for p, f := range sn.Files {
		files[p] = f.Content
	}
	var folders []string
	for _, w := range ws {
		if w.Content == nil {
			delete(files, w.Path)
		} else {
			files[w.Path] = w.Content
		}
		shelf, _ := ShelfOf(w.Path)
		if folder, err := Folder(shelf); err == nil && IsNote(w.Path) && !slices.Contains(folders, folder) {
			folders = append(folders, folder)
		}
	}
	for _, folder := range folders {
		index := folder + "/" + Index
		var entries []shelfindex.Entry
		for _, p := range slices.Sorted(maps.Keys(files)) {
			if path.Dir(p) != folder || !IsNote(p) {
				continue
			}
			if n, err := note.Parse(files[p]); err == nil {
				entries = append(entries, shelfindex.Entry{File: path.Base(p), Note: n})
			}
		}
		text := shelfindex.Build(string(files[index]), entries, 0)
		if text == string(files[index]) {
			continue
		}
		if i := slices.IndexFunc(ws, func(w store.BrainWrite) bool { return w.Path == index }); i >= 0 {
			ws[i].Content = []byte(text)
		} else {
			ws = append(ws, store.BrainWrite{Path: index, Base: sn.Files[index].Sha, Content: []byte(text)})
		}
	}
	return ws, nil
}

// UndoOps reverts several operations as one, a new operation: each file they wrote goes back to the version before
// the first of them, or away when they made it. A change to any of those files after them stops it.
func (b Brain) UndoOps(machine string, ops []string) (string, error) {
	first, last := map[string]store.BrainChange{}, map[string]store.BrainChange{}
	for _, op := range ops {
		vs, err := b.Store.BrainOp(op)
		if err != nil {
			return "", err
		}
		for _, v := range vs {
			if f, ok := first[v.Path]; !ok || v.Seq < f.Seq {
				first[v.Path] = v
			}
			if l, ok := last[v.Path]; !ok || v.Seq > l.Seq {
				last[v.Path] = v
			}
		}
	}
	var ws []store.BrainWrite
	for _, p := range slices.Sorted(maps.Keys(first)) {
		if latest, err := b.Store.BrainLatest(p); err != nil || latest != last[p].Seq {
			return "", refuse(ErrNotLatest, "%s changed since, so nothing was undone. Restore the versions you want from the history.", p)
		}
		prev, ok, err := b.Store.BrainPrevious(first[p])
		if err != nil {
			return "", err
		}
		w := store.BrainWrite{Path: p, Base: last[p].Sha}
		if ok && prev.Sha != "" {
			w.Content = prev.Content
		}
		ws = append(ws, w)
	}
	if len(ws) == 0 {
		return "", nil
	}
	ws, err := b.indexAfter(ws)
	if err != nil {
		return "", err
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
