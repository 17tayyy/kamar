package api

import (
	gocmp "cmp"
	"fmt"
	"maps"
	"net/http"
	pathpkg "path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/17tayyy/wong/memory/note"
	"github.com/17tayyy/wong/memory/noteuse"

	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/memory"
	infront "github.com/17tayyy/kamar/internal/memory/lead"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
)

// brainTasks is how many of the tasks that were given a note its answer lists: those that go on now and the latest.
const brainTasks = 100

// brainRelated is how many notes that share something with one its answer lists, besides those either names.
const brainRelated = 6

// Where a note comes from.
const (
	fromTask     = "task"
	fromPull     = "pull"
	fromComputer = "computer"
	fromUser     = "user"
)

// brainNoteView is a note whole, or, with Gone, what is left of one that is no longer in the brain.
type brainNoteView struct {
	brainRow
	Name string `json:"name"`
	// File is the name of its file, and Type the one its frontmatter gives it, of all the brain has.
	File        string    `json:"file"`
	Type        string    `json:"type,omitempty"`
	Description string    `json:"description,omitempty"`
	Tags        []string  `json:"tags,omitempty"`
	Sources     []string  `json:"sources,omitempty"`
	Verified    time.Time `json:"verified,omitzero"`
	// Body is what it says, Content its file whole, and Sha that version of it, to write over.
	Body    string `json:"body"`
	Content string `json:"content"`
	Sha     string `json:"sha"`
	// Error is why its frontmatter does not parse, when it does not.
	Error string     `json:"error,omitempty"`
	Given brainGiven `json:"given"`
	// Origin is where it comes from, when anything says it.
	Origin *brainOrigin `json:"origin,omitempty"`
	// Tasks are those it was given to, up to brainTasks, the ones that go on first and then the latest, and Said how
	// many said each thing of it, of them all.
	Tasks []brainTask `json:"tasks"`
	Said  brainSaid   `json:"said"`
	// Reads are how many times the user's sessions read it, by how it reached them.
	Reads    map[string]int `json:"reads"`
	Changes  []brainChange  `json:"changes"`
	Checked  time.Time      `json:"checked,omitzero"`
	Findings []wongFinding  `json:"findings,omitempty"`
	Around   []brainAround  `json:"around"`
	// Words are what the user said of it that holds.
	Words *brainWords `json:"words,omitempty"`
}

// brainWords is what the user said of a note, correcting it or, with Taught, teaching it, and how writing it into the note
// goes, one of the states below.
type brainWords struct {
	Said   string    `json:"said"`
	At     time.Time `json:"at"`
	Day    string    `json:"day"`
	Taught bool      `json:"taught,omitempty"`
	State  string    `json:"state"`
}

// An agent is at the words or about to be, waits for the plan, could not write them, had what it wrote undone, or wrote
// them.
const (
	wordsRewriting = "rewriting"
	wordsPlan      = "plan"
	wordsFailed    = "failed"
	wordsUndone    = "undone"
	wordsDone      = "done"
)

// brainGone is what is said of a note that is no longer in the brain, with the place it had.
type brainGone struct {
	brainPlace
	Gone  bool   `json:"gone"`
	Path  string `json:"path"`
	Title string `json:"title"`
	// Short is the short name it had, while kamar still has it.
	Short   string        `json:"short,omitempty"`
	At      time.Time     `json:"at"`
	Day     string        `json:"day"`
	By      string        `json:"by,omitempty"`
	Changes []brainChange `json:"changes"`
	// Body is what it said, Kind its type, and Recovers the change to undo for it to come back, when it can.
	Body     string `json:"body"`
	Kind     string `json:"kind"`
	Recovers int64  `json:"recovers,omitempty"`
}

// Who a note is given to.
const (
	givenAll    = "all"
	givenRepos  = "repos"
	givenNobody = "nobody"
)

