package memory

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	wongmemory "github.com/17tayyy/wong/memory"
	"github.com/17tayyy/wong/memory/graph"
	"github.com/17tayyy/wong/memory/note"
	"github.com/17tayyy/wong/memory/secrets"

	"github.com/17tayyy/kamar/internal/memory/lead"
	"github.com/17tayyy/kamar/internal/store"
)

// What the user says of a note holds over what any agent writes: they correct it in their own words, which go in front
// of its text at once and an agent then writes into it, or they have it forgotten, and nothing learns it again.

// The kinds of the operations that carry out what the user says of a note.
const (
	OpCorrect = "correct"
	OpRewrite = "rewrite"
	OpForget  = "forget"
	OpRecover = "recover"
	// OpTeach is a note the user taught, and OpTeachInto that what they taught went into the note there was of the same.
	OpTeach     = store.TeachOp
	OpTeachInto = "teach-into"
)

// Why an agent may not write a note, for what the user said of it.
var (
	ErrCorrected = errors.New("the user corrected it")
	ErrForgotten = errors.New("the user had it forgotten")
)

// WholeNote is the largest note, in bytes, an agent is shown whole besides others: it does not rewrite a larger one.
const WholeNote = 12000

const maxSaid = 8000

// Correct puts what the user says in front of a note's description and text, and keeps it for an agent to write the note
// again from it. What they had said of the note before gives way; said again once the note was written from it, it is a new
// correction, as something in the note is still not so. It returns the note's path and the operation.
func (b Brain) Correct(machine, ref, said string, es bool) (string, string, error) {
	said = strings.TrimSpace(strings.ReplaceAll(said, "\r\n", "\n"))
	switch {
	case said == "":
		return "", "", refuse(ErrInvalid, "Say what is not so in the note.")
	case len(said) > maxSaid:
		return "", "", refuse(ErrInvalid, "A correction takes up to %d bytes, and this one has %d.", maxSaid, len(said))
	}
	if found := secrets.Scan([]byte(said)); len(found) > 0 {
		return "", "", refuse(ErrSecret, "The correction was not saved: it holds what looks like a secret, at %s. %s", secrets.List(found), keepSecretsOut)
	}
	sn, err := b.Snapshot()
	if err != nil {
		return "", "", err
	}
	f, n, err := sn.Note(ref)
	if err != nil {
		return "", "", err
	}
	was, err := b.Store.WordsOn(f.Path)
	if err != nil {
		return "", "", err
	}
	now := *n
	if was != nil && was.Kind == store.Corrected {
		n, _ = lead.Without(n, was.Said)
	}
	putInFront(n, said, es)
	if was != nil && was.Said == said && (f.Sha == was.LeadSha || n.Description == now.Description && n.Body == now.Body) {
		// The note already has these words in front, whatever else changed in it since: it only lacks its rewriting.
		return f.Path, was.Op, b.RewriteAgain(f.Path)
	}
	data, err := saved(f.Path, n)
	if err != nil {
		return "", "", err
	}
	op := store.NewOp(OpCorrect)
	ws := sn.reindexed([]store.BrainWrite{{Path: f.Path, Base: f.Sha, Content: data}})
	return f.Path, op, changed(b.Store.SayOfNote(ws, machine, op, store.Words{Path: f.Path, Kind: store.Corrected, Said: said,
		State: store.WordsWaiting, Before: f.Content, Sha: store.Sha(data)}))
}

// putInFront writes what the user says in front of a note's description and text.
func putInFront(n *note.Note, said string, es bool) {
	l := lead.In(es)
	n.Description = l.InDescription(said) + n.Description
	if !strings.HasPrefix(n.Body, "\n") {
		n.Body = "\n" + n.Body
	}
	n.Body = l.InBody(said) + n.Body
}

// saved is the file of a note with what the user says, once it is one the brain may keep.
func saved(p string, n *note.Note) ([]byte, error) {
	data, err := n.Marshal()
	if err != nil {
		return nil, err
	}
	if len(data) > wongmemory.MaxFileSize {
		return nil, refuse(ErrInvalid, "%s would grow past the %d bytes a note may have.", p, wongmemory.MaxFileSize)
	}
	if _, err := note.Parse(data); err != nil {
		return nil, refuse(ErrInvalid, "What you said did not save: %v.", err)
	}
	return data, nil
}

