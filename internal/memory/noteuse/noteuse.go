// Package noteuse is what kamar's tasks and the user's sessions did with each note of the brain, and the utility it
// makes of that: how often a note was given, read, helped, went unused, confused or was repeated by a reviewer's
// finding, the older the less.
package noteuse

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/wong/memory/note"
	"github.com/17tayyy/wong/memory/search"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
)

// The marks a task leaves on a note it was given: Shown when it was, the verdict its agent gave when it ended
// (Helped, Unused or Confused), and Repeated when a finding of its reviewer said again what the note says.
const (
	Shown    = "shown"
	Helped   = "helped"
	Unused   = "unused"
	Confused = "confused"
	Repeated = "repeated"
)

// Verdicts are what a task's agent may say of a note it was given.
var Verdicts = []string{Helped, Unused, Confused}

// Served is what a task's agent said of a note it was given, by path in the brain, and why.
type Served struct {
	Path    string `json:"path"`
	Verdict string `json:"verdict"`
	Why     string `json:"why,omitempty"`
}

// Utility is what tasks and sessions did with a note, each mark weighing half every half-life: how many tasks were
// given it, how many sessions read it, how many tasks it helped, went unused in, confused, or whose reviewer repeated
// it; Score sums it up, from -1 to 1, and Why is what the latest task it confused said.
type Utility struct {
	Shown    float64 `json:"shown"`
	Read     float64 `json:"read"`
	Helped   float64 `json:"helped"`
	Unused   float64 `json:"unused"`
	Confused float64 `json:"confused"`
	Repeated float64 `json:"repeated"`
	Score    float64 `json:"score"`
	Why      string  `json:"confused_why,omitempty"`
	Task     string  `json:"confused_task,omitempty"`
}

// score is how a note serves, from -1 to 1: what helped counts for it, a confusion twice against it, a read and a
// repetition by a reviewer, which say it holds and has to do with the work, a little for it, and going unused a
// little against it. Two marks' worth of nothing keep a note with few marks near 0.
func (u Utility) score() float64 {
	pos := u.Helped + u.Read/4 + u.Repeated/2
	neg := 2*u.Confused + u.Unused/4
	return (pos - neg) / (pos + neg + 2)
}

// Confuses says whether a task said the note confused it lately: a confusion weighs half or more, so within a
// half-life.
func (u Utility) Confuses() bool { return u.Confused >= 0.5 }

// Ignored says whether the note was given at least after times and nobody used it: no session read it, no task said
// it helped or confused it and no reviewer repeated it.
func (u Utility) Ignored(after int) bool {
	return u.Shown >= float64(after)-0.5 && u.Read+u.Helped+u.Confused+u.Repeated < 0.5
}

// Of is the utility of every note with marks or reads, by path in the brain, as of now: each mark or read weighs
// half every halfLife weeks before now.
func Of(marks []store.NoteMark, reads []store.NoteRead, now time.Time, halfLife int) map[string]*Utility {
	out := map[string]*Utility{}
	life := float64(max(halfLife, 1)) * 7 * 24
	weigh := func(at time.Time) float64 {
		return math.Pow(0.5, max(now.Sub(at).Hours(), 0)/life)
	}
	of := func(p string) *Utility {
		if out[p] == nil {
			out[p] = &Utility{}
		}
		return out[p]
	}
	confusedAt := map[string]time.Time{}
	for _, m := range marks {
		u, w := of(m.Path), weigh(m.At)
		switch m.Kind {
		case Shown:
			u.Shown += w
		case Helped:
			u.Helped += w
		case Unused:
			u.Unused += w
		case Confused:
			u.Confused += w
			if !m.At.Before(confusedAt[m.Path]) {
				confusedAt[m.Path], u.Why, u.Task = m.At, m.Why, m.Task
			}
		case Repeated:
			u.Repeated += w
		}
	}
	for _, r := range reads {
		of(r.Path).Read += weigh(r.At)
	}
	for _, u := range out {
		u.Score = u.score()
	}
	return out
}

// Since is how far back the marks that still weigh go: after ten half-lives a mark weighs less than a thousandth.
func Since(now time.Time, halfLife int) time.Time {
	return now.AddDate(0, 0, -70*max(halfLife, 1))
}