// brainGiven says which tasks get a note, by the rule kamar gives them out with: every task, those on Repos, or none.
// Start says that it is among those a task may start with, as they fit, on one of Repos at least, and Files the files,
// globs and folders it comes out with as an agent touches them.
type brainGiven struct {
	To    string           `json:"to"`
	Repos []brainGivenRepo `json:"repos,omitempty"`
	Start bool             `json:"start"`
	Files []string         `json:"files,omitempty"`
	// Sessions says that it is only for the user's sessions.
	Sessions bool `json:"sessions,omitempty"`
}

// brainGivenRepo is a repository whose tasks get a note, by its name and kamar's project of it. Start says that they may
// start with it; without it, it only reaches them on its files and as they search.
type brainGivenRepo struct {
	Repo    string `json:"repo"`
	Project string `json:"project"`
	Start   bool   `json:"start"`
}

// brainOrigin is where a note comes from: the task that learned it, the pull request it was decided on, the computer it was
// written on, or the user, who taught it.
type brainOrigin struct {
	From string `json:"from"`
	// Task is the one that learned it; Gone says that it was deleted since, and nothing else is known of it.
	Task  string      `json:"task,omitempty"`
	Title string      `json:"title,omitempty"`
	State store.State `json:"state,omitempty"`
	Gone  bool        `json:"gone,omitempty"`
	// Pull is the pull request, as "owner/name#n", and By who decided it there, the user or kamar, when it is known.
	Pull string `json:"pull,omitempty"`
	URL  string `json:"url,omitempty"`
	By   string `json:"by,omitempty"`
	// Machine is the computer, and Day the one it was written on, unless it came as the computer was connected.
	Machine string    `json:"machine,omitempty"`
	Day     string    `json:"day,omitempty"`
	At      time.Time `json:"at,omitzero"`
}

const (
	byUser  = "user"
	byKamar = "kamar"
)

type brainTask struct {
	Task  string      `json:"task"`
	Title string      `json:"title,omitempty"`
	State store.State `json:"state,omitempty"`
	// Running says that it goes on now, and Gone that it was deleted since.
	Running bool      `json:"running,omitempty"`
	Gone    bool      `json:"gone,omitempty"`
	At      time.Time `json:"at,omitzero"`
	// Said is what its agent said of the note, helped, unused or confused, and Why.
	Said string `json:"said,omitempty"`
	Why  string `json:"why,omitempty"`
	// Repeated says that its reviewer had to say it again, and RepeatedWhy what it said.
	Repeated    bool   `json:"repeated,omitempty"`
	RepeatedWhy string `json:"repeated_why,omitempty"`
}

type brainSaid struct {
	Helped   int `json:"helped"`
	Unused   int `json:"unused"`
	Confused int `json:"confused"`
	Repeated int `json:"repeated"`
}

// brainChange is a version of the note: what it did, one of memory's Did, by whom, and the path it took it from when it
// moved it. Seq is its number, to see it line by line.
type brainChange struct {
	Seq  int64     `json:"seq"`
	At   time.Time `json:"at"`
	Day  string    `json:"day"`
	What string    `json:"what"`
	By   string    `json:"by,omitempty"`
	// ByKamar says that nobody wrote it: kamar did, as By.
	ByKamar bool   `json:"by_kamar,omitempty"`
	Path    string `json:"path"`
	From    string `json:"from,omitempty"`
	// Is and Who are what the list of what changed says of it, and who did it, which By does not: it is the name of a device.
	Is      string `json:"is"`
	Who     string `json:"who"`
	Machine string `json:"machine,omitempty"`
	Task    string `json:"task,omitempty"`
	TaskIs  string `json:"task_title,omitempty"`
}

// brainAround is a note beside another: one it links to, one that links to it, one that takes its place, or one that
// shares sources or tags with it.
type brainAround struct {
	Path     string `json:"path"`
	Title    string `json:"title"`
	Short    string `json:"short,omitempty"`
	Kind     string `json:"kind"`
	How      string `json:"how"`
	Archived bool   `json:"archived,omitempty"`
}

