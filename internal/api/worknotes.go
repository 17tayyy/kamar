package api

import (
	"context"
	"encoding/json"
	pathpkg "path"
	"slices"
	"strings"
	"time"

	wongmemory "github.com/17tayyy/wong/memory"

	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/memory/noteuse"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
)

// workNotes are the notes of the brain in a task: Knew, those its agent was given, the ones that helped it first and then
// the ones that confused it, and Learned, what came of those it wrote. They go apart from what get_task says of the task,
// which agents read.
type workNotes struct {
	Knew []workNote `json:"knew,omitempty"`
	// SoFar says that the task goes on: those it is given on the files it touches are known only once it ends.
	SoFar   bool          `json:"so_far,omitempty"`
	Learned []learnedNote `json:"learned,omitempty"`
}

// workNote is a note as it is now. Path is empty for one that is no longer in the brain.
type workNote struct {
	Path  string `json:"path,omitempty"`
	Title string `json:"title"`
	Kind  string `json:"kind,omitempty"`
	// Said is helped or confused, when the agent said so, and Why.
	Said string `json:"said,omitempty"`
	Why  string `json:"why,omitempty"`
}

// learnedNote is a note a task wrote: Outcome is one of store's, or approved or proposed before kamar settles it.
type learnedNote struct {
	workNote
	Outcome string `json:"outcome"`
	Reason  string `json:"reason,omitempty"`
	// Changed says that it changed a note the brain had, and ForUser that it waits for the user.
	Changed bool `json:"changed,omitempty"`
	ForUser bool `json:"for_user,omitempty"`
}

// notesOf are the notes of a task; nil for one with none. learned are what get_task says it learned.
func (s *Server) notesOf(ctx context.Context, t store.Task, learned json.RawMessage) (*workNotes, error) {
	received, served, err := s.Store.GivenNotes(t.ID)
	if err != nil {
		return nil, err
	}
	var given struct {
		Block []string `json:"block"`
		Files []string `json:"files"`
	}
	var said []noteuse.Served
	if received != "" {
		_ = json.Unmarshal([]byte(received), &given)
	}
	if served != "" {
		_ = json.Unmarshal([]byte(served), &said)
	}
	var wrote []struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Shelf       string `json:"shelf"`
		Outcome     string `json:"outcome"`
		Reason      string `json:"reason"`
		Why         string `json:"why"`
		Path        string `json:"path"`
	}
	if len(learned) > 0 {
		if err := json.Unmarshal(learned, &wrote); err != nil {
			return nil, err
		}
	}
	paths := slices.Concat(given.Block, given.Files)
	if len(paths)+len(wrote) == 0 {
		return nil, nil
	}
	now, err := s.brainNow()
	if err != nil {
		return nil, err
	}
	out := &workNotes{}
	at := t.Finished
	if slices.Contains([]store.State{store.Queued, store.Running, store.Waiting}, t.State) || at.IsZero() {
		out.SoFar, at = true, s.now()
	}
	seen := map[string]bool{}
	for _, p := range paths {
		n := now.noteOf(now.lifeAt(p, at))
		if n.Title == "" {
			n.Title = strings.TrimSuffix(pathpkg.Base(p), ".md")
		}
		key := n.Path
		if key == "" {
			key = p
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		if i := slices.IndexFunc(said, func(v noteuse.Served) bool { return v.Path == p }); i >= 0 && said[i].Verdict != noteuse.Unused {
			n.Said, n.Why = said[i].Verdict, said[i].Why
		}
		out.Knew = append(out.Knew, n)
	}
	order := []string{noteuse.Helped, noteuse.Confused, ""}
	slices.SortStableFunc(out.Knew, func(a, b workNote) int { return slices.Index(order, a.Said) - slices.Index(order, b.Said) })

	settled, err := s.Store.LearnedOf(t.ID)
	if err != nil {
		return nil, err
	}
	// kamar settles the notes of a task a moment after it ends. One it still says nothing of by then is of before it wrote
	// that down.
	late := !out.SoFar && s.now().Sub(t.Finished) > time.Minute
	for _, w := range wrote {
		var was *store.LearnedNote
		switch {
		case late && (w.Outcome == "proposed" || w.Outcome == "approved"):
			was, err = s.cameOf(ctx, t, now, w.Shelf, w.Name)
		case w.Outcome == store.NoteWaiting:
			// Another task that proposed the same note may have taken it to its own proposal, decided by now.
			waits := store.LearnedNote{Name: w.Name, Shelf: w.Shelf}
			if i := slices.IndexFunc(settled, func(l store.LearnedNote) bool { return l.Name == w.Name && l.Path == w.Path }); i >= 0 {
				waits = settled[i]
			}
			if was, err = strange.ProposedNote(s.Store, t.ID, waits, []string{waits.Shelf}); was != nil && was.Outcome == store.NoteWaiting {
				was = nil
			}
		}
		if err != nil {
			return nil, err
		}
		if was != nil {
			w.Outcome, w.Reason, w.Why, w.Path = was.Outcome, was.Reason, was.Why, was.Path
			settled = append(settled, *was)
		}
		n := learnedNote{Outcome: w.Outcome, Reason: w.Reason}
		if i := slices.IndexFunc(settled, func(l store.LearnedNote) bool { return l.Name == w.Name && l.Path == w.Path }); i >= 0 && inBrain(w.Outcome) {
			at := settled[i].At
			n.workNote = now.noteOf(now.wroteAt(w.Path, at))
			// The day of a version has no fractions of a second.
			n.Changed = now.had(w.Path, at.Truncate(time.Second).Add(-1))
		}
		if n.Title == "" {
			n.Title = strings.Join(strings.Fields(w.Description), " ")
		}
		if n.Title == "" {
			n.Title = w.Name
		}
		n.Why = w.Why
		n.ForUser = w.Outcome == store.NoteWaiting && !s.Config.Get().ReviewsNotes()
		out.Learned = append(out.Learned, n)
	}
	return out, nil
}

