package metrics

import (
	"cmp"
	"encoding/json"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/memory/note"
	"github.com/17tayyy/kamar/internal/store"
)

// mostReceived is how many of the notes most received a shelf lists.
const mostReceived = 10

// ShelfUse is how the notes of a shelf of the brain served: in the weeks measured, the notes most tasks received and
// how many tasks received any; the notes no task received in the last UnusedWeeks weeks; the findings of the reviewer
// that repeat a note their task had received; and how the notes the user's sessions read had reached them.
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
				Repeated: []Repeat{}, Reads: Reads{Via: map[string]int{}}}
		}
		return use[s]
	}
	for s := range byShelf {
		shelfOf(s)
	}
	unusedSince := b.Now.AddDate(0, 0, -7*max(b.UnusedWeeks, 1))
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
		for _, rp := range repeats(in, r, all, notes, byShelf, b.RepeatScore) {
			s := shelfOf(notes[rp.Path].shelf)
			s.Repeated = append(s.Repeated, rp)
		}
	}
	for p, u := range got {
		s := shelfOf(notes[p].shelf)
		s.Received = append(s.Received, *u)
		s.ReceivedNotes++
	}
	for s, ns := range byShelf {
		for _, bn := range ns {
			if !lately[bn.ref.Path] {
				use[s].Unused = append(use[s].Unused, bn.ref)
			}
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

// repeats are the findings of the reviewer of a task that repeat a note it had received: ranked against the notes of
// that note's shelf, by the finding's file and words, the received note scores at least score, and some of it for
// the words alone, not only for the file.
func repeats(in Input, r factory.Report, received []string, notes map[string]*brainNote, byShelf map[string][]*brainNote, score float64) []Repeat {
	repo := path.Base(in.Repo)
	var out []Repeat
	for _, rd := range r.Rounds {
		if rd.Review == nil {
			continue
		}
		for _, f := range rd.Review.Findings {
			words := strings.TrimSpace(f.Problem + " " + f.Fix)
			if words == "" {
				continue
			}
			var best *Repeat
			for _, shelf := range shelvesOf(received, notes) {
				set := make([]*note.Note, 0, len(byShelf[shelf]))
				where := map[*note.Note]string{}
				for _, bn := range byShelf[shelf] {
					if bn.n != nil {
						set = append(set, bn.n)
						where[bn.n] = bn.ref.Path
					}
				}
				alone := map[string]float64{}
				for _, rk := range memory.RankNotes(words, repo, set) {
					alone[where[rk.Note]] = rk.Score
				}
				for _, rk := range memory.RankNotes(f.File+" "+words, repo, set) {
					p := where[rk.Note]
					if rk.Score < score || alone[p] <= 0 || !slices.Contains(received, p) || (best != nil && best.Score >= rk.Score) {
						continue
					}
					best = &Repeat{NoteRef: notes[p].ref, Task: in.Task.ID, Repo: in.Repo, Round: rd.Number, Severity: f.Severity,
						File: f.File, Problem: firstLine(f.Problem), Score: rk.Score}
				}
			}
			if best != nil {
				out = append(out, *best)
			}
		}
	}
	return out
}

func shelvesOf(paths []string, notes map[string]*brainNote) []string {
	var out []string
	for _, p := range paths {
		if bn := notes[p]; bn != nil && !slices.Contains(out, bn.shelf) {
			out = append(out, bn.shelf)
		}
	}
	slices.Sort(out)
	return out
}