// kamarWrites are who kamar signs as in the brain when it writes on its own or once the user approves.
var kamarWrites = []string{"kamar", "reviewer", "librarian", "Strange"}

func (s *Server) getBrainNote(w http.ResponseWriter, req *http.Request) {
	ref := strings.TrimSpace(req.URL.Query().Get("ref"))
	r, err := s.brainReads(req.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	k, gone := r.find(ref)
	if gone != nil {
		// What the user taught went into the note there was of the same.
		k = r.takenInto(gone)
	}
	switch {
	case k != nil:
		v, err := r.note(k)
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		reply(w, http.StatusOK, v)
	case gone != nil:
		v, err := r.gone(gone)
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		reply(w, http.StatusOK, v)
	default:
		fail(w, http.StatusNotFound, fmt.Errorf("the brain has had no note %q", ref))
	}
}

func (r *brainReads) gone(life *memory.Life) (brainGone, error) {
	last := life.Versions[len(life.Versions)-1]
	shelf, _ := memory.ShelfOf(life.Path)
	v := brainGone{Gone: true, brainPlace: r.placeOf(shelf, ""), Path: life.Path, Title: life.Title, Short: r.short[life.Path].Name, At: last.At, Day: r.day(last.At), By: last.Machine, Kind: r.goneKinds[last.Seq]}
	var err error
	if v.Changes, err = r.changes(life); err != nil {
		return v, err
	}
	is, ok, err := r.lastSaid(life)
	if err != nil {
		return v, err
	}
	if n, err := note.Parse(is.Content); ok && err == nil {
		v.Body = infront.Bare(n).Body
	} else {
		v.Body = string(is.Content)
	}
	if r.brain().Undoes(life) {
		v.Recovers = last.Seq
	}
	return v, nil
}

// find is the note a reference names, by its path, its name, a path it had or one of its changes, or else what is known of
// one that is gone.
func (r *brainReads) find(ref string) (*keptNote, *memory.Life) {
	if n, ok := strings.CutPrefix(ref, changeRef); ok {
		seq, _ := strconv.ParseInt(n, 10, 64)
		life, _ := r.ofChange(seq)
		if life == nil || life.Gone {
			return nil, life
		}
		return r.notes[life.Path], nil
	}
	if p, ok := r.sn.Resolve(ref); ok {
		return r.notes[p], nil
	}
	life := r.lives.Last(ref)
	if life == nil || life.Gone {
		return nil, life
	}
	return r.notes[life.Path], nil
}

// takenInto is the note that one the user taught went into, wherever it is now, or nil.
func (r *brainReads) takenInto(gone *memory.Life) *keptNote {
	last := gone.Versions[len(gone.Versions)-1]
	if !strings.HasPrefix(last.Op, memory.OpTeachInto+":") {
		return nil
	}
	for _, v := range r.versions {
		// Its correction is of the note it went into: the others it wrote only lost their links to this one.
		if v.Op == last.Op && v.Sha != "" {
			if life := r.lives.At(v.Path, v.At); life != nil && !life.Gone {
				return r.notes[life.Path]
			}
			return nil
		}
	}
	return nil
}

// words are what the user said of a note that holds, or nil.
func (r *brainReads) words(k *keptNote) (*brainWords, error) {
	w, err := r.Store.WordsOn(k.path)
	if err != nil || w == nil || w.Kind != store.Corrected {
		return nil, err
	}
	v := &brainWords{Said: w.Said, At: w.At, Day: r.day(w.At), Taught: w.Taught(), State: wordsRewriting}
	later := w.State == store.WordsWaiting && w.Next.After(r.now())
	switch {
	case w.State == store.WordsDone:
		v.State = wordsDone
	case w.State == store.WordsFailed && w.Why == store.RewritingUndone:
		v.State = wordsUndone
	case w.State == store.WordsFailed, later && w.Why != "":
		v.State = wordsFailed
	case later, w.State == store.WordsWaiting && r.Strange != nil && r.Strange.Held != nil && r.Strange.Held() != "":
		v.State = wordsPlan
	}
	return v, nil
}

func (r *brainReads) day(at time.Time) string { return dateOf(at, r.loc).Format(time.DateOnly) }

func (r *brainReads) note(k *keptNote) (brainNoteView, error) {
	n, f := k.said, r.sn.Files[k.path]
	v := brainNoteView{brainRow: r.row(k, ""), Name: n.Name, File: pathpkg.Base(k.path), Type: string(memory.KindOf(n)), Description: n.Description, Tags: n.Tags, Sources: n.Sources,
		Verified: n.Verified, Body: n.Body, Content: string(f.Content), Sha: f.Sha, Error: k.parses, Given: r.given(k), Reads: map[string]int{}, Changes: []brainChange{}, Around: r.around(k)}
	var err error
	if v.Words, err = r.words(k); err != nil {
		return v, err
	}
	if err := r.tasks(&v, k.life); err != nil {
		return v, err
	}
	if k.life == nil {
		return v, nil
	}
	if v.Changes, err = r.changes(k.life); err != nil {
		return v, err
	}
	reads, err := r.Store.NoteReadsOf(k.life.Paths())
	if err != nil {
		return v, err
	}
	for _, rd := range reads {
		if r.lives.At(rd.Path, rd.At) == k.life {
			v.Reads[rd.Via]++
		}
	}
	if r.Strange != nil {
		bc := r.Strange.BrainChecked()
		v.Checked = bc.At
		for _, f := range bc.Findings {
			if r.lives.At(f.Note, bc.At) == k.life {
				v.Findings = append(v.Findings, wongFinding{Severity: string(f.Severity), Ref: f.Ref, Message: f.Message, Deploy: f.Deploy()})
			}
		}
	}
	v.Origin, err = r.origin(k)
	return v, err
}

var citedPathRE = regexp.MustCompile("`([^`\\s/~][^`\\s]*/[^`\\s]*)`")

func (r *brainReads) given(k *keptNote) brainGiven {
	g := brainGiven{To: givenNobody, Sessions: memory.SessionsOnly(k.path, k.note)}
	everyone, starts := memory.StartsWork(k.path, k.note)
	if k.archived {
		return g
	}
	onFiles := memory.ReachesFiles(k.path)
	if everyone {
		g.To, g.Start = givenAll, true
	} else {
		for _, rp := range r.repos {
			start := starts && slices.Contains(rp.start, k.shelf) && !r.overruled(k, rp)
			if start || onFiles && slices.Contains(rp.files, k.shelf) {
				g.To, g.Start = givenRepos, g.Start || start
				g.Repos = append(g.Repos, brainGivenRepo{rp.name, rp.project, start})
			}
		}
	}
	if !onFiles {
		return g
	}
	files := slices.Clone(k.note.AppliesTo)
	for _, src := range k.note.Sources {
		if file, ok := strings.CutPrefix(src, "file:"); ok {
			files = append(files, file)
		}
	}
	for _, m := range citedPathRE.FindAllStringSubmatch(k.note.Body, -1) {
		if !strings.Contains(m[1], "://") {
			files = append(files, m[1])
		}
	}
	for _, file := range files {
		if !slices.Contains(g.Files, file) {
			g.Files = append(g.Files, file)
		}
	}
	return g
}

// overruled says whether a note is a shared decision that one of the repository's own project takes the place of: its
// tasks do not start with it, and get it marked so on its files.
func (r *brainReads) overruled(k *keptNote, rp brainRepo) bool {
	if k.note.Kind != note.Decision || len(rp.start) < 2 || k.shelf == rp.start[0] {
		return false
	}
	return memory.Overruled(slices.Collect(maps.Values(r.sn.Files)), rp.start)[k.path] != ""
}

// tasks fills the tasks a note was given to, with what each said of it.
func (r *brainReads) tasks(v *brainNoteView, life *memory.Life) error {
	by := map[string]*brainTask{}
	v.Tasks = []brainTask{}
	if life == nil {
		return nil
	}
	of := func(id string) *brainTask {
		if by[id] == nil {
			by[id] = &brainTask{Task: id}
		}
		return by[id]
	}
	for _, m := range r.uses.marks[life] {
		t := of(m.Task)
		t.At = m.At
		switch m.Kind {
		case noteuse.Helped, noteuse.Unused, noteuse.Confused:
			t.Said, t.Why = m.Kind, m.Why
		case noteuse.Repeated:
			t.Repeated, t.RepeatedWhy = true, m.Why
		}
	}
	for _, id := range r.inHand[life] {
		of(id).Running = true
	}
	all := make([]*brainTask, 0, len(by))
	for _, t := range by {
		all = append(all, t)
		switch t.Said {
		case noteuse.Helped:
			v.Said.Helped++
		case noteuse.Unused:
			v.Said.Unused++
		case noteuse.Confused:
			v.Said.Confused++
		}
		if t.Repeated {
			v.Said.Repeated++
		}
	}
	slices.SortFunc(all, func(a, b *brainTask) int {
		return gocmp.Or(boolOrder(b.Running)-boolOrder(a.Running), b.At.Compare(a.At), strings.Compare(a.Task, b.Task))
	})
	all = all[:min(len(all), brainTasks)]
	ids := make([]string, len(all))
	for i, t := range all {
		ids[i] = t.Task
	}
	tasks, err := r.Store.TasksNamed(ids)
	if err != nil {
		return err
	}
	named := map[string]store.Task{}
	for _, t := range tasks {
		named[t.ID] = t
	}
	for _, t := range all {
		if is, ok := named[t.Task]; ok {
			t.Title, t.State = firstLine(is.Text, 120), is.State
		} else {
			t.Gone, t.Running = true, false
		}
		v.Tasks = append(v.Tasks, *t)
	}
	return nil
}

// changes are the versions of a note, the latest first.
func (r *brainReads) changes(life *memory.Life) ([]brainChange, error) {
	learned, err := r.learnedIn()
	if err != nil {
		return nil, err
	}
	nights := strange.LibrarianOps(r.Store)
	var rows []pastRow
	for i, v := range life.Versions {
		p := r.pastRow(oneChange{life, i}, learned, "")
		if _, ok := nights[v.Op]; ok || strange.OfLibrarian(v.Op) {
			p.By = pastNight
		}
		if p.What == pastCorrected && strings.HasPrefix(v.Op, memory.OpTeachInto+":") {
			// The note that was corrected is the first it writes: the others only linked to the one taught.
			vs, err := r.Store.BrainOp(v.Op)
			if err != nil {
				return nil, err
			}
			if len(vs) > 0 && vs[0].Seq != v.Seq {
				p.What = pastChanged
			}
		}
		rows = append(rows, p)
	}
	if err := r.name(rows); err != nil {
		return nil, err
	}
	out := []brainChange{}
	for i, v := range slices.Backward(life.Versions) {
		p := rows[i]
		out = append(out, brainChange{Seq: v.Seq, At: v.At, Day: p.Day, What: v.Did, By: v.Machine, ByKamar: slices.Contains(kamarWrites, v.Machine), Path: v.Path, From: v.From,
			Is: p.What, Who: p.By, Machine: p.Machine, Task: p.Task, TaskIs: p.TaskIs})
	}
	return out, nil
}

func (r *brainReads) around(k *keptNote) []brainAround {
	out := []brainAround{}
	add := func(how string, paths []string) {
		for _, p := range paths {
			if o := r.notes[p]; o != nil && o != k && !slices.ContainsFunc(out, func(a brainAround) bool { return a.Path == p }) {
				out = append(out, brainAround{Path: p, Title: o.title, Short: r.short[p].Name, Kind: o.kind, How: how, Archived: o.archived})
			}
		}
	}
	e := r.lib[k.path]
	add("superseded_by", e.SupersededBy)
	add("supersedes", e.Supersedes)
	add("links", e.Links)
	add("mentions", e.Mentions)
	if e.Error == "" {
		add("related", r.related(k, func(o *keptNote) bool {
			return o == k || slices.ContainsFunc(out, func(a brainAround) bool { return a.Path == o.path })
		}))
	}
	return out
}

// related are the live notes that cite what a note cites or share its tags, those that share the most first, but the ones
// left out: as graph.Related scores them, which reads the text of every note each time it is asked.
func (r *brainReads) related(k *keptNote, left func(*keptNote) bool) []string {
	type scored struct {
		path  string
		score int
	}
	var all []scored
	for _, o := range r.live.notes {
		if o.parses != "" || left(o) {
			continue
		}
		score := 0
		for _, c := range o.cites {
			if slices.Contains(k.cites, c) {
				score += 2
			}
		}
		for _, t := range o.note.Tags {
			if slices.ContainsFunc(k.note.Tags, func(tag string) bool { return strings.EqualFold(tag, t) }) {
				score++
			}
		}
		if score > 0 {
			all = append(all, scored{o.path, score})
		}
	}
	slices.SortFunc(all, func(a, b scored) int {
		return gocmp.Or(gocmp.Compare(b.score, a.score), strings.Compare(a.path, b.path))
	})
	var paths []string
	for _, s := range all[:min(len(all), brainRelated)] {
		paths = append(paths, s.path)
	}
	return paths
}

// origin is where a note comes from, or nil when nothing says it: the pull request whose decision wrote what it says, the
// computer it was written on, the task that learned it, or a pull request it cites as where it was decided.
func (r *brainReads) origin(k *keptNote) (*brainOrigin, error) {
	if o, err := r.decidedOn(k); o != nil || err != nil {
		return o, err
	}
	born := k.life.Born
	if strings.HasPrefix(born.Op, memory.OpTeach+":") {
		return &brainOrigin{From: fromUser, At: born.At, Day: r.day(born.At)}, nil
	}
	if !slices.Contains(kamarWrites, born.Machine) {
		if born.Machine == "" {
			return nil, nil
		}
		o := &brainOrigin{From: fromComputer, Machine: born.Machine}
		if !k.life.Arrived() {
			o.At, o.Day = born.At, r.day(born.At)
		}
		return o, nil
	}
	learned, err := r.Store.Learned()
	if err != nil {
		return nil, err
	}
	var o *brainOrigin
	for task, notes := range learned {
		for _, n := range notes {
			if n.Path == "" || n.Outcome != store.NoteKept && n.Outcome != store.NoteAccepted || r.lives.At(n.Path, n.At) != k.life {
				continue
			}
			// A task that learned something of it later only added to it. One is settled a moment after it is written, or long
			// before, when it waited.
			if n.At.Before(born.At.Add(time.Hour)) && (o == nil || n.At.Before(o.At) || n.At.Equal(o.At) && task < o.Task) {
				o = &brainOrigin{From: fromTask, Task: task, At: n.At}
			}
		}
	}
	if o == nil {
		return r.citedPull(k)
	}
	o.At, o.Day = born.At, r.day(born.At)
	tasks, err := r.Store.TasksNamed([]string{o.Task})
	if err != nil {
		return nil, err
	}
	if o.Gone = len(tasks) == 0; !o.Gone {
		o.Title, o.State = firstLine(tasks[0].Text, 120), tasks[0].State
	}
	return o, nil
}

var pullURLRE = regexp.MustCompile(`^https?://[^/]+/([^/]+/[^/]+)/pull/(\d+)`)

// decidedOn is the latest pull request on which what a note says was decided; nil for none. One on which it was only
// confirmed does not count.
func (r *brainReads) decidedOn(k *keptNote) (*brainOrigin, error) {
	if k.kind != string(note.Decision) {
		return nil, nil
	}
	answers, err := r.Store.NotedAnswers()
	if err != nil {
		return nil, err
	}
	for _, a := range slices.Backward(answers) {
		for _, it := range a.Items {
			if it.Kind == store.ItemNote && it.Kept && !it.Archive && r.decided(k.life, it, a.Decided) {
				return r.pullOrigin(a.Repo, a.Number, whoDecided(a.PullAnswer), a.Decided), nil
			}
		}
	}
	return nil, nil
}

// citedPull is the pull request a decision of kamar's cites, when an answer there settled what it says, or its own text
// says that it was decided on it; one it only cites does not count. It is for when no proposal has the note: the answer
// may no longer have its own, when the user looked at what kamar decided and left it.
func (r *brainReads) citedPull(k *keptNote) (*brainOrigin, error) {
	if k.kind != string(note.Decision) {
		return nil, nil
	}
	said := memory.DecidedOn(k.note)
	var first *brainOrigin
	for _, src := range slices.Backward(k.note.Sources) {
		m := pullURLRE.FindStringSubmatch(src)
		if m == nil {
			continue
		}
		number, _ := strconv.Atoi(m[2])
		of, err := r.Store.PullAnswers(m[1], number)
		if err != nil {
			return nil, err
		}
		for _, a := range of[pullKeyOf(m[1], number)] {
			kept := a.What
			if a.Choice == store.AnswerChange {
				kept = a.Instead
			}
			// The description of the note is what stays, cut at a length of its own.
			words := []rune(firstLine(kept, 200))
			kept = strings.TrimSuffix(string(words[:min(len(words), 100)]), ".")
			if a.Choice != store.AnswerTalk && kept != "" && strings.HasPrefix(k.note.Description, kept) {
				return r.pullOrigin(m[1], number, whoDecided(a), k.life.Text.At), nil
			}
		}
		if slices.Contains(said, src) {
			first = r.pullOrigin(m[1], number, "", k.life.Born.At)
		}
	}
	return first, nil
}

func whoDecided(a store.PullAnswer) string {
	if a.ByKamar {
		return byKamar
	}
	return byUser
}

// decided says whether an item of a proposal wrote what the note at life says: it made the note, or gave one it had
// another thing to say.
func (r *brainReads) decided(life *memory.Life, it store.Item, at time.Time) bool {
	if p, ok := strings.CutPrefix(it.Outcome, "wrote the note "); ok {
		return r.lives.At(p, at) == life
	}
	rest, ok := strings.CutPrefix(it.Outcome, "rewrote the note ")
	if !ok || r.lives.At(it.Path, at) != life && r.lives.At(lastWord(rest), at) != life {
		return false
	}
	for i, v := range life.Versions {
		if i > 0 && life.Versions[i-1].Title != v.Title && memory.Wrote(v.NoteVersion, []byte(it.Note)) {
			return true
		}
	}
	return false
}

func lastWord(s string) string { return s[strings.LastIndexByte(s, ' ')+1:] }

func (r *brainReads) pullOrigin(repo string, number int, by string, at time.Time) *brainOrigin {
	o := &brainOrigin{From: fromPull, Pull: pullKeyOf(repo, number), By: by, At: at, Day: r.day(at)}
	if p, err := r.Store.GetPull(repo, number); err == nil {
		o.Title, o.URL = p.Pull.Title, p.Pull.URL
	} else if gr, ok := github.Named(repo); ok {
		o.URL = fmt.Sprintf("%s/pull/%d", strings.TrimSuffix(gr.CloneURL(), ".git"), number)
	}
	return o
}
