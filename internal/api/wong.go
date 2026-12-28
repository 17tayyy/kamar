package api

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	pathpkg "path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/17tayyy/wong/memory/graph"
	"github.com/17tayyy/wong/memory/note"

	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/memory/noteuse"
	"github.com/17tayyy/kamar/internal/store"
)

// Wong's routes: the brain as wong's dashboard showed it, a library with views, each note with its links, mentions
// and history, every change with what it did and the way back, the graph, the week and the skills.

type wongFinding struct {
	Severity string `json:"severity"`
	Ref      string `json:"ref"`
	Message  string `json:"message"`
	Deploy   bool   `json:"deploy,omitempty"`
}

type libraryNote struct {
	memory.Entry
	Status   string        `json:"status,omitempty"`
	Findings []wongFinding `json:"findings,omitempty"`
	Changed  *changeView   `json:"changed,omitempty"`
	Learned  *learnedBy    `json:"learned,omitempty"`
	// Utility is what tasks and sessions did with the note, when they did anything.
	Utility *noteuse.Utility `json:"utility,omitempty"`
}

// learnedBy is the task that learned a note, and who let it into the brain: kamar's reviewer of the notes (kept) or
// the user (accepted).
type learnedBy struct {
	Task    string    `json:"task"`
	Issue   string    `json:"issue,omitempty"`
	Outcome string    `json:"outcome"`
	Why     string    `json:"why,omitempty"`
	At      time.Time `json:"at"`
}

// learnedBy is, by the note's path, the latest task that learned each note that is in the brain.
func (s *Server) learnedBy() map[string]*learnedBy {
	all, err := s.Store.Learned()
	if err != nil {
		return nil
	}
	out := map[string]*learnedBy{}
	for task, notes := range all {
		issue := ""
		asked := false
		for _, n := range notes {
			if n.Path == "" || (n.Outcome != store.NoteKept && n.Outcome != store.NoteAccepted) {
				continue
			}
			if was, ok := out[n.Path]; ok && !n.At.After(was.At) {
				continue
			}
			if !asked {
				asked = true
				if t, err := s.Store.Glance(task); err == nil {
					issue = t.Issue
				}
			}
			out[n.Path] = &learnedBy{Task: task, Issue: issue, Outcome: n.Outcome, Why: n.Why, At: n.At}
		}
	}
	return out
}

// notesWaiting is how many notes the proposals that wait for the user would write in the brain: none while the reviewer
// of the notes settles them.
func (s *Server) notesWaiting() int {
	ps, err := s.Store.Proposals("", true, 100000)
	if err != nil {
		return 0
	}
	n := 0
	for _, p := range ps {
		if !s.waitsForUser(p) {
			continue
		}
		for _, it := range s.forUser(p).Items {
			if it.Kind == store.ItemNote {
				n++
			}
		}
	}
	return n
}

// changeView is a change of the brain: one version, or an operation that wrote several files, by its main note.
type changeView struct {
	Seq      int64     `json:"seq"`
	Path     string    `json:"path"`
	Name     string    `json:"name"`
	Shelf    string    `json:"shelf"`
	Action   string    `json:"action"`
	Machine  string    `json:"machine"`
	At       time.Time `json:"at"`
	Plus     int       `json:"plus,omitempty"`
	Minus    int       `json:"minus,omitempty"`
	Also     int       `json:"also,omitempty"`
	Latest   bool      `json:"latest"`
	Deleted  bool      `json:"deleted,omitempty"`
	Count    int       `json:"count,omitempty"`
	Machines []string  `json:"machines,omitempty"`
}

// findings are what the last check found, by note.
func (s *Server) findings() map[string][]wongFinding {
	out := map[string][]wongFinding{}
	for _, f := range s.Strange.BrainChecked().Findings {
		out[f.Note] = append(out[f.Note], wongFinding{Severity: string(f.Severity), Ref: f.Ref, Message: f.Message, Deploy: f.Deploy()})
	}
	return out
}

func status(fs []wongFinding, verified time.Time) string {
	switch {
	case slices.ContainsFunc(fs, func(f wongFinding) bool { return f.Severity == "stale" }):
		return "stale"
	case len(fs) > 0:
		return "review"
	case !verified.IsZero():
		return "verified"
	}
	return ""
}