// reindexed adds to ws the indexes of the shelves whose notes they write.
func (sn *Snapshot) reindexed(ws []store.BrainWrite) []store.BrainWrite {
	var folders []string
	for _, w := range ws {
		if _, arch := ShelfOf(w.Path); IsNote(w.Path) && !arch && !slices.Contains(folders, path.Dir(w.Path)) {
			folders = append(folders, path.Dir(w.Path))
		}
	}
	return sn.withIndex(ws, folders...)
}

// changed is the error of writing files that conflicts, when any changed since they were read, or err.
func changed(conflicts []string, err error) error {
	if err == nil && len(conflicts) > 0 {
		return refuse(ErrChanged, "%s changed since it was read, so nothing was saved. Read it again and redo the change.", conflicts[0])
	}
	return err
}

// RewriteAgain has an agent try again to write what the user said into a note it could not rewrite, without waiting for
// its next try when it has one.
func (b Brain) RewriteAgain(ref string) error {
	w, err := b.saidOf(ref, store.Corrected)
	if err != nil {
		return err
	}
	if w.State != store.WordsFailed && (w.State != store.WordsWaiting || w.Next.IsZero()) {
		return nil
	}
	return b.Store.SetRewriting(w.ID, store.WordsWaiting, "", 0, time.Time{})
}

// SaidOf is what the user said of a note that holds now, by its path or its name, one they had forgotten too; nil when
// they said nothing.
func (b Brain) SaidOf(ref string) (*store.Words, error) {
	all, err := b.Store.NoteWords()
	if err != nil {
		return nil, err
	}
	ref = strings.TrimSpace(ref)
	if i := slices.IndexFunc(all, func(w store.Words) bool { return w.Path == ref || w.Path == ref+".md" }); i >= 0 {
		return &all[i], nil
	}
	sn, err := b.Snapshot()
	if err != nil {
		return nil, err
	}
	at, ok := sn.Resolve(ref)
	for i, w := range all {
		if ok && w.Path == at || !ok && w.Kind == store.Forgotten && (strings.TrimSuffix(path.Base(w.Path), ".md") == ref || nameOf(w) == ref) {
			return &all[i], nil
		}
	}
	return nil, nil
}

func nameOf(w store.Words) string {
	if n, err := note.Parse(w.Before); err == nil {
		return n.Name
	}
	return strings.TrimSuffix(path.Base(w.Path), ".md")
}

func (b Brain) saidOf(ref, kind string) (*store.Words, error) {
	w, err := b.SaidOf(ref)
	if err != nil {
		return nil, err
	}
	if w == nil || w.Kind != kind {
		if kind == store.Forgotten {
			return nil, refuse(ErrNoNote, "There is no forgotten note %q.", ref)
		}
		return nil, refuse(ErrNoNote, "The user has not corrected a note %q.", ref)
	}
	return w, nil
}

// UndoCorrection leaves a note as it was before the user corrected it, whether an agent wrote it again since or not. A
// note that changed after that stays as it is.
func (b Brain) UndoCorrection(machine, ref string) (string, error) {
	w, err := b.saidOf(ref, store.Corrected)
	if err != nil {
		return "", err
	}
	if w.Taught() {
		return "", refuse(ErrNoNote, "The user taught the note %q, and has not corrected it: they may forget it.", ref)
	}
	return b.undoCorrection(machine, *w)
}

func (b Brain) undoCorrection(machine string, w store.Words) (string, error) {
	sn, err := b.Snapshot()
	if err != nil {
		return "", err
	}
	f := sn.Files[w.Path]
	if !b.asCorrected(w, f) {
		return "", refuse(ErrNotLatest, "%s changed after it was corrected, so the correction was not undone. Restore the version you want from the history.", w.Path)
	}
	ws := []store.BrainWrite{{Path: w.Path, Base: f.Sha, Content: w.Before}}
	if strings.HasPrefix(w.Op, OpTeachInto+":") {
		// What the user taught is not lost with it: it is again a note of its own, as they taught it.
		vs, err := b.Store.BrainOp(w.Op)
		if err != nil {
			return "", err
		}
		for _, v := range vs {
			if _, taken := sn.Files[v.Path]; taken || v.Sha != "" || !IsNote(v.Path) {
				continue
			}
			if was, ok, err := b.Store.BrainPrevious(v); err != nil {
				return "", err
			} else if ok {
				ws = append(ws, store.BrainWrite{Path: v.Path, Content: was.Content})
			}
		}
	}
	op := store.NewOp("undo")
	return op, b.commit(machine, op, sn.reindexed(ws))
}

