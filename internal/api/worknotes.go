package api

import (
	"encoding/json"
	pathpkg "path"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/memory/noteuse"
	"github.com/17tayyy/kamar/internal/store"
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
func (s *Server) notesOf(t store.Task, learned json.RawMessage) (*workNotes, error) {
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
	for _, w := range wrote {
		// Once it settled the others, one kamar said nothing of is one it passed over, as it did with those whose name the
		// brain had: it was not kept.
		if len(settled) > 0 && !slices.ContainsFunc(settled, func(l store.LearnedNote) bool { return l.Name == w.Name }) {
			w.Outcome, w.Reason, w.Why = store.NoteDropped, "", ""
		}
		n := learnedNote{Outcome: w.Outcome, Reason: w.Reason}
		if i := slices.IndexFunc(settled, func(l store.LearnedNote) bool { return l.Name == w.Name && l.Path == w.Path }); i >= 0 && inBrain(w.Outcome) {
			life := now.lifeAt(w.Path, settled[i].At)
			n.workNote = now.noteOf(life)
			// The day of a version has no fractions of a second.
			n.Changed = life != nil && life.Born.At.Before(settled[i].At.Truncate(time.Second))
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

func inBrain(outcome string) bool { return outcome == store.NoteKept || outcome == store.NoteAccepted }

// lifeAt is the note a path meant at a moment; nil when the brain never had it. A note is written a moment after its task
// settles it, where another may have been.
func (b *brainNow) lifeAt(p string, at time.Time) *memory.Life {
	life, now := b.lives.At(p, at), b.lives.Now(p)
	if now != nil && life != nil && life.Gone && now.Born.At.Sub(at).Abs() < time.Minute {
		return now
	}
	return life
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
