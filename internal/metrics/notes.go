package metrics

import (
	"cmp"
	"encoding/json"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/wong/memory/note"
	"github.com/17tayyy/wong/memory/noteuse"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/memory/notemarks"
	"github.com/17tayyy/kamar/internal/store"
)

// mostReceived is how many of the notes most received a shelf lists.
const mostReceived = 10

// ShelfUse is how the notes of a shelf of the brain served: in the weeks measured, the notes most tasks received and
// how many tasks received any; the notes no task received in the last UnusedWeeks weeks, as Unused says; the findings of
// the reviewer that repeat a note their task had received; and how the notes the user's sessions read had reached them.
type ShelfUse struct {
	Shelf string `json:"shelf"`
	// Notes are the notes on it a task can receive: on me, the preferences; on a project's shelf, all.
	Notes int `json:"notes"`
	// Tasks are the tasks measured that received any of its notes, and ReceivedNotes how many of its notes they did.
	Tasks         int       `json:"tasks"`
	ReceivedNotes int       `json:"received_notes"`
	Received      []NoteUse `json:"received"`
	UnusedWeeks   int       `json:"unused_weeks"`
	Unused        []NoteRef `json:"unused"`
	Repeated      []Repeat  `json:"repeated"`
	Reads         Reads     `json:"reads"`
	// Serving are the notes whose utility is best, Confusing those a task said confused it lately, and Ignored those
	// given to IgnoredAfter tasks or more that nobody used, by their utility.
	Serving      []NoteUtility `json:"serving"`
	Confusing    []NoteUtility `json:"confusing"`
	IgnoredAfter int           `json:"ignored_after"`
	Ignored      []NoteUtility `json:"ignored"`
}

// NoteUtility is a note and its utility.
type NoteUtility struct {
	NoteRef
	noteuse.Utility
}

// NoteRef is a note of the brain, by path and name.
type NoteRef struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// NoteUse is a note and how many tasks received it: in all, in the block their prompt began with, and from the hook
// on files.
type NoteUse struct {
	NoteRef
	Tasks int `json:"tasks"`
	Block int `json:"block"`
	Files int `json:"files"`
}

// Repeat is a finding of the reviewer that repeats what a note its task had received says: a sign the note does not
// do, and a rule that blocks may.
type Repeat struct {
	NoteRef
	Task     string  `json:"task"`
	Repo     string  `json:"repo"`
	Round    int     `json:"round"`
	Severity string  `json:"severity"`
	File     string  `json:"file,omitempty"`
	Problem  string  `json:"problem"`
	Score    float64 `json:"score"`
	// Named says the reviewer named the note itself, rather than kamar finding it by Score.
	Named bool `json:"named,omitempty"`
}

// Reads are the notes of a shelf the user's sessions read, in all and by how each had reached the session (prompt,
// file, search, index or other), and how many the hook of the user's messages had given before.
type Reads struct {
	Total    int            `json:"total"`
	Via      map[string]int `json:"via"`
	Prompted int            `json:"prompted"`
}

// BrainIn is what BrainUse measures the tasks against: the brain as it is, the notes the sessions read since Since,
// the start of the weeks measured, and how it judges. Shelves, when set, are the only shelves it measures.
type BrainIn struct {
	Files       []store.BrainFile
	Reads       []store.NoteRead
	Shelves     []string
	Since, Now  time.Time
	UnusedWeeks int
	RepeatScore float64
	// Lives are the notes of the brain through their versions, and Lately those Lately says: without them, a note counts as
	// unused or ignored however new it is.
	Lives  *memory.Lives
	Lately map[*memory.Life]bool
	// Utility is each note's utility and Marks what the tasks left on it, both by the path where it is now, and
	// IgnoredAfter how many tasks a note is given to, helping none, to count as ignored.
	Utility      map[string]*noteuse.Utility
	Marks        map[string][]store.NoteMark
	IgnoredAfter int
}

// Lately are the notes given to a task that goes on now or that ended since a moment, wherever they are by now, once the
// tasks that ended left their marks.
func Lately(st *store.Store, lives *memory.Lives, since, now time.Time) (map[*memory.Life]bool, error) {
	marks, err := st.NoteMarks(since)
	if err != nil {
		return nil, err
	}
	given, err := st.NotesInHand()
	if err != nil {
		return nil, err
	}
	out := map[*memory.Life]bool{}
	for _, m := range marks {
		if m.Kind == noteuse.Shown {
			out[lives.At(m.Path, m.At)] = true
		}
	}
	for _, paths := range given {
		for _, p := range paths {
			out[lives.At(p, now)] = true
		}
	}
	delete(out, nil)
	return out, nil
}