var opActions = map[string]string{"create": "created", "edit": "edited", "rename": "renamed", "move": "moved", "delete": "deleted",
	"undo": "undone", "archive": "archived", "unarchive": "unarchived", "verify": "verified", "restore": "restored",
	memory.OpCorrect: "corrected", memory.OpRewrite: "rewritten", memory.OpForget: "forgotten", memory.OpRecover: "recovered",
	memory.OpTeach: "taught", memory.OpTeachInto: "corrected"}

// opAction is what an operation did to the file of one of its versions, which c describes: a note forgotten or recovered
// changes the notes that link to it too, which are only edited.
func opAction(op string, c changeView) string {
	kind, _, _ := strings.Cut(op, ":")
	a, ok := opActions[kind]
	if !ok || a == "deleted" && !c.Deleted || kind == memory.OpForget && !c.Deleted || kind == memory.OpTeachInto && c.Deleted || kind == memory.OpRecover && c.Action != "created" {
		return c.Action
	}
	return a
}

// shownChange says whether a version is news on its own: not a shelf's index, nor the map of repositories.
func shownChange(p string) bool {
	return pathpkg.Base(p) != memory.Index && p != "remotes.yaml"
}

func grouped(op string) bool { return strings.Contains(op, ":") }

// describe is one version as a change: what it did to its file, by whom and when, and how many lines.
func (s *Server) describe(v store.BrainChange, names map[string]string) changeView {
	shelf, _ := memory.ShelfOf(v.Path)
	c := changeView{Seq: v.Seq, Path: v.Path, Shelf: shelf, Name: strings.TrimSuffix(pathpkg.Base(v.Path), ".md"), Machine: v.Machine, At: v.At, Deleted: v.Sha == ""}
	prev, ok, _ := s.Store.BrainPrevious(v)
	before, after := "", string(v.Content)
	if ok && prev.Sha != "" {
		before = string(prev.Content)
	}
	if v.Sha == "" {
		after = ""
	}
	if name, ok := names[v.Path]; ok {
		c.Name = name
	} else if strings.HasSuffix(v.Path, ".md") {
		for _, data := range []string{after, before} {
			if n, err := note.Parse([]byte(data)); err == nil && n.Name != "" {
				c.Name = n.Name
				break
			}
		}
	}
	switch {
	case v.Sha == "":
		c.Action = "deleted"
	case before == "":
		c.Action = "created"
	default:
		c.Action = "edited"
	}
	c.Plus, c.Minus = memory.DiffStat(memory.Diff(before, after))
	if latest, err := s.Store.BrainLatest(v.Path); err == nil {
		c.Latest = latest == v.Seq
	}
	return c
}

// describeOp is an operation as one change, by its note, with how many other files it wrote.
func (s *Server) describeOp(vs []store.BrainChange, names map[string]string) changeView {
	main := vs[0]
	if i := slices.IndexFunc(vs, func(v store.BrainChange) bool { return memory.IsNote(v.Path) }); i >= 0 {
		main = vs[i]
	}
	if i := slices.IndexFunc(vs, func(v store.BrainChange) bool { return memory.IsNote(v.Path) && v.Sha != "" }); i >= 0 {
		main = vs[i]
	}
	kind, _, _ := strings.Cut(main.Op, ":")
	if i := slices.IndexFunc(vs, func(v store.BrainChange) bool { return memory.IsNote(v.Path) && v.Sha == "" }); i >= 0 && kind == memory.OpForget {
		main = vs[i]
	}
	if kind == memory.OpRecover {
		// The note itself is the first its operation writes.
		main = slices.MinFunc(vs, func(a, b store.BrainChange) int { return int(a.Seq - b.Seq) })
	}
	c := s.describe(main, names)
	if a, ok := opActions[kind]; ok {
		c.Action = a
	}
	c.Also, c.Latest = len(vs)-1, s.brain().Latest(vs)
	return c
}

func (s *Server) names() map[string]string {
	out := map[string]string{}
	if sn, err := s.brain().Snapshot(); err == nil {
		for _, e := range sn.Library() {
			out[e.Path] = e.Name
		}
	}
	return out
}

