package memory

import (
	"path"
	"slices"
	"strings"

	"github.com/17tayyy/wong/memory/note"

	"github.com/17tayyy/kamar/internal/store"
)

const changedSince = "The note changed meanwhile, so nothing was undone."

// Holding is the note a version is of, wherever it is now, and the place of the version among its own.
func (l *Lives) Holding(seq int64) (*Life, int) {
	for _, life := range l.All {
		if i := slices.IndexFunc(life.Versions, func(v LifeVersion) bool { return v.Seq == seq }); i >= 0 {
			return life, i
		}
	}
	return nil, 0
}

// alone says whether the last change of a note is undone by itself, and not with all its operation wrote: what a computer
// pushed goes file by file, and kamar writes several notes at once, which have nothing to do with each other.
func alone(vs []store.BrainChange, last LifeVersion) bool {
	kind, _, grouped := strings.Cut(last.Op, ":")
	if !grouped {
		return true
	}
	switch kind {
	case OpCorrect, OpForget, OpRecover, OpTeach, OpTeachInto, "rename":
		return false
	}
	return slices.ContainsFunc(vs, func(v store.BrainChange) bool { return IsNote(v.Path) && v.Path != last.Path && v.Path != last.From })
}

// Before is what a note said before a version of it, nil when the version made it.
func (b Brain) Before(v LifeVersion) ([]byte, error) {
	from := v.Path
	if v.From != "" {
		from = v.From
	}
	at := store.BrainChange{Path: from, Seq: v.Seq}
	for {
		prev, ok, err := b.Store.BrainPrevious(at)
		if err != nil || !ok {
			return nil, err
		}
		if prev.Sha != "" {
			return prev.Content, nil
		}
		if v.From == "" {
			return nil, nil
		}
		// Its going from there is half of the move.
		at = prev
	}
}

// heldAt is the correction that held at a version of a note, w or one w came after, or 0.
func (b Brain) heldAt(life *Life, v store.BrainChange, w store.Words) (int64, error) {
	for {
		if v.Seq >= w.SaidSeq {
			return w.ID, nil
		}
		// Undone and back since, it held from when it was said but for what undoing it, or going back over it, left.
		said, err := b.Store.WordsSaid(w)
		if err != nil {
			return 0, err
		}
		over := strings.HasPrefix(v.Op, "restore:") && !slices.ContainsFunc(life.Versions, func(o LifeVersion) bool {
			return o.Sha == v.Sha && o.Seq >= said && o.Seq < v.Seq
		})
		if v.Seq >= said && v.Sha != w.BeforeSha && !over {
			return w.ID, nil
		}
		prev, err := b.Store.WordsBefore(w)
		if err != nil || prev == nil || prev.Kind != store.Corrected {
			return 0, err
		}
		if v.Sha == w.BeforeSha {
			return prev.ID, nil
		}
		w = *prev
	}
}

// free refuses to take a note back to where a version of it came from when another one is there now.
func (b Brain) free(v LifeVersion) error {
	if v.From == "" {
		return nil
	}
	if _, err := b.Store.BrainFile(v.From); err == nil {
		return refuse(ErrTaken, "There is already a note at %s. Rename one of them first.", v.From)
	}
	return nil
}

// reverts are the writes that undo the last change of a note by itself, refused once something changed since. One that gave
// the note another name goes back with the links of the notes that followed it there, and with nothing else of theirs.
func (b Brain) reverts(vs []store.BrainChange, last LifeVersion) ([]store.BrainWrite, error) {
	if seq, err := b.Store.BrainLatest(last.Path); err != nil {
		return nil, err
	} else if seq != last.Seq {
		return nil, refuse(ErrNotLatest, changedSince)
	}
	was, err := b.Before(last)
	if err != nil {
		return nil, err
	}
	ws := []store.BrainWrite{{Path: last.Path, Base: last.Sha, Content: was}}
	if last.From != "" {
		if err := b.free(last); err != nil {
			return nil, err
		}
		ws = []store.BrainWrite{{Path: last.From, Content: was}, {Path: last.Path, Base: last.Sha}}
	}
	if i := slices.IndexFunc(vs, func(v store.BrainChange) bool { return v.Seq == last.Seq }); i < 0 || !renamed(last, was, vs[i].Content) {
		return ws, nil
	}
	for _, v := range vs {
		if !IsNote(v.Path) || v.Path == last.Path || v.Path == last.From || v.Sha == "" {
			continue
		}
		prev, ok, err := b.Store.BrainPrevious(v)
		if err != nil {
			return nil, err
		}
		if !ok || prev.Sha == "" || unnamed(prev.Content) != unnamed(v.Content) {
			continue
		}
		if seq, err := b.Store.BrainLatest(v.Path); err != nil {
			return nil, err
		} else if seq != v.Seq {
			return nil, refuse(ErrNotLatest, "The note at %s, which links to this one, changed since, so nothing was undone.", v.Path)
		}
		ws = append(ws, store.BrainWrite{Path: v.Path, Base: v.Sha, Content: prev.Content})
	}
	return ws, nil
}