// cameOf is what came of a note a task wrote before kamar wrote that down: what its proposals say, or else what the brain
// does. With neither, it was not kept.
func (s *Server) cameOf(ctx context.Context, t store.Task, now *brainNow, shelf, name string) (*store.LearnedNote, error) {
	was := &store.LearnedNote{Name: name, Outcome: store.NoteDropped, At: t.Finished}
	stem, err := memory.Stem(strings.TrimSpace(name))
	if err != nil {
		return was, nil
	}
	shelves := []string{shelf}
	if shelf == "" && s.Strange != nil {
		shelves = append(s.Strange.ShelvesFor(ctx, t), "me")
	}
	// kamar did not propose a new note of a name the brain had: what others proposed of that one after is not of this task.
	had := slices.ContainsFunc(shelves, func(shelf string) bool { return now.hadNamed(shelf, stem, t.Finished) })
	open := shelves
	if had {
		open = nil
	}
	said, err := strange.ProposedNote(s.Store, t.ID, store.LearnedNote{Name: stem, Shelf: shelf}, open)
	switch {
	case err != nil:
		return nil, err
	case said != nil && (had || said.Reason != store.Replaced):
		said.Name = name
		return said, nil
	case had:
		was.Reason = "ya-en-cerebro"
		return was, nil
	}
	for _, shelf := range shelves {
		if v := now.cameTo(shelf, stem, t.Finished); v != nil {
			was.Outcome, was.Path, was.At = store.NoteAccepted, v.Path, v.At
			return was, nil
		}
	}
	if said != nil {
		was.Reason, was.Why = said.Reason, said.Why
	}
	return was, nil
}

func inBrain(outcome string) bool { return outcome == store.NoteKept || outcome == store.NoteAccepted }

// hadNamed says whether a shelf of the brain had a note of that name at a moment.
func (b *brainNow) hadNamed(shelf, name string, at time.Time) bool {
	folder, err := wongmemory.Folder(shelf)
	return err == nil && b.had(folder+"/"+name+".md", at)
}

// had says whether the brain had a note at a path at a moment.
func (b *brainNow) had(p string, at time.Time) bool {
	life := b.lives.At(p, at)
	if life == nil {
		return false
	}
	var last *memory.LifeVersion
	for i, v := range life.Versions {
		if !v.At.After(at) {
			last = &life.Versions[i]
		}
	}
	return last != nil && last.Path == p && last.Did != memory.DidDelete
}

// cameTo is the first version a shelf of the brain had of a note of that name after a moment; nil for none.
func (b *brainNow) cameTo(shelf, name string, after time.Time) *memory.LifeVersion {
	folder, err := wongmemory.Folder(shelf)
	if err != nil {
		return nil
	}
	var first *memory.LifeVersion
	for _, life := range b.lives.All {
		for i, v := range life.Versions {
			if v.Path == folder+"/"+name+".md" && v.Did != memory.DidDelete && v.At.After(after) && (first == nil || v.Seq < first.Seq) {
				first = &life.Versions[i]
			}
		}
	}
	return first
}

// lifeAt is the note a path meant at a moment; nil when the brain never had it. A note is written a moment after its task
// settles it, where another may have been.
func (b *brainNow) lifeAt(p string, at time.Time) *memory.Life {
	life, now := b.lives.At(p, at), b.lives.Now(p)
	if now != nil && life != nil && life.Gone && now.Born.At.Sub(at).Abs() < time.Minute {
		return now
	}
	return life
}

// wroteAt is the note a task wrote at a path, settled from a moment on: when the brain had none there by then, for the one
// before was deleted, archived or renamed, the next it had.
func (b *brainNow) wroteAt(p string, at time.Time) *memory.Life {
	if !b.had(p, at) {
		for _, next := range b.lives.All {
			if next.Born.Path == p && next.Born.At.After(at) {
				return next
			}
		}
	}
	return b.lifeAt(p, at)
}

// noteOf is a note as it is now, wherever that is: with no path when it is gone.
func (b *brainNow) noteOf(life *memory.Life) workNote {
	if life == nil {
		return workNote{}
	}
	if k := b.notes[life.Path]; k != nil && !life.Gone {
		return workNote{Path: k.path, Title: k.title, Kind: k.kind}
	}
	return workNote{Title: life.Title}
}