// history is up to limit changes older than before, newest first, with the number to ask from for older ones, 0
// when there are none.
func (s *Server) history(limit int, before int64, names map[string]string) ([]changeView, int64, error) {
	out := []changeView{}
	seen := map[string]bool{}
	cursor := before
	for {
		log, err := s.Store.BrainLog(200, cursor)
		if err != nil {
			return nil, 0, err
		}
		for _, v := range log {
			cursor = v.Seq
			switch {
			case grouped(v.Op):
				if seen[v.Op] {
					continue
				}
				seen[v.Op] = true
				vs, err := s.Store.BrainOp(v.Op)
				if err != nil {
					return nil, 0, err
				}
				if before > 0 && vs[len(vs)-1].Seq >= before {
					continue
				}
				out = append(out, s.describeOp(vs, names))
			case shownChange(v.Path):
				out = append(out, s.describe(v, names))
			}
			if len(out) >= limit {
				return out, cursor, nil
			}
		}
		if len(log) < 200 {
			return out, 0, nil
		}
	}
}

// recent is the latest change of each note changed in the last week, leaving out a computer's first sync: more than
// a score of notes it made within one minute.
func (s *Server) recent(names map[string]string) map[string]*changeView {
	vs, err := s.Store.BrainSince(time.Now().Add(-7 * 24 * time.Hour))
	if err != nil {
		return nil
	}
	bulk := map[string]int{}
	created := make([]bool, len(vs))
	for i, v := range vs {
		if prev, ok, _ := s.Store.BrainPrevious(v); !ok || prev.Sha == "" {
			created[i] = true
			bulk[v.Machine+v.At.Truncate(time.Minute).String()]++
		}
	}
	out := map[string]*changeView{}
	for i, v := range vs {
		if !memory.IsNote(v.Path) {
			continue
		}
		key := v.Machine + v.At.Truncate(time.Minute).String()
		if created[i] && bulk[key] > 20 {
			continue
		}
		if c, ok := out[v.Path]; ok {
			c.Count++
			if !slices.Contains(c.Machines, v.Machine) {
				c.Machines = append(c.Machines, v.Machine)
			}
			continue
		}
		c := s.describe(v, names)
		if grouped(v.Op) {
			c.Action = opAction(v.Op, c)
		}
		c.Count, c.Machines = 1, []string{v.Machine}
		out[v.Path] = &c
	}
	return out
}

func (s *Server) wongLibrary(w http.ResponseWriter, r *http.Request) {
	sn, err := s.brain().Snapshot()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	lib := sn.Library()
	names := map[string]string{}
	for _, e := range lib {
		names[e.Path] = e.Name
	}
	found := s.findings()
	recent := s.recent(names)
	learned := s.learnedBy()
	utility := s.utility()
	notes := make([]libraryNote, 0, len(lib))
	for _, e := range lib {
		n := libraryNote{Entry: e, Findings: found[e.Path], Status: status(found[e.Path], e.Verified), Learned: learned[e.Path], Utility: utility[e.Path]}
		if c, ok := recent[e.Path]; ok && !e.Archived {
			n.Changed = c
		}
		notes = append(notes, n)
	}
	tags := map[string]int{}
	for _, e := range lib {
		if !e.Archived {
			for _, t := range e.Tags {
				tags[t]++
			}
		}
	}
	type tagCount struct {
		Tag string `json:"tag"`
		N   int    `json:"n"`
	}
	tagList := []tagCount{}
	for _, t := range slices.Sorted(maps.Keys(tags)) {
		tagList = append(tagList, tagCount{t, tags[t]})
	}
	slices.SortStableFunc(tagList, func(a, b tagCount) int { return b.N - a.N })
	out := map[string]any{"notes": notes, "tags": tagList, "waiting": s.notesWaiting()}
	if last, _, err := s.history(1, 0, names); err == nil && len(last) > 0 {
		out["edition"] = last[0]
	}
	if at := s.Strange.BrainChecked().At; !at.IsZero() {
		out["checked"] = at
	}
	reply(w, http.StatusOK, out)
}

type noteRef struct {
	Path     string `json:"path"`
	Name     string `json:"name"`
	Kind     string `json:"kind,omitempty"`
	Archived bool   `json:"archived,omitempty"`
	Status   string `json:"status,omitempty"`
}