// renamed says whether a version gave its note another name, or the name of another file.
func renamed(v LifeVersion, was, is []byte) bool {
	if v.From != "" && path.Base(v.From) != path.Base(v.Path) {
		return true
	}
	before, err := note.Parse(was)
	if err != nil {
		return false
	}
	after, err := note.Parse(is)
	return err == nil && before.Name != after.Name
}

// unnamed is a note without the names its links say.
func unnamed(content []byte) string {
	return note.OutsideCode(string(content), func(s string) string { return note.WikiLinkRE.ReplaceAllString(s, "[[|$2]]") })
}

// Undoes says whether the last change of a note can be undone: nothing changed since what it wrote.
func (b Brain) Undoes(life *Life) bool {
	last := life.Versions[len(life.Versions)-1]
	vs, err := b.Changes(last.Seq)
	if err != nil || len(vs) == 0 {
		return false
	}
	if !alone(vs, last) {
		return b.Latest(vs)
	}
	_, err = b.reverts(vs, last)
	return err == nil
}

// UndoLast undoes the last change of a note, which is the version seq, and not what the same operation did to others that
// have nothing to do with it.
func (b Brain) UndoLast(life *Life, seq int64, machine string) (string, error) {
	last := life.Versions[len(life.Versions)-1]
	if last.Seq != seq {
		return "", refuse(ErrNotLatest, changedSince)
	}
	vs, err := b.Changes(seq)
	if err != nil {
		return "", err
	}
	if !alone(vs, last) {
		if err := b.free(last); err != nil {
			return "", err
		}
		return b.Undo(seq, machine)
	}
	ws, err := b.reverts(vs, last)
	if err != nil {
		return "", err
	}
	sn, err := b.Snapshot()
	if err != nil {
		return "", err
	}
	op := store.NewOp("undo")
	return op, b.commit(machine, op, sn.reindexed(ws))
}

// GoBack has a note say again what it said in a version of it, unless it changed since base. It stays on its shelf, or in
// its archive, and takes the name it had with the links to it. What the user said of it after that version no longer
// holds: going back is the last they say.
func (b Brain) GoBack(life *Life, seq int64, base, machine string) (string, error) {
	if life.Gone {
		return "", refuse(ErrNoNote, "The note at %s is no longer in the brain: bring it back first.", life.Path)
	}
	v, err := b.Store.BrainVersion(seq)
	if err != nil {
		return "", err
	}
	if v.Sha == "" {
		return "", refuse(ErrInvalid, "That change removed the note: there is nothing of it to go back to.")
	}
	sn, err := b.Snapshot()
	if err != nil {
		return "", err
	}
	f := sn.Files[life.Path]
	if f.Sha != base {
		return "", refuse(ErrChanged, changedSince)
	}
	content, name := v.Content, ""
	n, nerr := note.Parse(v.Content)
	now, err := note.Parse(f.Content)
	if nerr == nil && err == nil {
		if n.Scope != now.Scope {
			n.Scope = now.Scope
			if content, err = n.Marshal(); err != nil {
				return "", err
			}
		}
		if n.Name != now.Name && path.Base(v.Path) != path.Base(f.Path) {
			name = n.Name
		}
	}
	w, err := b.Store.WordsOn(f.Path)
	if err != nil {
		return "", err
	}
	if w != nil && w.Kind == store.Corrected {
		if held, err := b.heldAt(life, v, *w); err != nil {
			return "", err
		} else if held != w.ID {
			b.over, b.again = w, held
		}
	}
	if name != "" {
		_, op, err := b.RewriteRenamed(machine, "restore", Rewrite{Path: f.Path, Base: f.Sha, Content: content}, name)
		return op, err
	}
	op := store.NewOp("restore")
	return op, b.commit(machine, op, sn.reindexed([]store.BrainWrite{{Path: f.Path, Base: f.Sha, Content: content}}))
}