// UnusedSince is the moment from which no task was given a note for it to count as unused, that many weeks before now.
func UnusedSince(now time.Time, weeks int) time.Time { return now.AddDate(0, 0, -7*max(weeks, 1)) }

// Givable says whether the tasks can have been given a note for long enough to tell if it serves them: it is not only
// for the user's sessions, and it was there before since.
func Givable(p string, n *note.Note, life *memory.Life, since time.Time) bool {
	if n != nil && memory.SessionsOnly(p, n) {
		return false
	}
	if shelf, _ := memory.ShelfOf(p); shelf == "me" && (n == nil || n.Kind != note.Preference) {
		return false
	}
	return life == nil || life.Born.At.Before(since)
}

// Unused says whether a note counts as unused: no task was given it lately, though it is Givable.
func Unused(p string, n *note.Note, life *memory.Life, lately map[*memory.Life]bool, since time.Time) bool {
	return Givable(p, n, life, since) && !lately[life]
}

// Ignored says whether a Givable note counts as ignored, by the marks the tasks left on it wherever it was: after of them
// or more were given it and it helped none. That one of them failed for it, or that the user's sessions read it, does not
// change that.
func Ignored(marks []store.NoteMark, after int) bool {
	given := map[string]bool{}
	for _, m := range marks {
		switch m.Kind {
		case noteuse.Shown:
			given[m.Task] = true
		case noteuse.Helped:
			return false
		}
	}
	return len(given) >= max(after, 1)
}

type brainNote struct {
	ref   NoteRef
	shelf string
	n     *note.Note
}