type graphNode struct {
	Path  string   `json:"p"`
	Name  string   `json:"n"`
	Shelf string   `json:"s"`
	Kind  string   `json:"k,omitempty"`
	Tags  []string `json:"t,omitempty"`
	State string   `json:"st,omitempty"`
}

type graphData struct {
	Nodes []graphNode `json:"nodes"`
	Edges [][2]int    `json:"edges"`
}

// graphOf joins the live notes keep lets through by the links that resolve between them.
func graphOf(lib []memory.Entry, found map[string][]wongFinding, keep func(memory.Entry) bool) graphData {
	d := graphData{Nodes: []graphNode{}, Edges: [][2]int{}}
	index := map[string]int{}
	for _, e := range lib {
		if e.Archived || !keep(e) {
			continue
		}
		st := status(found[e.Path], time.Time{})
		index[e.Path] = len(d.Nodes)
		d.Nodes = append(d.Nodes, graphNode{e.Path, e.Name, e.Shelf, e.Kind, e.Tags, st})
	}
	seen := map[[2]int]bool{}
	for _, e := range lib {
		i, ok := index[e.Path]
		if !ok {
			continue
		}
		for _, l := range e.Links {
			j, ok := index[l]
			edge := [2]int{min(i, j), max(i, j)}
			if !ok || i == j || seen[edge] {
				continue
			}
			seen[edge] = true
			d.Edges = append(d.Edges, edge)
		}
	}
	return d
}

func (s *Server) wongGraph(w http.ResponseWriter, r *http.Request) {
	sn, err := s.brain().Snapshot()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, graphOf(sn.Library(), s.findings(), func(memory.Entry) bool { return true }))
}

func (s *Server) wongNote(w http.ResponseWriter, r *http.Request) {
	sn, err := s.brain().Snapshot()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	p, ok := sn.Resolve(r.URL.Query().Get("path"))
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("there is no note %q in the brain", r.URL.Query().Get("path")))
		return
	}
	lib := sn.Library()
	by := map[string]memory.Entry{}
	names := map[string]string{}
	for _, e := range lib {
		by[e.Path], names[e.Path] = e, e.Name
	}
	found := s.findings()
	e := by[p]
	f := sn.Files[p]
	ref := func(paths []string) []noteRef {
		out := []noteRef{}
		for _, q := range paths {
			o := by[q]
			out = append(out, noteRef{q, o.Name, o.Kind, o.Archived, status(found[q], o.Verified)})
		}
		return out
	}
	view := map[string]any{
		"note":          libraryNote{Entry: e, Findings: found[p], Status: status(found[p], e.Verified), Learned: s.learnedBy()[p], Utility: s.utility()[p]},
		"sha":           f.Sha,
		"content":       string(f.Content),
		"links":         ref(e.Links),
		"mentions":      ref(e.Mentions),
		"superseded_by": ref(e.SupersededBy),
	}
	if e.Error == "" {
		n := e.Note
		view["body"], view["scope"], view["sources"], view["applies_to"], view["blocks"] = n.Body, n.Scope, n.Sources, n.AppliesTo, memory.Blocks(n.Body)
		if memory.SessionsOnly(p, n) {
			view[memory.Audience] = memory.Sessions
		}
		var related []noteRef
		for _, name := range sn.Graph().Related(graph.Note{Path: p, Note: n}, 6) {
			if q, ok := sn.Resolve(name); ok {
				related = append(related, ref([]string{q})...)
			}
		}
		view["related"] = related
	}
	around := map[string]bool{p: true}
	for _, q := range slices.Concat(e.Links, e.Mentions) {
		around[q] = true
	}
	view["graph"] = graphOf(lib, found, func(o memory.Entry) bool { return around[o.Path] })
	versions, err := s.Store.BrainVersions(p, 50)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	history := []changeView{}
	for _, v := range versions {
		c := s.describe(v, names)
		if grouped(v.Op) {
			c.Action = opAction(v.Op, c)
			if vs, err := s.Store.BrainOp(v.Op); err == nil {
				c.Latest = s.brain().Latest(vs)
			}
		}
		history = append(history, c)
	}
	view["history"] = history
	reply(w, http.StatusOK, view)
}