// Load is the utility of the notes of the brain kept in st, as of now, once the tasks that ended since it last looked
// left their marks.
// What Load gives again is shared: read it, never change it.
func Load(st *store.Store, use config.NoteUse, now time.Time) (map[string]*Utility, error) {
	if err := Refresh(st, use.Score()); err != nil {
		return nil, err
	}
	version, err := st.NoteUseVersion()
	if err != nil {
		return nil, err
	}
	// The marks weigh less by the hour: what was made in the same hour, of the same marks and reads, serves again.
	key := fmt.Sprintf("%s|%d|%s", version, use.HalfLife(), now.UTC().Truncate(time.Hour).Format(time.RFC3339))
	loadedMu.Lock()
	if c, ok := loaded[st]; ok && c.key == key {
		loadedMu.Unlock()
		return c.of, nil
	}
	loadedMu.Unlock()
	of, err := load(st, use, now)
	if err != nil {
		return nil, err
	}
	loadedMu.Lock()
	loaded[st] = loadedUtility{key: key, of: of}
	loadedMu.Unlock()
	return of, nil
}

// loaded is the latest utility Load made for each store, and of which marks and reads.
var (
	loadedMu sync.Mutex
	loaded   = map[*store.Store]loadedUtility{}
)

type loadedUtility struct {
	key string
	of  map[string]*Utility
}

func load(st *store.Store, use config.NoteUse, now time.Time) (map[string]*Utility, error) {
	since := Since(now, use.HalfLife())
	marks, err := st.NoteMarks(since)
	if err != nil {
		return nil, err
	}
	reads, err := st.NoteReads(since)
	if err != nil {
		return nil, err
	}
	return Of(marks, reads, now, use.HalfLife()), nil
}

// Utilities is what a computer keeps of the utilities, for its own search and check.
func Utilities(of map[string]*Utility, use config.NoteUse) search.Utilities {
	out := search.Utilities{Weight: use.Weight(), Notes: map[string]float64{}, Confused: map[string]string{}}
	for p, u := range of {
		if u.Score != 0 {
			out.Notes[p] = math.Round(u.Score*1000) / 1000
		}
		if u.Confuses() {
			out.Confused[p] = u.Why
		}
	}
	return out
}

// markedFlag keeps up to when the tasks that ended left their marks, and which ended at that second, as seen names them.
const markedFlag = "note_marks_upto"

var refreshing sync.Mutex

// Refresh has every task that ended since it last did leave its marks, in place of those it left before, a finding
// of its reviewer repeating a note it was given from score on.
func Refresh(st *store.Store, score float64) error {
	refreshing.Lock()
	defer refreshing.Unlock()
	flag, _, err := st.Flag(markedFlag)
	if err != nil {
		return err
	}
	stamp, ids, _ := strings.Cut(flag, " ")
	since, _ := time.Parse(time.RFC3339, stamp)
	done := strings.Split(ids, ",")
	tasks, err := st.FinishedSince(since)
	if err != nil {
		return err
	}
	tasks = slices.DeleteFunc(tasks, func(t store.Task) bool { return t.Finished.Equal(since) && slices.Contains(done, seen(t)) })
	var brain *Brain
	left := false
	for _, listed := range tasks {
		t, err := st.Get(listed.ID)
		if errors.Is(err, store.ErrNotFound) || err == nil && !t.Finished.Equal(listed.Finished) {
			// It is gone, or went on: it leaves its marks when it ends again.
			continue
		} else if err != nil {
			return err
		}
		left = true
		if brain == nil && strings.Contains(string(t.Report), `"Received"`) {
			files, err := st.BrainFiles()
			if err != nil {
				return err
			}
			brain = NewBrain(files)
		}
		if err := st.SetNoteMarks(t.ID, Marks(t, brain, score)); err != nil {
			return err
		}
		if !t.Finished.Equal(since) {
			since, done = t.Finished, nil
		}
		done = append(done, seen(listed))
	}
	if !left {
		return nil
	}
	return st.SetFlag(markedFlag, since.UTC().Format(time.RFC3339)+" "+strings.Join(done, ","))
}

// seen names a task of a list as it ended, for a task that ends again within the same second to leave its marks again:
// its outline tells its reports apart, and naming it reads none.
func seen(t store.Task) string {
	h := fnv.New32a()
	h.Write(t.Outline)
	return fmt.Sprintf("%s:%08x", t.ID, h.Sum32())
}

// report is what Marks reads of a task's report, as the factory writes it.
type report struct {
	Received *struct {
		Block []string `json:"block"`
		Files []string `json:"files"`
	}
	Served []Served
	Rounds []struct {
		Review *struct {
			Findings []Finding `json:"findings"`
		}
	}
}

