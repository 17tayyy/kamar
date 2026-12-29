package api

import (
	gocmp "cmp"
	"errors"
	"fmt"
	"net/http"
	pathpkg "path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/17tayyy/wong/memory/note"

	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
)

// viewChanges is the view of the page that has what changed in the place of the notes.
const viewChanges = "changes"

// What happened to a note, as the list of what changed tells it. The last three are of several notes at once: what the
// librarian did in a night, the first upload of a computer, and an undoing of what was done to several.
const (
	pastLearned    = "learned"
	pastNoted      = "noted"
	pastTaught     = "taught"
	pastCorrected  = "corrected"
	pastForgotten  = "forgotten"
	pastRecovered  = "recovered"
	pastChanged    = "changed"
	pastRestored   = "restored"
	pastArchived   = "archived"
	pastUnarchived = "unarchived"
	pastMoved      = "moved"
	pastRenamed    = "renamed"
	pastDeleted    = "deleted"
	pastUndone     = "undone"
	pastNight      = "night"
	pastUpload     = "upload"
	pastUndoneAll  = "undone_all"
)

// Who did it, besides byUser and byKamar: the reviewer of the notes, a task, or a session on a computer.
const (
	byReviewer = "reviewer"
	byTask     = "task"
	bySession  = "session"
)

type pastDay struct {
	Day  string    `json:"day"`
	Rows []pastRow `json:"rows"`
}

// pastNote is a note that changed: Path is what it opens by, and Seq the change.
type pastNote struct {
	brainPlace
	Seq   int64  `json:"seq,omitempty"`
	Path  string `json:"path,omitempty"`
	Title string `json:"title,omitempty"`
	Kind  string `json:"kind,omitempty"`
	Gone  bool   `json:"gone,omitempty"`
}

// pastRow is a line of what changed: a note, or, with Count, several at once.
type pastRow struct {
	pastNote
	Key  string    `json:"key"`
	What string    `json:"what"`
	At   time.Time `json:"at"`
	Day  string    `json:"day"`
	By   string    `json:"by,omitempty"`
	// Machine is the computer of the session, or the one that uploaded its notes.
	Machine string `json:"machine,omitempty"`
	Task    string `json:"task,omitempty"`
	TaskIs  string `json:"task_title,omitempty"`
	// Into is the note that has now what an archived one said.
	Into *pastNote `json:"into,omitempty"`
	// Count is how many notes it is of. Notes are those, but for an upload and for a night the history still has whole, by
	// its key there as History, of the day HistoryDay.
	Count      int        `json:"count,omitempty"`
	Notes      []pastNote `json:"notes,omitempty"`
	History    string     `json:"history,omitempty"`
	HistoryDay string     `json:"history_day,omitempty"`

	life *memory.Life
	last int64
}

func (p pastRow) spot() pastSpot { return pastSpot{p.At.Unix(), p.last} }

// pastSpot is the place of a line, the latest first: the lines after one are the same whatever comes before.
type pastSpot struct{ at, seq int64 }

func (a pastSpot) compare(b pastSpot) int {
	return gocmp.Or(gocmp.Compare(b.at, a.at), gocmp.Compare(b.seq, a.seq))
}

// oneChange is a version of a note, by its place among them.
type oneChange struct {
	life *memory.Life
	i    int
}

func (c oneChange) v() memory.LifeVersion { return c.life.Versions[c.i] }

// past fills the page with what changed in the notes, by day, the latest first.
func (r *brainReads) past(v *brainView, a brainAsk) error {
	v.Past = []pastDay{}
	rows, err := r.pastRows(a)
	if err != nil {
		return err
	}
	for _, p := range rows {
		if p.Count == 0 {
			v.Changes++
		}
	}
	if a.After != "" {
		at, seq, ok := strings.Cut(a.After, ".")
		var spot pastSpot
		var err1, err2 error
		spot.at, err1 = strconv.ParseInt(at, 10, 64)
		spot.seq, err2 = strconv.ParseInt(seq, 10, 64)
		if !ok || err1 != nil || err2 != nil {
			return fmt.Errorf("%w: no changes after %q", errBrain, a.After)
		}
		rows = slices.DeleteFunc(rows, func(p pastRow) bool { return p.spot().compare(spot) <= 0 })
	}
	if len(rows) > a.Limit {
		last := rows[a.Limit-1].spot()
		rows, v.Next = rows[:a.Limit], fmt.Sprintf("%d.%d", last.at, last.seq)
	}
	if err := r.name(rows); err != nil {
		return err
	}
	for _, p := range rows {
		if n := len(v.Past); n == 0 || v.Past[n-1].Day != p.Day {
			v.Past = append(v.Past, pastDay{Day: p.Day})
		}
		d := &v.Past[len(v.Past)-1]
		d.Rows = append(d.Rows, p)
	}
	return nil
}