func (s *Server) wongChanges(w http.ResponseWriter, r *http.Request) {
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	changes, older, err := s.history(50, before, s.names())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	out := map[string]any{"changes": changes}
	if older > 0 {
		out["older"] = older
	}
	reply(w, http.StatusOK, out)
}

type changeFile struct {
	Path    string            `json:"path"`
	From    string            `json:"from,omitempty"`
	Deleted bool              `json:"deleted,omitempty"`
	Created bool              `json:"created,omitempty"`
	Lines   []memory.DiffLine `json:"lines"`
}

// wongChange is one change with what it did to each file, line by line.
func (s *Server) wongChange(w http.ResponseWriter, r *http.Request) {
	seq, _ := strconv.ParseInt(r.PathValue("seq"), 10, 64)
	vs, err := s.brain().Changes(seq)
	if errors.Is(err, store.ErrNotFound) {
		fail(w, http.StatusNotFound, err)
		return
	} else if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	names := s.names()
	var c changeView
	if grouped(vs[0].Op) {
		c = s.describeOp(vs, names)
	} else {
		c = s.describe(vs[0], names)
	}
	files := []changeFile{}
	slices.SortStableFunc(vs, func(a, b store.BrainChange) int {
		return boolOrder(!memory.IsNote(a.Path)) - boolOrder(!memory.IsNote(b.Path))
	})
	for _, v := range vs {
		prev, ok, _ := s.Store.BrainPrevious(v)
		before := ""
		if ok && prev.Sha != "" {
			before = string(prev.Content)
		}
		after := string(v.Content)
		if v.Sha == "" {
			after = ""
		}
		files = append(files, changeFile{Path: v.Path, Deleted: v.Sha == "", Created: before == "" && v.Sha != "", Lines: memory.Diff(before, after)})
	}
	if kind, _, _ := strings.Cut(vs[0].Op, ":"); kind == "rename" || kind == "move" || kind == "archive" || kind == "unarchive" {
		files = moved(s, vs, files)
	}
	out := map[string]any{"change": c, "files": files}
	if f, err := s.Store.BrainFile(c.Path); err == nil {
		out["base"] = f.Sha
	}
	reply(w, http.StatusOK, out)
}

// moved shows a note an operation took from one path to another as one file, with what changed in it on the way.
func moved(s *Server, vs []store.BrainChange, files []changeFile) []changeFile {
	var gone, made *store.BrainChange
	for i := range vs {
		if !memory.IsNote(vs[i].Path) {
			continue
		}
		if vs[i].Sha == "" && gone == nil {
			gone = &vs[i]
		} else if vs[i].Sha != "" && made == nil {
			if prev, ok, _ := s.Store.BrainPrevious(vs[i]); !ok || prev.Sha == "" {
				made = &vs[i]
			}
		}
	}
	if gone == nil || made == nil {
		return files
	}
	before := ""
	if prev, ok, _ := s.Store.BrainPrevious(*gone); ok {
		before = string(prev.Content)
	}
	out := []changeFile{{Path: made.Path, From: gone.Path, Lines: memory.Diff(before, string(made.Content))}}
	for _, f := range files {
		if f.Path != made.Path && f.Path != gone.Path {
			out = append(out, f)
		}
	}
	return out
}

func boolOrder(b bool) int {
	if b {
		return 1
	}
	return 0
}

// refused answers a note operation the brain turned down with its reason, or fails on any other error.
func refused(w http.ResponseWriter, err error) {
	var ne *memory.NoteError
	if !errors.As(err, &ne) {
		if errors.Is(err, store.ErrNotFound) {
			fail(w, http.StatusNotFound, err)
			return
		}
		fail(w, http.StatusInternalServerError, err)
		return
	}
	switch {
	case errors.Is(ne, memory.ErrNoNote):
		fail(w, http.StatusNotFound, ne)
	case errors.Is(ne, memory.ErrSecret):
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": ne.Error(), "code": "secret"})
	case errors.Is(ne, memory.ErrTaken):
		reply(w, http.StatusConflict, map[string]string{"error": ne.Error(), "code": "taken"})
	case errors.Is(ne, memory.ErrChanged), errors.Is(ne, memory.ErrNotLatest):
		fail(w, http.StatusConflict, ne)
	default:
		fail(w, http.StatusUnprocessableEntity, ne)
	}
}