// Finding is what Marks reads of a finding of a task's reviewer: where, how grave, what and what would fix it, and the
// note it said the finding repeats, by name or path, when it said one.
type Finding struct {
	File     string `json:"file"`
	Severity string `json:"severity"`
	Problem  string `json:"problem"`
	Fix      string `json:"fix"`
	Note     string `json:"note"`
	// Unconfirmed is why a second reading showed the finding wrong, when one did: it repeats no note.
	Unconfirmed string `json:"unconfirmed"`
}

// Marks are the marks a task leaves on the notes it was given, as of when it ended: each was shown, what its agent
// said of each, and the notes its reviewer's findings repeated, each once: those the reviewer named, and for a
// finding that named none, the note brain finds it repeats from score on.
func Marks(t store.Task, brain *Brain, score float64) []store.NoteMark {
	r, received := reportOf(t)
	at := endOf(t)
	var out []store.NoteMark
	for _, p := range received {
		out = append(out, store.NoteMark{Task: t.ID, At: at, Path: p, Kind: Shown})
	}
	said := map[string]bool{}
	for _, s := range r.Served {
		if !slices.Contains(received, s.Path) || !slices.Contains(Verdicts, s.Verdict) || said[s.Path] {
			continue
		}
		said[s.Path] = true
		out = append(out, store.NoteMark{Task: t.ID, At: at, Path: s.Path, Kind: s.Verdict, Why: clip(s.Why)})
	}
	repo := path.Base(t.Source)
	return append(out, repeated(t, r, func(f Finding) string {
		p := Named(f.Note, received, brain)
		if p == "" && f.Note == "" && brain != nil {
			p, _ = brain.Repeats(f, repo, received, score)
		}
		return p
	})...)
}

// Warned are the notes a task was given that warned of a mistake its reviewer found, each once: those the reviewer
// named. One that only shares words with a finding may be on the same subject, or written later from that finding. A
// minor finding on a decision is no mistake: it is how the reviewer says that the task asks to change the decision.
func Warned(t store.Task, brain *Brain) []store.NoteMark {
	r, received := reportOf(t)
	return repeated(t, r, func(f Finding) string {
		p := Named(f.Note, received, brain)
		if n := brain.notes[p]; n == nil || n.Kind == note.Decision && f.Severity == "minor" {
			return ""
		}
		return p
	})
}

// reportOf is what a task's report says of the notes it was given, and their paths, each once; none for a report that
// keeps no notes.
func reportOf(t store.Task) (report, []string) {
	var r report
	if len(t.Report) == 0 || json.Unmarshal(t.Report, &r) != nil || r.Received == nil {
		return report{}, nil
	}
	received := slices.Concat(r.Received.Block, r.Received.Files)
	slices.Sort(received)
	return r, slices.Compact(received)
}

// endOf is when a task ended, or when it was made while it has not.
func endOf(t store.Task) time.Time {
	if t.Finished.IsZero() {
		return t.Created
	}
	return t.Finished
}

// repeated are the marks of the notes the findings of a task's reviewer repeat, each once, as repeats says of each
// finding that a second reading did not show wrong.
func repeated(t store.Task, r report, repeats func(Finding) string) []store.NoteMark {
	var out []store.NoteMark
	for _, rd := range r.Rounds {
		if rd.Review == nil {
			continue
		}
		for _, f := range rd.Review.Findings {
			if f.Unconfirmed != "" {
				continue
			}
			p := repeats(f)
			if p == "" || slices.ContainsFunc(out, func(m store.NoteMark) bool { return m.Path == p }) {
				continue
			}
			out = append(out, store.NoteMark{Task: t.ID, At: endOf(t), Path: p, Kind: Repeated, Why: clip(firstLine(f.Problem))})
		}
	}
	return out
}

// Named is the note of received a reviewer named, by its path, its file's name or its own; empty for none.
func Named(ref string, received []string, brain *Brain) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	for _, p := range received {
		if p == ref || strings.TrimSuffix(path.Base(p), ".md") == strings.TrimSuffix(path.Base(ref), ".md") {
			return p
		}
		if brain != nil && brain.notes[p] != nil && strings.EqualFold(brain.notes[p].Name, ref) {
			return p
		}
	}
	return ""
}

// Brain is the notes of the brain a finding is compared with, by path, and the paths of each shelf.
type Brain struct {
	notes   map[string]*note.Note
	byShelf map[string][]string
}