// pastRows are all the lines of what was asked for.
func (r *brainReads) pastRows(a brainAsk) ([]pastRow, error) {
	learned, err := r.learnedIn()
	if err != nil {
		return nil, err
	}
	ofRun := strange.LibrarianOps(r.Store)
	runs := map[time.Time]bool{}
	for _, run := range strange.LibrarianRuns(r.Store, time.Time{}) {
		runs[run.At] = true
	}
	ops := map[string][]oneChange{}
	var rows []pastRow
	several, in := map[string]*pastRow{}, map[string]map[*memory.Life]int{}
	// add puts a note in the line of several with a key.
	add := func(key, what string, c oneChange) *pastRow {
		p := several[key]
		if p == nil {
			p = &pastRow{Key: key, What: what}
			several[key], in[key] = p, map[*memory.Life]int{}
		}
		v := c.v()
		if v.Seq > p.last {
			p.At, p.last = v.At, v.Seq
		}
		if i, had := in[key][c.life]; !had {
			in[key][c.life] = len(p.Notes)
			p.Notes = append(p.Notes, r.pastNote(c, a.Project))
		} else if p.Notes[i].Seq < v.Seq {
			p.Notes[i].Seq = v.Seq
		}
		p.Count = len(p.Notes)
		return p
	}
	uploads := map[string][]oneChange{}
	for _, life := range r.lives.All {
		if !r.asked(life, a) {
			continue
		}
		for i, v := range life.Versions {
			c := oneChange{life, i}
			at, night := ofRun[v.Op]
			switch {
			case i == 0 && life.Arrived():
				uploads[v.Machine] = append(uploads[v.Machine], c)
			case v.Did == memory.DidRelink:
			case night || strange.OfLibrarian(v.Op):
				if at.IsZero() {
					at = v.At
				}
				day := r.day(at)
				p := add("night:"+day, pastNight, c)
				if runs[at] {
					if key := "brain:" + at.UTC().Format(time.RFC3339Nano); key > p.History {
						p.History, p.HistoryDay = key, day
					}
				}
			case grouped(v.Op):
				ops[v.Op] = append(ops[v.Op], c)
			default:
				rows = append(rows, r.pastRow(c, learned, a.Project))
			}
		}
	}
	for op, cs := range ops {
		cs = r.mainOf(op, cs)
		if kind, _, _ := strings.Cut(op, ":"); kind == "undo" && len(cs) > 1 {
			for _, c := range cs {
				add(op, pastUndoneAll, c).By = byUser
			}
			continue
		}
		for _, c := range cs {
			rows = append(rows, r.pastRow(c, learned, a.Project))
		}
	}
	for machine, cs := range uploads {
		slices.SortFunc(cs, func(a, b oneChange) int { return gocmp.Compare(a.v().Seq, b.v().Seq) })
		key := ""
		for i, c := range cs {
			// A computer that comes with many at once another day uploads again.
			if i == 0 || c.v().At.Sub(cs[i-1].v().At) > time.Hour {
				key = fmt.Sprintf("upload:%d", c.v().Seq)
			}
			add(key, pastUpload, c).Machine = machine
		}
	}
	for _, p := range several {
		if p.What == pastUpload || p.History != "" {
			p.Notes = nil
		}
		slices.SortFunc(p.Notes, func(a, b pastNote) int { return gocmp.Compare(b.Seq, a.Seq) })
		p.Day = r.day(p.At)
		rows = append(rows, *p)
	}
	slices.SortFunc(rows, func(a, b pastRow) int {
		return gocmp.Or(a.spot().compare(b.spot()), strings.Compare(a.Key, b.Key))
	})
	return rows, nil
}