func (s *Server) undoChange(w http.ResponseWriter, r *http.Request) {
	seq, _ := strconv.ParseInt(r.PathValue("seq"), 10, 64)
	op, err := s.Strange.Undo(seq, writer(r))
	if err != nil {
		refused(w, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"op": op})
}

// undoOp undoes an operation the app just made, by the id it got back.
func (s *Server) undoOp(w http.ResponseWriter, r *http.Request) {
	vs, err := s.Store.BrainOp(r.PathValue("op"))
	if err != nil || len(vs) == 0 {
		fail(w, http.StatusNotFound, errors.New("no such change"))
		return
	}
	op, err := s.Strange.Undo(vs[0].Seq, writer(r))
	if err != nil {
		refused(w, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"op": op})
}

func (s *Server) restoreChange(w http.ResponseWriter, r *http.Request) {
	seq, _ := strconv.ParseInt(r.PathValue("seq"), 10, 64)
	var in struct {
		Base string `json:"base"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	op, err := s.brain().RestoreVersion(seq, in.Base, writer(r))
	if err != nil {
		refused(w, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"op": op})
}

// noteOp is a note operation the app asks for, by what it says to do.
type noteOp struct {
	Path        string   `json:"path"`
	Project     string   `json:"project"`
	Base        string   `json:"base"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	To          string   `json:"to"`
	Back        bool     `json:"back"`
	From        *int     `json:"from"`
	Until       int      `json:"until"`
	Text        string   `json:"text"`
	Content     string   `json:"content"`
	Shelf       string   `json:"shelf"`
	Kind        string   `json:"kind"`
	Tags        []string `json:"tags"`
	Sources     []string `json:"sources"`
	Body        string   `json:"body"`
}

func (s *Server) noteOp(w http.ResponseWriter, r *http.Request) {
	var in noteOp
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	b, who := s.brain(), writer(r)
	out := map[string]any{}
	var err error
	switch r.PathValue("op") {
	case "describe":
		out["sha"], err = b.SetDescription(who, in.Path, in.Base, in.Description)
	case "block":
		from := -1
		if in.From != nil {
			from = *in.From
		}
		out["sha"], err = b.SetBody(who, in.Path, in.Base, from, in.Until, in.Text)
	case "save":
		out["sha"], err = b.EditNote(who, in.Path, in.Base, []byte(in.Content), memory.Checks{})
	case "props":
		out["sha"], err = s.setProps(in, who)
	case "rename":
		out["path"], out["op"], err = b.RenameNote(who, in.Path, in.Name)
	case "move":
		out["path"], out["op"], err = b.MoveNote(who, in.Path, in.To)
	case "archive":
		out["path"], out["op"], err = b.ArchiveNote(who, in.Path, in.Back)
	case "delete":
		out["op"], err = b.DeleteNote(who, in.Path)
	case "correct":
		if in.Path, err = s.noteNow(in.Path); err == nil {
			out["path"], out["op"], err = s.Strange.CorrectNote(who, in.Path, in.Text)
		}
	case "teach":
		out["path"], out["op"], err = s.Strange.TeachNote(r.Context(), who, strings.TrimSpace(in.Project), in.Text)
	case "undo-correction":
		out["op"], err = b.UndoCorrection(who, in.Path)
	case "rewrite":
		err = s.Strange.RewriteAgain(in.Path)
	case "forget":
		if in.Path, err = s.noteNow(in.Path); err == nil {
			out["path"], out["op"], err = s.Strange.ForgetNote(who, in.Path)
		}
	case "recover":
		out["path"], out["op"], err = b.Recover(who, in.Path)
	case "new":
		kind, kerr := note.ParseKind(in.Kind)
		if kerr != nil {
			fail(w, http.StatusUnprocessableEntity, kerr)
			return
		}
		n := note.New(in.Name, in.Description, kind, "", strings.TrimRight(in.Body, "\n")+"\n")
		for _, src := range in.Sources {
			if src = strings.TrimSpace(src); src != "" && !slices.Contains(n.Sources, src) {
				n.Sources = append(n.Sources, src)
			}
		}
		if n.Tags, err = normalTags(in.Tags); err == nil {
			out["path"], out["op"], err = b.CreateNote(who, in.Shelf, n, memory.Agent)
		}
	default:
		fail(w, http.StatusNotFound, errors.New("no such operation on a note"))
		return
	}
	if err != nil {
		refused(w, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, out)
}

// noteNow is the path a note has now, by one it had when the user began to write of it, or what they gave when it is none.
func (s *Server) noteNow(ref string) (string, error) {
	now, err := s.brainNow()
	if err != nil {
		return "", err
	}
	if _, ok := now.sn.Resolve(ref); !ok {
		if life := now.lives.Last(ref); life != nil && !life.Gone {
			return life.Path, nil
		}
	}
	return ref, nil
}

// wordsView is what the user said of a note: that they corrected it, in which words, or had it forgotten, when, and for a
// correction how writing it into the note goes: waiting for the plan or its next try, rewriting, done or failed.
type wordsView struct {
	Path  string    `json:"path"`
	Kind  string    `json:"kind"`
	Said  string    `json:"said,omitempty"`
	At    time.Time `json:"at"`
	State string    `json:"state,omitempty"`
	// Held is why the plan keeps a rewriting that waits from starting, Why how its last try failed, and Next when it tries
	// again.
	Held  string    `json:"held,omitempty"`
	Why   string    `json:"why,omitempty"`
	Tries int       `json:"tries,omitempty"`
	Next  time.Time `json:"next,omitzero"`
}

// noteWords says what the user said of the note path names, or of every note without it.
func (s *Server) noteWords(w http.ResponseWriter, r *http.Request) {
	var said []store.Words
	var err error
	if ref := r.URL.Query().Get("path"); ref != "" {
		var one *store.Words
		if one, err = s.brain().SaidOf(ref); one != nil {
			said = append(said, *one)
		}
	} else {
		said, err = s.Store.NoteWords()
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	out := []wordsView{}
	for _, x := range said {
		v := wordsView{Path: x.Path, Kind: x.Kind, Said: x.Said, At: x.At, State: x.State, Why: x.Why, Tries: x.Tries, Next: x.Next}
		if x.State == store.WordsWaiting && s.Strange.Held != nil {
			v.Held = s.Strange.Held()
		}
		out = append(out, v)
	}
	reply(w, http.StatusOK, map[string]any{"words": out})
}

func normalTags(tags []string) ([]string, error) {
	var out []string
	for _, t := range tags {
		if strings.TrimSpace(t) == "" {
			continue
		}
		norm, err := note.NormalizeTag(t)
		if err != nil {
			return nil, &memory.NoteError{Kind: memory.ErrInvalid, Msg: err.Error()}
		}
		if !slices.Contains(out, norm) {
			out = append(out, norm)
		}
	}
	return out, nil
}

// setProps changes a note's kind and tags, as its properties in the app.
func (s *Server) setProps(in noteOp, who string) (string, error) {
	sn, err := s.brain().Snapshot()
	if err != nil {
		return "", err
	}
	_, n, err := sn.Note(in.Path)
	if err != nil {
		return "", err
	}
	if in.Kind != "" {
		if n.Kind, err = note.ParseKind(in.Kind); err != nil {
			return "", &memory.NoteError{Kind: memory.ErrInvalid, Msg: err.Error()}
		}
	}
	if in.Tags != nil {
		if n.Tags, err = normalTags(in.Tags); err != nil {
			return "", err
		}
	}
	data, err := n.Marshal()
	if err != nil {
		return "", err
	}
	return s.brain().EditNote(who, in.Path, in.Base, data, memory.Checks{Tags: true})
}

// wongWeek is what changed in the brain in the last seven days, what was fixed and what is still open.
func (s *Server) wongWeek(w http.ResponseWriter, r *http.Request) {
	names := s.names()
	recent := s.recent(names)
	changed := []*changeView{}
	for _, c := range recent {
		changed = append(changed, c)
	}
	slices.SortFunc(changed, func(a, b *changeView) int { return b.At.Compare(a.At) })
	bc := s.Strange.BrainChecked()
	since := time.Now().Add(-7 * 24 * time.Hour)
	type fixedView struct {
		Path     string    `json:"path"`
		Name     string    `json:"name"`
		Shelf    string    `json:"shelf"`
		Severity string    `json:"severity"`
		Ref      string    `json:"ref"`
		Message  string    `json:"message"`
		At       time.Time `json:"at"`
	}
	fixed := []fixedView{}
	for _, f := range bc.Fixed {
		if f.At.Before(since) {
			continue
		}
		shelf, _ := memory.ShelfOf(f.Note)
		name, ok := names[f.Note]
		if !ok {
			name = strings.TrimSuffix(pathpkg.Base(f.Note), ".md")
		}
		fixed = append(fixed, fixedView{f.Note, name, shelf, string(f.Severity), f.Ref, f.Message, f.At})
	}
	open, stale := map[string]bool{}, map[string]bool{}
	for _, f := range bc.Findings {
		open[f.Note] = true
		if f.Severity == "stale" {
			stale[f.Note] = true
		}
	}
	reply(w, http.StatusOK, map[string]any{"since": since, "changed": changed, "fixed": fixed, "open": len(open), "stale": len(stale)})
}

type skillView struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Source      string `json:"source"`
	Path        string `json:"path,omitempty"`
}

// wongSkills are the skills the computers have installed, by where they come from, and the copies the brain keeps.
func (s *Server) wongSkills(w http.ResponseWriter, r *http.Request) {
	now, err := s.brainNow()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, skillsIn(now.sn))
}

func skillsIn(sn *memory.Snapshot) []skillView {
	out := []skillView{}
	seen := map[string]bool{}
	if f, ok := sn.Files["skills/skills-lock.json"]; ok {
		var lock struct {
			Skills map[string]struct {
				Source     string `json:"source"`
				SourceType string `json:"sourceType"`
			} `json:"skills"`
		}
		if json.Unmarshal(f.Content, &lock) == nil {
			for _, name := range slices.Sorted(maps.Keys(lock.Skills)) {
				sk := lock.Skills[name]
				out = append(out, skillView{Name: name, Source: sk.Source + " (" + sk.SourceType + ")"})
				seen[name] = true
			}
		}
	}
	for _, path := range slices.Sorted(maps.Keys(sn.Files)) {
		f := sn.Files[path]
		if !strings.HasPrefix(path, "skills/") || pathpkg.Base(path) != "SKILL.md" {
			continue
		}
		dir := pathpkg.Dir(f.Path)
		name := pathpkg.Base(dir)
		where := "copied into the brain"
		if rest, ok := strings.CutPrefix(pathpkg.Dir(dir), "skills/projects/"); ok {
			where = "copied from " + rest
		}
		desc := ""
		if n, err := note.Parse(f.Content); err == nil {
			desc = n.Description
		}
		if i := slices.IndexFunc(out, func(v skillView) bool { return v.Name == name && v.Path == "" }); i >= 0 && seen[name] {
			out[i].Path, out[i].Description = f.Path, desc
			continue
		}
		out = append(out, skillView{Name: name, Description: desc, Source: where, Path: f.Path})
	}
	return out
}

func (s *Server) wongSkill(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	if !strings.HasPrefix(p, "skills/") || !synced(p) {
		fail(w, http.StatusNotFound, errors.New("no such skill"))
		return
	}
	f, err := s.Store.BrainFile(p)
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"path": f.Path, "content": string(f.Content), "updated": f.Updated, "machine": f.Machine})
}

// wongExport is the whole brain as markdown, in a zip.
func (s *Server) wongExport(w http.ResponseWriter, r *http.Request) {
	files, err := s.Store.BrainFiles()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="brain-%s.zip"`, time.Now().Format("2006-01-02")))
	zw := zip.NewWriter(w)
	for _, f := range files {
		if !synced(f.Path) {
			continue
		}
		fw, err := zw.CreateHeader(&zip.FileHeader{Name: "brain/" + f.Path, Method: zip.Deflate, Modified: f.Updated})
		if err != nil {
			return
		}
		fw.Write(f.Content)
	}
	zw.Close()
}