// BrainUse measures how the notes of each shelf served the tasks of ins, those created since b.Since and those since
// b.UnusedWeeks weeks for the unused, but those of the backlog, and the sessions that read them.
func BrainUse(ins []Input, b BrainIn) []ShelfUse {
	notes := map[string]*brainNote{}
	byShelf := map[string][]*brainNote{}
	for _, f := range b.Files {
		shelf, archived := memory.ShelfOf(f.Path)
		if archived || !memory.IsNote(f.Path) || (b.Shelves != nil && !slices.Contains(b.Shelves, shelf)) {
			continue
		}
		bn := &brainNote{ref: NoteRef{Path: f.Path, Name: strings.TrimSuffix(path.Base(f.Path), ".md")}, shelf: shelf}
		if n, err := note.Parse(f.Content); err == nil {
			bn.n = n
			if n.Name != "" {
				bn.ref.Name = n.Name
			}
		}
		if shelf == "me" && (bn.n == nil || bn.n.Kind != note.Preference) {
			continue
		}
		notes[f.Path] = bn
		byShelf[shelf] = append(byShelf[shelf], bn)
	}
	use := map[string]*ShelfUse{}
	shelfOf := func(s string) *ShelfUse {
		if use[s] == nil {
			use[s] = &ShelfUse{Shelf: s, Notes: len(byShelf[s]), UnusedWeeks: b.UnusedWeeks, Received: []NoteUse{}, Unused: []NoteRef{},
				Repeated: []Repeat{}, Reads: Reads{Via: map[string]int{}}, Serving: []NoteUtility{}, Confusing: []NoteUtility{},
				IgnoredAfter: b.IgnoredAfter, Ignored: []NoteUtility{}}
		}
		return use[s]
	}
	for s := range byShelf {
		shelfOf(s)
	}
	unusedSince := UnusedSince(b.Now, b.UnusedWeeks)
	brain := notemarks.NewBrain(b.Files)
	got := map[string]*NoteUse{}
	lately := map[string]bool{}
	for _, in := range ins {
		t := in.Task
		if t.State == store.Backlog {
			continue
		}
		var r factory.Report
		if len(t.Report) > 0 {
			_ = json.Unmarshal(t.Report, &r)
		}
		if r.Received == nil {
			continue
		}
		all := r.Received.All()
		if !t.Created.Before(unusedSince) {
			for _, p := range all {
				lately[p] = true
			}
		}
		if t.Created.Before(b.Since) {
			continue
		}
		shelves := map[string]bool{}
		for _, p := range all {
			bn := notes[p]
			if bn == nil {
				continue
			}
			shelves[bn.shelf] = true
			u := got[p]
			if u == nil {
				u = &NoteUse{NoteRef: bn.ref}
				got[p] = u
			}
			u.Tasks++
			if slices.Contains(r.Received.Block, p) {
				u.Block++
			}
			if slices.Contains(r.Received.Files, p) {
				u.Files++
			}
		}
		for s := range shelves {
			shelfOf(s).Tasks++
		}
		for _, rp := range repeats(in, r, all, notes, brain, b.RepeatScore) {
			s := shelfOf(notes[rp.Path].shelf)
			s.Repeated = append(s.Repeated, rp)
		}
	}
	for p, u := range got {
		s := shelfOf(notes[p].shelf)
		s.Received = append(s.Received, *u)
		s.ReceivedNotes++
	}
	lifeOf := func(bn *brainNote) *memory.Life {
		if b.Lives == nil {
			return nil
		}
		return b.Lives.Now(bn.ref.Path)
	}
	for s, ns := range byShelf {
		for _, bn := range ns {
			if !lately[bn.ref.Path] && Unused(bn.ref.Path, bn.n, lifeOf(bn), b.Lately, unusedSince) {
				use[s].Unused = append(use[s].Unused, bn.ref)
			}
		}
	}
	for p, u := range b.Utility {
		bn := notes[p]
		if bn == nil {
			continue
		}
		s, nu := shelfOf(bn.shelf), NoteUtility{NoteRef: bn.ref, Utility: *u}
		if u.Confuses() {
			s.Confusing = append(s.Confusing, nu)
		}
		switch {
		case Givable(p, bn.n, lifeOf(bn), unusedSince) && Ignored(b.Marks[p], b.IgnoredAfter):
			s.Ignored = append(s.Ignored, nu)
		case !u.Confuses() && u.Score > 0:
			s.Serving = append(s.Serving, nu)
		}
	}
	for _, rd := range b.Reads {
		if rd.At.Before(b.Since) {
			continue
		}
		shelf, _ := memory.ShelfOf(rd.Path)
		if shelf == "" || (b.Shelves != nil && !slices.Contains(b.Shelves, shelf)) {
			continue
		}
		s := shelfOf(shelf)
		s.Reads.Total++
		s.Reads.Via[rd.Via]++
		if rd.Prompted {
			s.Reads.Prompted++
		}
	}
	out := make([]ShelfUse, 0, len(use))
	for _, s := range use {
		slices.SortFunc(s.Received, func(a, b NoteUse) int { return cmp.Or(b.Tasks-a.Tasks, strings.Compare(a.Path, b.Path)) })
		if len(s.Received) > mostReceived {
			s.Received = s.Received[:mostReceived]
		}
		slices.SortFunc(s.Unused, func(a, b NoteRef) int { return strings.Compare(a.Path, b.Path) })
		slices.SortFunc(s.Repeated, func(a, b Repeat) int { return cmp.Or(strings.Compare(a.Task, b.Task), a.Round-b.Round) })
		byScore := func(a, b NoteUtility) int {
			return cmp.Or(cmp.Compare(b.Score, a.Score), strings.Compare(a.Path, b.Path))
		}
		slices.SortFunc(s.Serving, byScore)
		s.Serving = s.Serving[:min(len(s.Serving), mostReceived)]
		slices.SortFunc(s.Confusing, func(a, b NoteUtility) int {
			return cmp.Or(cmp.Compare(b.Confused, a.Confused), strings.Compare(a.Path, b.Path))
		})
		slices.SortFunc(s.Ignored, func(a, b NoteUtility) int {
			return cmp.Or(cmp.Compare(b.Shown, a.Shown), strings.Compare(a.Path, b.Path))
		})
		s.Ignored = s.Ignored[:min(len(s.Ignored), mostReceived)]
		out = append(out, *s)
	}
	slices.SortFunc(out, func(a, b ShelfUse) int {
		if (a.Shelf == "me") != (b.Shelf == "me") {
			if a.Shelf == "me" {
				return 1
			}
			return -1
		}
		return strings.Compare(a.Shelf, b.Shelf)
	})
	return out
}

// repeats are the findings of the reviewer of a task that repeat a note it had received: the note the reviewer named,
// or, when it named none, the one brain finds the finding repeats from score on.
func repeats(in Input, r factory.Report, received []string, notes map[string]*brainNote, brain *notemarks.Brain, score float64) []Repeat {
	repo := path.Base(in.Repo)
	var out []Repeat
	for _, rd := range r.Rounds {
		if rd.Review == nil {
			continue
		}
		for _, f := range rd.Review.Open() {
			nf := notemarks.Finding{File: f.File, Problem: f.Problem, Fix: f.Fix, Note: f.Note}
			p, sc, named := notemarks.Named(nf.Note, received, brain), 0.0, true
			if p == "" && nf.Note == "" {
				p, sc = brain.Repeats(nf, repo, received, score)
				named = false
			}
			if p == "" || notes[p] == nil {
				continue
			}
			out = append(out, Repeat{NoteRef: notes[p].ref, Task: in.Task.ID, Repo: in.Repo, Round: rd.Number, Severity: f.Severity,
				File: f.File, Problem: firstLine(f.Problem), Score: sc, Named: named})
		}
	}
	return out
}