// asCorrected says whether a corrected note is as kamar last wrote it from what the user said, but for the day it was
// last found to hold, which says nothing new of it.
func (b Brain) asCorrected(w store.Words, f store.BrainFile) bool {
	if f.Sha == w.Sha || f.Sha == w.LeadSha {
		return true
	}
	undated := func(content []byte) []byte {
		n, err := note.Parse(content)
		if err != nil {
			return nil
		}
		n.Verified = time.Time{}
		data, _ := n.Marshal()
		return data
	}
	now := undated(f.Content)
	is := func(v store.BrainChange) bool { return now != nil && bytes.Equal(undated(v.Content), now) }
	if v, err := b.Store.BrainVersion(w.Seq); err == nil && v.Sha == w.Sha && is(v) {
		return true
	}
	// Its rewriting undone, it is again as the correction left it.
	vs, _ := b.Store.BrainOp(w.Op)
	return slices.ContainsFunc(vs, func(v store.BrainChange) bool { return v.Sha == w.LeadSha && is(v) })
}

// Rewritten is a note as an agent wrote it again from what the user said: all it may change of it.
type Rewritten struct {
	Description string   `json:"description"`
	Body        string   `json:"body"`
	Kind        string   `json:"kind"`
	Tags        []string `json:"tags"`
}

// RewriteCorrected writes what an agent made of a note the user corrected over its version base, once it is a valid note
// with no secret and no link to a note that does not exist. All but its description, text, kind and tags stays.
func (b Brain) RewriteCorrected(machine string, w store.Words, base string, r Rewritten) error {
	sn, err := b.Snapshot()
	if err != nil {
		return err
	}
	f, n, err := sn.Note(w.Path)
	switch {
	case err != nil:
		return err
	case f.Sha != base:
		return refuse(ErrChanged, "%s changed while it was written again.", w.Path)
	}
	before, _ := lead.Without(n, w.Said)
	n.Description = strings.Join(strings.Fields(r.Description), " ")
	if n.Description == "" || strings.TrimSpace(r.Body) == "" {
		return refuse(ErrInvalid, "The note was left without a description or a text.")
	}
	n.Body = "\n" + strings.TrimSpace(r.Body) + "\n"
	if _, still := lead.Without(n, w.Said); still {
		return refuse(ErrInvalid, "The note still has what the user said in front of its text.")
	}
	had := n.Kind
	if n.Kind, err = note.ParseKind(strings.TrimSpace(r.Kind)); err != nil {
		return refuse(ErrInvalid, "%v.", err)
	}
	// An agent takes from no task what the user taught, nor gives every task what kamar knows of them.
	starts, theirs := startsTasks(w.Path, n.Kind), strings.HasPrefix(w.Path, "me/")
	if b.wasTaught(w) && !starts || theirs && starts && !startsTasks(w.Path, had) {
		n.Kind = had
	}
	n.Tags = normalTags(r.Tags)
	if err := sn.guard(Checks{Links: true}, n, w.Path, before); err != nil {
		return err
	}
	data, err := n.Marshal()
	if err != nil {
		return err
	}
	if _, err := Valid(data); err != nil {
		return refuse(ErrInvalid, "%v", err)
	}
	sha := store.Sha(data)
	if sha == w.BeforeSha && !b.repeated(w) || len(data) > wongmemory.MaxFileSize {
		return refuse(ErrInvalid, "The note was left as it was before the correction, or too large.")
	}
	if !b.asCorrected(w, f) {
		// Somebody changed it before the agent got to it: undoing the correction would lose that without a word.
		sha = ""
	}
	return changed(b.Store.Rewritten(w.ID, sha, sn.reindexed([]store.BrainWrite{{Path: w.Path, Base: base, Content: data}}),
		machine, store.NewOp(OpRewrite)))
}

// repeated says whether the user only said again what the note had been written from: an agent may then find nothing else
// to change in it, and what they had said holds as it did.
func (b Brain) repeated(w store.Words) bool {
	was, err := b.Store.WordsBefore(w)
	return err == nil && was != nil && was.Kind == store.Corrected && was.Said == w.Said && was.State == store.WordsDone
}

