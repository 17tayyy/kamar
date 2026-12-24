package api

import (
	gocmp "cmp"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/memory/noteuse"
	"github.com/17tayyy/kamar/internal/metrics"
	"github.com/17tayyy/kamar/internal/store"
)

// The lists of the brain's page, by how its notes serve the tasks: those that helped some, by how many; those no task was
// given lately and those given to many that helped none; and those that confused a task or that a reviewer had to repeat.
const (
	byUseful  = "useful"
	byUnused  = "unused"
	byFailing = "failing"
)

var brainLists = []string{byUseful, byUnused, byFailing}

// Why a note is among those not used.
const (
	unusedNotGiven = "not_given"
	unusedIgnored  = "ignored"
)

// brainWhy is why a note is in one of the lists, and nothing out of them.
type brainWhy struct {
	// Helped is how many tasks it helped.
	Helped int `json:"helped,omitempty"`
	// Unused is unusedNotGiven or unusedIgnored, and Read how many times the user's sessions read it all the same.
	Unused string `json:"unused,omitempty"`
	Read   int    `json:"read,omitempty"`
	// Fails is the last time it failed.
	Fails *brainFail `json:"fails,omitempty"`
}

// brainFail is a task a note failed: How is confused or repeated, and Why what the task or its reviewer said. Gone says
// that the task was deleted since.
type brainFail struct {
	How   string    `json:"how"`
	Why   string    `json:"why,omitempty"`
	Task  string    `json:"task"`
	Title string    `json:"title,omitempty"`
	Gone  bool      `json:"gone,omitempty"`
	At    time.Time `json:"at"`
}

// listed are those of some notes that are in a list, in its order, and says why each is.
func (r *brainReads) listed(by string, notes []*keptNote) ([]*keptNote, error) {
	r.why = map[*keptNote]brainWhy{}
	order := func(a, b brainWhy) int { return 0 }
	switch by {
	case byUseful:
		for _, k := range notes {
			if n := r.helped(k); n > 0 {
				r.why[k] = brainWhy{Helped: n}
			}
		}
		order = func(a, b brainWhy) int { return b.Helped - a.Helped }
	case byUnused:
		if err := r.unused(notes); err != nil {
			return nil, err
		}
		order = func(a, b brainWhy) int { return strings.Compare(a.Unused, b.Unused) }
	case byFailing:
		for _, k := range notes {
			if f := r.fails(k); f != nil {
				r.why[k] = brainWhy{Fails: f}
			}
		}
		order = func(a, b brainWhy) int { return b.Fails.At.Compare(a.Fails.At) }
	}
	out := slices.DeleteFunc(slices.Clone(notes), func(k *keptNote) bool { _, in := r.why[k]; return !in })
	slices.SortStableFunc(out, func(a, b *keptNote) int { return order(r.why[a], r.why[b]) })
	return out, nil
}

func (r *brainReads) helped(k *keptNote) int {
	tasks := map[string]bool{}
	for _, m := range r.uses.marks[k.life] {
		if m.Kind == noteuse.Helped {
			tasks[m.Task] = true
		}
	}
	return len(tasks)
}

// unused says why each note that is not used is not, by the rules of get_metrics.
func (r *brainReads) unused(notes []*keptNote) error {
	use, now := r.Config.Get().NoteUse, r.now()
	since := metrics.UnusedSince(now, use.Weeks())
	lately, err := metrics.Lately(r.Store, r.lives, since, now)
	if err != nil {
		return err
	}
	utility, err := noteuse.Load(r.Store, use, now)
	if err != nil {
		return err
	}
	reads, err := r.Store.NoteReads(time.Time{})
	if err != nil {
		return err
	}
	read := map[*memory.Life]int{}
	for _, rd := range reads {
		read[r.lives.At(rd.Path, rd.At)]++
	}
	for _, k := range notes {
		why := brainWhy{Read: read[k.life]}
		switch u := utility[k.path]; {
		case u != nil && u.Ignored(use.Ignored()):
			why.Unused = unusedIgnored
		case metrics.Unused(k.path, k.note, k.life, lately, since):
			why.Unused = unusedNotGiven
		default:
			continue
		}
		r.why[k] = why
	}
	return nil
}

// fails is the last time a note confused a task or its reviewer had to repeat it; nil for never. A task may do both.
func (r *brainReads) fails(k *keptNote) *brainFail {
	var last *brainFail
	for _, m := range r.uses.marks[k.life] {
		if m.Kind != noteuse.Confused && m.Kind != noteuse.Repeated {
			continue
		}
		f := &brainFail{How: m.Kind, Why: m.Why, Task: m.Task, At: m.At}
		if last == nil || gocmp.Or(f.At.Compare(last.At), strings.Compare(f.Task, last.Task)) > 0 {
			last = f
		}
	}
	return last
}

// nameFails says what the tasks of some rows are called.
func (r *brainReads) nameFails(rows []brainRow) error {
	var ids []string
	for _, row := range rows {
		if row.Fails != nil {
			ids = append(ids, row.Fails.Task)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	tasks, err := r.Store.TasksNamed(ids)
	if err != nil {
		return err
	}
	named := map[string]store.Task{}
	for _, t := range tasks {
		named[t.ID] = t
	}
	for _, row := range rows {
		if row.Fails == nil {
			continue
		}
		if t, ok := named[row.Fails.Task]; ok {
			row.Fails.Title = firstLine(t.Text, 120)
		} else {
			row.Fails.Gone = true
		}
	}
	return nil
}