// asked says whether a note, one that is gone too, is among those of a project, a card and a type.
func (r *brainReads) asked(life *memory.Life, a brainAsk) bool {
	shelf, _ := memory.ShelfOf(life.Path)
	k := r.notes[life.Path]
	if life.Gone || k == nil {
		if !life.Gone {
			// One that stays on a computer is not of the page.
			return false
		}
		k = &keptNote{shelf: shelf, kind: r.goneKinds[life.Versions[len(life.Versions)-1].Seq]}
	}
	return len(r.pick(brainAsk{Project: a.Project, Card: a.Card, Kinds: a.Kinds}, []*keptNote{k})) > 0
}

// mainOf are the changes of an operation that say what it did: not those of the notes that only follow another, as they
// link to it.
func (r *brainReads) mainOf(op string, cs []oneChange) []oneChange {
	kind, _, _ := strings.Cut(op, ":")
	keep := func(ok func(memory.LifeVersion) bool) []oneChange {
		return slices.DeleteFunc(cs, func(c oneChange) bool { return !ok(c.v()) })
	}
	switch kind {
	case memory.OpForget:
		return keep(func(v memory.LifeVersion) bool { return v.Sha == "" })
	case memory.OpRecover:
		return keep(func(v memory.LifeVersion) bool { return v.Did == memory.DidRestore })
	case memory.OpTeachInto:
		// Its correction is of the note it went into, the first it writes.
		cs = keep(func(v memory.LifeVersion) bool { return v.Sha != "" })
		if len(cs) > 1 {
			cs = []oneChange{slices.MinFunc(cs, func(a, b oneChange) int { return gocmp.Compare(a.v().Seq, b.v().Seq) })}
		}
	case "undo", "restore":
		if slices.ContainsFunc(cs, func(c oneChange) bool { return c.v().From != "" }) {
			return keep(func(v memory.LifeVersion) bool { return v.From != "" })
		}
	}
	return cs
}

// opens is what a note opens by: its path, or one of its changes when another note has that path by now.
func (r *brainReads) opens(life *memory.Life) string {
	if life.Gone && r.lives.Last(life.Path) != life {
		return fmt.Sprintf("%s%d", changeRef, life.Versions[len(life.Versions)-1].Seq)
	}
	return life.Path
}

func (r *brainReads) pastNote(c oneChange, project string) pastNote {
	shelf, _ := memory.ShelfOf(c.life.Path)
	n := pastNote{brainPlace: r.placeOf(shelf, project), Seq: c.v().Seq, Path: r.opens(c.life), Title: c.life.Title, Gone: c.life.Gone}
	if k := r.notes[c.life.Path]; k != nil && !c.life.Gone {
		n.Title, n.Kind = k.title, k.kind
	} else {
		n.Kind = r.goneKinds[c.life.Versions[len(c.life.Versions)-1].Seq]
	}
	return n
}

func (r *brainReads) pastRow(c oneChange, learned map[int64]string, project string) pastRow {
	v := c.v()
	p := pastRow{pastNote: r.pastNote(c, project), Key: strconv.FormatInt(v.Seq, 10), At: v.At, Day: r.day(v.At), life: c.life, last: v.Seq}
	p.What, p.By = whatDid(c)
	switch {
	case p.By == bySession:
		p.Machine = v.Machine
	case learned[v.Seq] != "":
		p.By, p.Task = byTask, learned[v.Seq]
	}
	return p
}

var pastDid = map[string]string{memory.DidRename: pastRenamed, memory.DidMove: pastMoved, memory.DidArchive: pastArchived, memory.DidUnarchive: pastUnarchived,
	memory.DidDelete: pastDeleted, memory.DidUndo: pastUndone}