// Forget removes a note as the user asks, with the links other notes have to it, and keeps it for Recover and for
// Forgotten to say that what is on its subject is not learned again. It returns the note's path and the operation.
func (b Brain) Forget(machine, ref string) (string, string, error) {
	sn, err := b.Snapshot()
	if err != nil {
		return "", "", err
	}
	p, ok := sn.Resolve(ref)
	if !ok {
		return "", "", refuse(ErrNoNote, "There is no note %q in the brain.", ref)
	}
	f := sn.Files[p]
	ws := []store.BrainWrite{{Path: p, Base: f.Sha}}
	var links []store.Relinked
	for _, w := range sn.unlinking(p) {
		ws = append(ws, w)
		links = append(links, store.Relinked{Path: w.Path, Before: string(sn.Files[w.Path].Content), Sha: store.Sha(w.Content)})
	}
	op := store.NewOp(OpForget)
	return p, op, changed(b.Store.SayOfNote(sn.reindexed(ws), machine, op, store.Words{Path: p, Kind: store.Forgotten, Before: f.Content, Links: links}))
}

// unlinking are the writes that leave the other notes without what ties them to the one at p.
func (sn *Snapshot) unlinking(p string) []store.BrainWrite {
	var ws []store.BrainWrite
	for _, q := range slices.Sorted(maps.Keys(sn.Files)) {
		o := sn.Files[q]
		if q == p || !IsNote(q) {
			continue
		}
		if text := sn.unlinked(o.Content, p); string(text) != string(o.Content) {
			ws = append(ws, store.BrainWrite{Path: q, Base: o.Sha, Content: text})
		}
	}
	return ws
}

// unlinked is a note without what ties it to the note at p: its links to it are left as plain text, and it neither
// supersedes nor cites it.
func (sn *Snapshot) unlinked(content []byte, p string) []byte {
	reaches := func(name string) bool {
		at, ok := sn.Resolve(name)
		return ok && at == p
	}
	text := note.OutsideCode(string(content), func(text string) string {
		return note.WikiLinkRE.ReplaceAllStringFunc(text, func(m string) string {
			at := note.WikiLinkRE.FindStringSubmatch(m)
			if !reaches(at[1]) {
				return m
			}
			if at[2] != "" {
				return at[2]
			}
			return strings.TrimSpace(at[1])
		})
	})
	n, err := note.Parse([]byte(text))
	if err != nil {
		return content
	}
	cites := func(s string) bool { name, ok := strings.CutPrefix(s, "note:"); return ok && reaches(name) }
	if !slices.ContainsFunc(n.Supersedes, reaches) && !slices.ContainsFunc(n.Sources, cites) {
		return []byte(text)
	}
	n.Supersedes, n.Sources = slices.DeleteFunc(n.Supersedes, reaches), slices.DeleteFunc(n.Sources, cites)
	data, err := n.Marshal()
	if err != nil {
		return content
	}
	return data
}

// Recover brings back a note the user had forgotten, with the links to it in the notes that did not change since, and
// what is on its subject may be learned again.
func (b Brain) Recover(machine, ref string) (string, string, error) {
	w, err := b.saidOf(ref, store.Forgotten)
	if err != nil {
		return "", "", err
	}
	op, err := b.recover(machine, *w)
	return w.Path, op, err
}

func (b Brain) recover(machine string, w store.Words) (string, error) {
	sn, err := b.Snapshot()
	if err != nil {
		return "", err
	}
	ws := []store.BrainWrite{{Path: w.Path, Content: w.Before}}
	for _, l := range w.Links {
		if sn.Files[l.Path].Sha == l.Sha {
			ws = append(ws, store.BrainWrite{Path: l.Path, Base: l.Sha, Content: []byte(l.Before)})
		}
	}
	op := store.NewOp(OpRecover)
	return op, b.commit(machine, op, sn.reindexed(ws))
}

// saidBy is what the user said with an operation, when it still holds and can be undone.
func (b Brain) saidBy(op string) *store.Words {
	kind, _, _ := strings.Cut(op, ":")
	if kind != OpCorrect && kind != OpForget && kind != OpTeachInto {
		return nil
	}
	all, err := b.Store.NoteWords()
	if err != nil {
		return nil
	}
	if i := slices.IndexFunc(all, func(w store.Words) bool { return w.Op == op }); i >= 0 {
		return &all[i]
	}
	return nil
}

// Forgotten is the path of the note the user had forgotten that n, to be written at p, would bring back: one it takes the
// place of, one of its name or one on its subject, on its shelf or between a project's and the user's own; empty when
// there is none.
func (b Brain) Forgotten(p string, n *note.Note) string {
	if gone := b.Taken()(p, n); gone != "" {
		return gone
	}
	shelf, _ := ShelfOf(p)
	if w := b.OnSubject(b.forgottenFor(shelf), p, n); w != nil {
		return w.Path
	}
	return ""
}