// NewBrain reads the notes of the brain's files, those archived left out.
func NewBrain(files []store.BrainFile) *Brain {
	b := &Brain{notes: map[string]*note.Note{}, byShelf: map[string][]string{}}
	for _, f := range files {
		shelf, archived := shelfOf(f.Path)
		if shelf == "" || archived || !strings.HasSuffix(f.Path, ".md") || path.Base(f.Path) == "MEMORY.md" {
			continue
		}
		n, err := note.Parse(f.Content)
		if err != nil {
			continue
		}
		b.notes[f.Path] = n
		b.byShelf[shelf] = append(b.byShelf[shelf], f.Path)
	}
	return b
}

// The shelf repeat_score was measured on, and the share of a shelf's other notes that hold a word of one of its notes.
const (
	measuredShelf = 170
	sharedWord    = 0.05
)

// onMeasured is what a score for the words of a finding on a shelf of n notes is multiplied by to be on the scale of the
// shelf repeat_score was measured on. BM25 counts a word by how rare it is, and in a small shelf none is: a finding that
// says a note again scores 30 in a shelf of two and 114 in one of 170. A larger shelf hardly moves it, and stays as it is.
func onMeasured(n int) float64 {
	rarity := func(n float64) float64 { return math.Log((n + 1) / (1.5 + sharedWord*(n-1))) }
	return rarity(measuredShelf) / rarity(float64(min(max(n, 1), measuredShelf)))
}

// A piece of a text that may name a file or a folder, as the search reads them, and a file's name in it.
var (
	pathPiece = regexp.MustCompile(`[\p{L}\p{N}_.\-/*~]+`)
	fileName  = regexp.MustCompile(`[^.]\.[A-Za-z][A-Za-z0-9]{0,5}[.\-]*$`)
)

// withoutPaths is text without the files and folders it names.
func withoutPaths(text string) string {
	return pathPiece.ReplaceAllStringFunc(text, func(piece string) string {
		if strings.Contains(piece, "/") || fileName.MatchString(piece) {
			return " "
		}
		return piece
	})
}

// Repeats is the note of received a finding repeats, with its score: ranked against the notes of its shelf, by the
// finding's file and words, on the scale of the shelf score was measured on, it scores at least score, and some of it
// for the words alone, not only for the files it names. The best such note, or none.
func (b *Brain) Repeats(f Finding, repo string, received []string, score float64) (string, float64) {
	text := f.Problem + " " + f.Fix
	words := strings.TrimSpace(withoutPaths(text))
	if words == "" {
		return "", 0
	}
	var shelves []string
	for _, p := range received {
		if s, _ := shelfOf(p); b.notes[p] != nil && !slices.Contains(shelves, s) {
			shelves = append(shelves, s)
		}
	}
	slices.Sort(shelves)
	best, bestScore := "", 0.0
	for _, shelf := range shelves {
		paths := b.byShelf[shelf]
		set := make([]*note.Note, len(paths))
		for i, p := range paths {
			set[i] = b.notes[p]
		}
		ix := search.Notes(set)
		alone := ix.Scores(search.Query{Text: words, Repo: repo})
		with := ix.Scores(search.Query{Text: f.File + " " + text, Repo: repo})
		scale := onMeasured(len(paths))
		for i, p := range paths {
			// Only the words' part grows: what the files add is mostly points that no shelf changes.
			sc := alone[i]*scale + with[i] - alone[i]
			if sc < score || alone[i] <= 0 || !slices.Contains(received, p) || sc <= bestScore {
				continue
			}
			best, bestScore = p, sc
		}
	}
	return best, bestScore
}

func shelfOf(p string) (shelf string, archived bool) {
	parts := strings.Split(p, "/")
	switch {
	case len(parts) >= 2 && parts[0] == "me":
		return "me", len(parts) == 3 && parts[1] == "archive"
	case len(parts) >= 3 && parts[0] == "projects":
		return parts[1], len(parts) == 4 && parts[2] == "archive"
	}
	return "", false
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func clip(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 300 {
		return string(r[:300]) + "…"
	}
	return s
}

// Ranked are the notes of of in order, by a key and then by path.
func Ranked(of map[string]*Utility, key func(*Utility) float64) []string {
	var out []string
	for p := range of {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b string) int { return cmp.Or(cmp.Compare(key(of[b]), key(of[a])), strings.Compare(a, b)) })
	return out
}