// whatDid says what a change of a note was and who made it, by its operation: what signs it is only the device.
func whatDid(c oneChange) (what, by string) {
	v := c.v()
	kind, _, ofKamar := strings.Cut(v.Op, ":")
	what = gocmp.Or(pastDid[v.Did], pastChanged)
	if v.Did == memory.DidRestore {
		what = pastRestored
		if c.i > 0 && c.life.Versions[c.i-1].Sha == "" {
			what = pastRecovered
		}
	}
	if !ofKamar {
		if v.Did == memory.DidCreate {
			what = pastNoted
		}
		return what, bySession
	}
	switch by = byUser; {
	case v.Machine == byReviewer:
		by = byReviewer
	case v.Machine != byKamar && slices.Contains(kamarWrites, v.Machine):
		by = byKamar
	}
	// Forgetting a note, bringing it back or taking it into another changes those that link to it too, which only changed.
	switch kind {
	case memory.OpTeach:
		return pastTaught, byUser
	case memory.OpCorrect:
		return pastCorrected, byUser
	case memory.OpTeachInto:
		if v.Sha != "" {
			return pastCorrected, byUser
		}
	case memory.OpForget:
		if v.Sha == "" {
			return pastForgotten, byUser
		}
	case memory.OpRecover:
		if v.Did == memory.DidRestore {
			return pastRecovered, byUser
		}
	case memory.OpRewrite:
		return pastChanged, byKamar
	case "create":
		if by == byUser && v.Machine != byKamar {
			return pastTaught, byUser
		}
		return pastLearned, byKamar
	case "undo", "restore":
		// What is brought back where a note was that is elsewhere by now is another note.
		if v.Did == memory.DidCreate {
			what = pastRecovered
			if kind == "undo" {
				what = pastUndone
			}
		}
	}
	return what, by
}

// learnedIn is the task that had kamar write each version of a note, by its number.
func (r *brainReads) learnedIn() (map[int64]string, error) {
	all, err := r.Store.Learned()
	if err != nil {
		return nil, err
	}
	out := map[int64]string{}
	for task, notes := range all {
		for _, n := range notes {
			if n.Path == "" || n.Outcome != store.NoteKept && n.Outcome != store.NoteAccepted {
				continue
			}
			life := r.lives.At(n.Path, n.At)
			if life == nil {
				continue
			}
			// It is settled a moment after it is written, or long before the note was, when it waited.
			var wrote int64
			for _, v := range life.Versions {
				kind, _, _ := strings.Cut(v.Op, ":")
				if (kind == "create" || kind == strange.OpReviewed) && slices.Contains(kamarWrites, v.Machine) && !v.At.After(n.At) && n.At.Sub(v.At) < time.Hour {
					wrote = v.Seq
				}
			}
			if born := life.Born; wrote == 0 && strings.HasPrefix(born.Op, "create:") && slices.Contains(kamarWrites, born.Machine) && n.At.Before(born.At) {
				wrote = born.Seq
			}
			if was := out[wrote]; wrote != 0 && (was == "" || task < was) {
				out[wrote] = task
			}
		}
	}
	return out, nil
}

// name gives the lines the titles of their tasks, and says which note has now what each archived one said.
func (r *brainReads) name(rows []pastRow) error {
	var ids []string
	for _, p := range rows {
		if p.Task != "" && !slices.Contains(ids, p.Task) {
			ids = append(ids, p.Task)
		}
	}
	titles := map[string]string{}
	if len(ids) > 0 {
		tasks, err := r.Store.TasksNamed(ids)
		if err != nil {
			return err
		}
		for _, t := range tasks {
			titles[t.ID] = firstLine(t.Text, 120)
		}
	}
	for i := range rows {
		p := &rows[i]
		p.TaskIs = titles[p.Task]
		if p.What == pastArchived {
			p.Into = r.supersededBy(p.life)
		}
	}
	return nil
}

// supersededBy is the note that says it takes the place of one, on its shelf before any other.
func (r *brainReads) supersededBy(life *memory.Life) *pastNote {
	shelf, _ := memory.ShelfOf(life.Path)
	names := []string{strings.TrimSuffix(pathpkg.Base(life.Path), ".md")}
	for _, v := range life.Versions {
		if v.Name != "" && !slices.Contains(names, v.Name) {
			names = append(names, v.Name)
		}
	}
	var found *keptNote
	for _, k := range r.live.notes {
		if k.path == life.Path || k.shelf != shelf && found != nil || !slices.ContainsFunc(k.note.Supersedes, func(s string) bool { return slices.Contains(names, s) }) {
			continue
		}
		if found = k; k.shelf == shelf {
			break
		}
	}
	if found == nil {
		return nil
	}
	return &pastNote{brainPlace: r.placeOf(found.shelf, ""), Path: found.path, Title: found.title, Kind: found.kind}
}

// changeRef begins a reference to the note a change is of, by the number of the change.
const changeRef = "change:"