// OnSubject is the first of what the user said that is of a note n, to be written at p, has the name of or is on the
// subject of, as the note was when they said it or anything they had said of it before; nil when there is none.
func (b Brain) OnSubject(said []store.Words, p string, n *note.Note) *store.Words {
	shelf, _ := ShelfOf(p)
	folder, err := wongmemory.Folder(shelf)
	if err != nil {
		return nil
	}
	bare := *n
	bare.Supersedes = nil
	about := func(w store.Words) bool {
		if path.Base(w.Origin) == path.Base(p) {
			return true
		}
		was, err := note.Parse(w.Before)
		if err != nil {
			return false
		}
		g := graph.New([]graph.Note{{Path: folder + "/" + path.Base(w.Origin), Note: was}})
		return len(Similar(g, graph.Note{Path: folder + "/" + path.Base(p), Note: &bare})) > 0
	}
	for _, w := range said {
		// What the note said before they corrected it is what they denied, though they had it forgotten, or corrected it
		// again, once it no longer said so.
		for was := &w; was != nil; {
			if about(*was) {
				return &w
			}
			if was, err = b.Store.WordsBefore(*was); err != nil {
				break
			}
		}
	}
	return nil
}

// forgotten are the notes the user had forgotten, with where they had been.
func (b Brain) forgotten() ([]store.Words, Trail) {
	all, err := b.Store.NoteWords()
	all = slices.DeleteFunc(all, func(w store.Words) bool { return w.Kind != store.Forgotten })
	if err != nil || len(all) == 0 {
		return nil, Trail{}
	}
	sn, err := b.Snapshot()
	if err != nil {
		sn = &Snapshot{}
	}
	return all, b.Trail(sn)
}

// forgottenFor are the notes the user had forgotten that no note of a shelf may bring back.
func (b Brain) forgottenFor(shelf string) []store.Words {
	all, trail := b.forgotten()
	return slices.DeleteFunc(all, func(w store.Words) bool { return !trail.Near(w, shelf) })
}

// TakesIn is the path of the note the user had forgotten that one on shelf superseding the notes with these names would
// bring back inside it, as a merge does; empty when there is none.
func (b Brain) TakesIn(shelf string, supersedes []string) string {
	if len(supersedes) == 0 {
		return ""
	}
	all, trail := b.forgotten()
	return trail.superseded(all, shelf, supersedes)
}

// Taken gives the path of the note the user had forgotten that a note n written at p would bring back inside it, or none.
// The names the note at p supersedes already do not count: it did so before, whatever changes in it now. It reads the
// brain first, for many notes or where it cannot be read.
func (b Brain) Taken() func(p string, n *note.Note) string {
	all, trail := b.forgotten()
	return func(p string, n *note.Note) string {
		if len(all) == 0 || len(n.Supersedes) == 0 {
			return ""
		}
		var had []string
		if was, err := note.Parse(trail.sn.Files[p].Content); err == nil {
			had = was.Supersedes
		}
		shelf, _ := ShelfOf(p)
		return trail.superseded(all, shelf, slices.DeleteFunc(slices.Clone(n.Supersedes), func(name string) bool { return slices.Contains(had, name) }))
	}
}

// MayWrite refuses a note an agent would write at p when it brings back one the user had forgotten: a new note, one
// written again that was not on that subject before, or one that takes the forgotten one in.
func (b Brain) MayWrite(p string, content []byte) error {
	n, err := note.Parse(content)
	if err != nil {
		return nil
	}
	gone := b.Forgotten(p, n)
	if gone == "" {
		return nil
	}
	shelf, _ := ShelfOf(p)
	if f, err := b.Store.BrainFile(p); err == nil && b.Taken()(p, n) == "" {
		if was, err := note.Parse(f.Content); err == nil && (b.TakesIn(shelf, was.Supersedes) != "" || b.Forgotten(p, was) != "") {
			return nil
		}
	}
	return refuse(ErrForgotten, "The user had the note %s forgotten, and this is on its subject.", gone)
}

// SaidText is what the user said of a note as an agent reads it beside the note.
func SaidText(w store.Words) string {
	if w.Taught() {
		return fmt.Sprintf("The user taught this note themselves on %s, in these words, which hold over anything the note or anyone else says:\n%s",
			w.At.Format("2006-01-02"), lead.Quote(w.Said))
	}
	return fmt.Sprintf("The user corrected this note on %s, in these words, which hold over anything the note or anyone else says:\n%s",
		w.At.Format("2006-01-02"), lead.Quote(w.Said))
}