// ofChange is the note a change is of, wherever it is now, with its place among the changes of the note. One of an
// operation that is of no note, as that of the index of a shelf, is that of the note the operation changed.
func (r *brainReads) ofChange(seq int64) (*memory.Life, int) {
	if life, i := r.lives.Holding(seq); life != nil {
		return life, i
	}
	vs, err := r.brain().Changes(seq)
	if err != nil {
		return nil, 0
	}
	for _, v := range vs {
		if life, i := r.lives.Holding(v.Seq); life != nil {
			return life, i
		}
	}
	return nil, 0
}

// What may be done with a change of a note: undo the last one, or go back to what an older one left.
const (
	canUndo = "undo"
	canBack = "back"
)

// brainChanged is a change of a note, line by line.
type brainChanged struct {
	Seq int64  `json:"seq"`
	Can string `json:"can,omitempty"`
	// Base is the version the note has now, to go back over it and over no other.
	Base  string            `json:"base,omitempty"`
	Lines []memory.DiffLine `json:"lines"`
}

func (s *Server) getBrainChange(w http.ResponseWriter, req *http.Request) {
	r, life, i, ok := s.changeAsked(w, req)
	if !ok {
		return
	}
	v := life.Versions[i]
	is, err := s.Store.BrainVersion(v.Seq)
	if err == nil {
		var was []byte
		if was, err = r.brain().Before(v); err == nil {
			out := brainChanged{Seq: v.Seq, Lines: memory.Diff(string(was), string(is.Content))}
			last := life.Versions[len(life.Versions)-1]
			switch {
			case i == len(life.Versions)-1:
				if r.brain().Undoes(life) {
					out.Can = canUndo
				}
			case !life.Gone && v.Sha != "" && v.Sha != last.Sha:
				out.Can, out.Base = canBack, last.Sha
			}
			reply(w, http.StatusOK, out)
			return
		}
	}
	fail(w, http.StatusInternalServerError, err)
}

// changeAsked is the note the change of a request is of, or its answer when there is none.
func (s *Server) changeAsked(w http.ResponseWriter, req *http.Request) (*brainReads, *memory.Life, int, bool) {
	r, err := s.brainReads(req.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return nil, nil, 0, false
	}
	seq, _ := strconv.ParseInt(req.PathValue("seq"), 10, 64)
	life, i := r.lives.Holding(seq)
	if life == nil {
		fail(w, http.StatusNotFound, fmt.Errorf("the brain has no change %d of a note", seq))
		return nil, nil, 0, false
	}
	return r, life, i, true
}

// turnBack undoes the last change of a note, or has it go back to an older one, and says where the note is after.
func (s *Server) turnBack(w http.ResponseWriter, req *http.Request) {
	var in struct {
		Base string `json:"base"`
	}
	if err := read(req, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	_, life, i, ok := s.changeAsked(w, req)
	if !ok {
		return
	}
	seq := life.Versions[i].Seq
	var op string
	var err error
	switch req.PathValue("how") {
	case canUndo:
		op, err = s.Strange.UndoLast(life, seq, writer(req))
	case canBack:
		op, err = s.Strange.GoBack(life, seq, in.Base, writer(req))
	default:
		fail(w, http.StatusNotFound, errors.New("a change is undone or gone back to"))
		return
	}
	if err != nil {
		refused(w, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	out := map[string]any{"op": op}
	if now, err := s.brainNow(); err == nil {
		if life, _ := now.lives.Holding(seq); life != nil {
			out["path"], out["gone"] = life.Path, life.Gone
		}
	}
	reply(w, http.StatusOK, out)
}

// kindOfGone is the type a note no longer in the brain had.
func (s *Server) kindOfGone(life *memory.Life) (string, error) {
	last, ok, err := s.lastSaid(life)
	if err != nil || !ok {
		return brainOther, err
	}
	n, err := note.Parse(last.Content)
	if err != nil {
		return brainOther, nil
	}
	return brainKind(n), nil
}

// lastSaid is the last version of a note no longer in the brain that said something.
func (s *Server) lastSaid(life *memory.Life) (store.BrainChange, bool, error) {
	for _, v := range slices.Backward(life.Versions) {
		if v.Sha != "" {
			is, err := s.Store.BrainVersion(v.Seq)
			return is, err == nil, err
		}
	}
	return store.BrainChange{}, false, nil
}
