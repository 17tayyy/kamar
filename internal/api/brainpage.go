package api

import (
	gocmp "cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/wong/memory/check"
	"github.com/17tayyy/wong/memory/note"
	"github.com/17tayyy/wong/memory/search"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory"
	infront "github.com/17tayyy/kamar/internal/memory/lead"
	"github.com/17tayyy/kamar/internal/memory/notemarks"
	"github.com/17tayyy/kamar/internal/store"
)

const (
	// brainRows is how many rows a request gives unless it says, and brainMostRows the most it may ask.
	brainRows     = 50
	brainMostRows = 200
	// brainSaysMost is how long the first sentence of a note may be, in characters.
	brainSaysMost = 240
	// brainAbout is how many subjects a card says.
	brainAbout = 3
	// brainFinds is how many searches kamar keeps the order of, for their next rows to follow the ones it gave.
	brainFinds = 64
)

// The places a note may be in, which are also the cards: the user's own shelf, a project of kamar's, and the shelves of
// repositories kamar no longer has.
const (
	placeMe      = "me"
	placeProject = "project"
	placeOthers  = "others"
)

// brainOther is the type of a note that is no pitfall, decision nor preference.
const brainOther = "other"

// brainView is the brain's page of kamar's app. Its numbers are of all that meets what was asked, words included, and
// not of the rows it carries. The cards and the types are what the page filters by, so each has the numbers it would give
// if it were chosen: Cards are all those of what was asked for as project, and Kinds leave the type aside.
type brainView struct {
	// Today is the day it is for kamar, and Learns says that its tasks write down what they learn.
	Today  string `json:"today"`
	Learns bool   `json:"learns,omitempty"`
	Notes  int    `json:"notes"`
	// Used is how many times a task was given one of the notes, and Since the day kamar began to count.
	Used  int         `json:"used"`
	Since string      `json:"since,omitempty"`
	Cards []brainCard `json:"cards"`
	Kinds brainKinds  `json:"kinds"`
	// Days have the rows by the day of each note, the latest first, and Rows, in their place, those that answer some
	// words, the best first, or those of a list, in its order.
	Days []brainDay `json:"days,omitzero"`
	Rows []brainRow `json:"rows,omitzero"`
	// Matches are the paths of all the notes that answer the words, also those that follow Next, for the graph to show them.
	Matches []string `json:"matches,omitempty"`
	// By is the list the rows are of, when one was asked for.
	By string `json:"by,omitempty"`
	// Weeks are how many without a task that was given it leave a note among those not used, only with these.
	Weeks int `json:"weeks,omitempty"`
	// Next is what to ask the following rows with, as after, when there are any.
	Next string `json:"next,omitempty"`
	// Archived are the archived notes that answer the words, only with some.
	Archived *brainArchived `json:"archived,omitempty"`
	// Past is what changed in the notes, in the place of the rows, when that was asked for.
	Past []pastDay `json:"past,omitzero"`
	// Changes are how many of what changed are of one note, also those that follow Next.
	Changes int `json:"changes,omitempty"`
}

type brainArchived struct {
	Notes int        `json:"notes"`
	Rows  []brainRow `json:"rows"`
	Next  string     `json:"next,omitempty"`
}

type brainKinds struct {
	Pitfall    int `json:"pitfall"`
	Decision   int `json:"decision"`
	Preference int `json:"preference"`
	Other      int `json:"other"`
}

func (k *brainKinds) add(kind string) {
	switch kind {
	case string(note.Pitfall):
		k.Pitfall++
	case string(note.Decision):
		k.Decision++
	case string(note.Preference):
		k.Preference++
	default:
		k.Other++
	}
}

// brainPlace is where a note is: Project is one of kamar's, only in placeProject.
type brainPlace struct {
	Place   string `json:"place"`
	Project string `json:"project,omitempty"`
}

type brainCard struct {
	brainPlace
	Notes int        `json:"notes"`
	Kinds brainKinds `json:"kinds"`
	// About are the subjects with most notes of the maps of its shelves.
	About []string `json:"about,omitempty"`
}

type brainDay struct {
	// Day is empty, and Before set, for the notes whose day nobody knows.
	Day    string     `json:"day,omitempty"`
	Before bool       `json:"before,omitempty"`
	Notes  int        `json:"notes"`
	Rows   []brainRow `json:"rows"`
}

type brainRow struct {
	brainPlace
	Path  string `json:"path"`
	Shelf string `json:"shelf"`
	Title string `json:"title"`
	// Short is the name Claude gave it, in a few words, once it has one.
	Short string `json:"short,omitempty"`
	// Says is the first sentence of its text.
	Says string `json:"says,omitempty"`
	Kind string `json:"kind"`
	// Day is the last one its text changed in, and At when; neither with Before, which says that nobody knows.
	Day    string    `json:"day,omitempty"`
	At     time.Time `json:"at,omitzero"`
	Before bool      `json:"before,omitempty"`
	// Used is how many tasks were given it.
	Used     int  `json:"used"`
	Archived bool `json:"archived,omitempty"`
	brainWhy
}

// keptNote is a note of the brain as the page reads it.
type keptNote struct {
	path, shelf, kind, title, says string
	archived, before               bool
	at                             time.Time
	seq                            int64
	note                           *note.Note
	// said is the note without what the user said of it in front, which is for the agents: as the app shows it.
	said *note.Note
	// parses is why its frontmatter does not, when it does not.
	parses string
	// cites are the issues, files and commits it cites.
	cites []string
	life  *memory.Life
}

// readNote is what a file of the brain takes long to say, kept while it is the same.
type readNote struct {
	sha, says, folded string
	cites             []string
	doc               search.Doc
}

// foundIn are some notes of the brain with what a search needs of them.
type foundIn struct {
	notes  []*keptNote
	index  *search.Index
	folded []string
}

// brainNow is the brain as of its version cursor. Nothing changes it once made, so that requests share it.
type brainNow struct {
	cursor int64
	sn     *memory.Snapshot
	lib    map[string]memory.Entry
	notes  map[string]*keptNote
	lives  *memory.Lives
	read   map[string]readNote
	// live are the notes in the order of the page, by day, and archived those archived.
	live, archived foundIn
	versions       []store.NoteVersion
	// goneKinds are the types the notes no longer in the brain had, by the number of the last change of each.
	goneKinds map[int64]string
}

// brainKept is what kamar keeps of the brain in memory, to answer without reading it all again.
type brainKept struct {
	mu    sync.Mutex
	now   *brainNow
	uses  *brainUses
	finds []brainFind
	found int64
}

// brainFind is the order a search gave the notes, by their paths, for its next rows to follow it.
type brainFind struct {
	id    string
	paths []string
}

// brainUses are the tasks that left marks on each note, by its life, of the marks of version and the brain at cursor.
type brainUses struct {
	version string
	cursor  int64
	since   time.Time
	marks   map[*memory.Life][]store.NoteMark
	tasks   map[*memory.Life]map[string]bool
}

// brainNow is the brain as it is now: what kamar has in memory when nothing changed it, or else that with what did.
func (s *Server) brainNow() (*brainNow, error) {
	s.brainKept.mu.Lock()
	defer s.brainKept.mu.Unlock()
	cursor, err := s.Store.BrainCursor()
	if err != nil {
		return nil, err
	}
	last := s.brainKept.now
	if last != nil && last.cursor == cursor {
		return last, nil
	}
	if last == nil {
		last = &brainNow{}
	}
	now, err := s.brainAfter(last, cursor)
	if err != nil {
		return nil, err
	}
	s.brainKept.now = now
	return now, nil
}

func (s *Server) brainAfter(last *brainNow, cursor int64) (*brainNow, error) {
	b := s.brain()
	now := &brainNow{cursor: cursor, lib: map[string]memory.Entry{}, notes: map[string]*keptNote{}, read: map[string]readNote{}, goneKinds: map[int64]string{}}
	var err error
	if now.sn, err = b.SnapshotAfter(last.sn); err != nil {
		return nil, err
	}
	after := int64(0)
	if n := len(last.versions); n > 0 {
		after = last.versions[n-1].Seq
	}
	more, err := b.NoteVersions(after)
	if err != nil {
		return nil, err
	}
	now.versions = slices.Concat(last.versions, more)
	now.lives = memory.LivesOf(now.versions)
	for _, life := range now.lives.All {
		if life.Gone {
			if life.Title, err = s.titleOfGone(life); err != nil {
				return nil, err
			}
			seq := life.Versions[len(life.Versions)-1].Seq
			kind, ok := last.goneKinds[seq]
			if !ok {
				if kind, err = s.kindOfGone(life); err != nil {
					return nil, err
				}
			}
			now.goneKinds[seq] = kind
		}
	}
	inFront, err := s.saidInFront()
	if err != nil {
		return nil, err
	}
	for _, e := range now.sn.Library() {
		if e.Local {
			continue
		}
		bare := e.Note
		if said := inFront[e.Path]; said != "" {
			bare, _ = infront.Without(bare, said)
		}
		r, ok := last.read[e.Path]
		if !ok || r.sha != e.Sha {
			f := now.sn.Files[e.Path]
			r = readNote{sha: e.Sha, says: memory.FirstSentence(bare, brainSaysMost), cites: check.References(e.Note), folded: search.Fold(string(f.Content) + " " + f.Path), doc: search.FileDoc(e.Note, f.Path)}
		}
		now.read[e.Path], now.lib[e.Path] = r, e
		k := &keptNote{path: e.Path, shelf: e.Shelf, archived: e.Archived, kind: brainKind(e.Note), title: memory.TitleOf(bare), says: r.says, cites: r.cites, note: e.Note, said: bare, parses: e.Error,
			at: now.sn.Files[e.Path].Updated, life: now.lives.Now(e.Path)}
		if k.life != nil {
			k.at, k.seq, k.before = k.life.Text.At, k.life.Text.Seq, k.life.Undated
		}
		now.notes[e.Path] = k
		in := &now.live
		if e.Archived {
			in = &now.archived
		}
		in.notes = append(in.notes, k)
	}
	for _, in := range []*foundIn{&now.live, &now.archived} {
		slices.SortFunc(in.notes, func(a, b *keptNote) int { return a.spot().compare(b.spot()) })
		docs := make([]search.Doc, len(in.notes))
		for i, k := range in.notes {
			docs[i], in.folded = now.read[k.path].doc, append(in.folded, now.read[k.path].folded)
		}
		in.index = search.New(docs)
	}
	return now, nil
}

// titleOfGone is what a note no longer in the brain was called, without what the user had said of it in front.
func (s *Server) titleOfGone(life *memory.Life) (string, error) {
	if !infront.RE.MatchString(life.Title) {
		return life.Title, nil
	}
	for _, v := range slices.Backward(life.Versions) {
		if v.Sha == "" {
			continue
		}
		last, ok, err := s.Store.BrainPrevious(store.BrainChange{Path: v.Path, Seq: v.Seq + 1})
		if err != nil || !ok {
			return life.Title, err
		}
		n, err := note.Parse(last.Content)
		if err != nil {
			return life.Title, nil
		}
		return memory.TitleOf(infront.Bare(n)), nil
	}
	return life.Title, nil
}

// brainKind is the type of a note, of the four the page tells apart.
func brainKind(n *note.Note) string {
	switch k := memory.KindOf(n); k {
	case note.Pitfall, note.Decision, note.Preference:
		return string(k)
	}
	return brainOther
}

// brainSpot is the place of a note in the page: the latest first, and those of before at the end. No two share it, so
// that the rows after one are the same whatever comes before.
type brainSpot struct {
	before bool
	at     int64
	seq    int64
	path   string
}

func (k *keptNote) spot() brainSpot { return brainSpot{k.before, k.at.Unix(), k.seq, k.path} }

func (a brainSpot) compare(b brainSpot) int {
	return gocmp.Or(boolOrder(a.before)-boolOrder(b.before), gocmp.Compare(b.at, a.at), gocmp.Compare(b.seq, a.seq), strings.Compare(a.path, b.path))
}

func (a brainSpot) String() string {
	return fmt.Sprintf("%d.%d.%d.%s", boolOrder(a.before), a.at, a.seq, a.path)
}

func spotOf(v string) (brainSpot, bool) {
	parts := strings.SplitN(v, ".", 4)
	if len(parts) < 4 {
		return brainSpot{}, false
	}
	at, err1 := strconv.ParseInt(parts[1], 10, 64)
	seq, err2 := strconv.ParseInt(parts[2], 10, 64)
	return brainSpot{parts[0] == "1", at, seq, parts[3]}, err1 == nil && err2 == nil
}

// uses are the tasks each note was given to, once those that ended since left their marks.
func (s *Server) brainUses(now *brainNow) (*brainUses, error) {
	var use config.NoteUse
	if s.Config != nil {
		use = s.Config.Get().NoteUse
	}
	if err := notemarks.Refresh(s.Store, use.Score()); err != nil {
		return nil, err
	}
	version, err := s.Store.NoteMarksVersion()
	if err != nil {
		return nil, err
	}
	s.brainKept.mu.Lock()
	defer s.brainKept.mu.Unlock()
	if u := s.brainKept.uses; u != nil && u.version == version && u.cursor == now.cursor {
		return u, nil
	}
	marks, err := s.Store.NoteMarks(time.Time{})
	if err != nil {
		return nil, err
	}
	u := &brainUses{version: version, cursor: now.cursor, marks: map[*memory.Life][]store.NoteMark{}, tasks: map[*memory.Life]map[string]bool{}}
	for _, m := range marks {
		if u.since.IsZero() {
			u.since = m.At
		}
		life := now.lives.At(m.Path, m.At)
		if life == nil {
			continue
		}
		u.marks[life] = append(u.marks[life], m)
		if u.tasks[life] == nil {
			u.tasks[life] = map[string]bool{}
		}
		u.tasks[life][m.Task] = true
	}
	s.brainKept.uses = u
	return u, nil
}

// brainReads is what a request of the brain's page is answered from.
type brainReads struct {
	*Server
	*brainNow
	uses *brainUses
	// inHand are the tasks that go on now and were given each note.
	inHand map[*memory.Life][]string
	loc    *time.Location
	// repos are kamar's repositories; projects are those of them whose tasks get the notes of each shelf, in the order of
	// the bar, and names all of them.
	repos    []brainRepo
	projects map[string][]string
	names    []string
	// short are the short names of the notes, by path.
	short map[string]store.NoteName
	// why is why each note is in the list asked for.
	why map[*keptNote]brainWhy
}

// brainRepo is one of kamar's repositories, with the shelves its tasks may start with the notes of, and those whose notes
// reach them on the files they cite.
type brainRepo struct {
	name, project string
	start, files  []string
}

func (s *Server) brainReads(ctx context.Context) (*brainReads, error) {
	r := &brainReads{Server: s, inHand: map[*memory.Life][]string{}, projects: map[string][]string{}}
	var err error
	if r.brainNow, err = s.brainNow(); err != nil {
		return nil, err
	}
	if r.uses, err = s.brainUses(r.brainNow); err != nil {
		return nil, err
	}
	if r.short, err = s.Store.NoteNames(); err != nil {
		return nil, err
	}
	given, err := s.Store.NotesInHand()
	if err != nil {
		return nil, err
	}
	at := s.now()
	for task, paths := range given {
		for _, p := range paths {
			if life := r.lives.At(p, at); life != nil && !slices.Contains(r.inHand[life], task) {
				r.inHand[life] = append(r.inHand[life], task)
			}
		}
	}
	cfg := s.Config.Get()
	r.loc, r.names = zoneOf(cfg), cfg.ProjectNames()
	for _, p := range r.names {
		for _, rp := range cfg.ReposOf(p) {
			repo := brainRepo{name: s.Tools.RepoOf(ctx, rp.Source), project: p}
			if s.Strange != nil {
				repo.start, repo.files = s.Strange.ReachOf(rp.Source, repo.name)
			}
			r.repos = append(r.repos, repo)
			for _, shelf := range repo.files {
				if !slices.Contains(r.projects[shelf], p) {
					r.projects[shelf] = append(r.projects[shelf], p)
				}
			}
		}
	}
	return r, nil
}

// used is how many tasks were given a note, those that go on now with them.
func (r *brainReads) used(k *keptNote) int {
	n := len(r.uses.tasks[k.life])
	for _, task := range r.inHand[k.life] {
		if !r.uses.tasks[k.life][task] {
			n++
		}
	}
	return n
}

// placeOf is where a shelf is, for one who asks for a project: a shelf may be of several.
func (r *brainReads) placeOf(shelf, project string) brainPlace {
	switch of := r.projects[shelf]; {
	case shelf == "me":
		return brainPlace{Place: placeMe}
	case slices.Contains(of, project):
		return brainPlace{placeProject, project}
	case len(of) > 0:
		return brainPlace{placeProject, of[0]}
	}
	return brainPlace{Place: placeOthers}
}

// placesOf are the cards a note is on: without a project asked for, one of a shelf of several is on that of each.
func (r *brainReads) placesOf(k *keptNote, project string) []brainPlace {
	of := r.projects[k.shelf]
	if project != "" || len(of) < 2 {
		return []brainPlace{r.placeOf(k.shelf, project)}
	}
	out := make([]brainPlace, len(of))
	for i, p := range of {
		out[i] = brainPlace{placeProject, p}
	}
	return out
}

func (r *brainReads) row(k *keptNote, project string) brainRow {
	row := brainRow{brainPlace: r.placeOf(k.shelf, project), Path: k.path, Shelf: k.shelf, Title: k.title, Short: r.short[k.path].Name, Says: k.says, Kind: k.kind, Before: k.before, Used: r.used(k), Archived: k.archived, brainWhy: r.why[k]}
	if !k.before {
		row.Day, row.At = dateOf(k.at, r.loc).Format(time.DateOnly), k.at
	}
	return row
}

// brainAsk is what a request asks of the page.
type brainAsk struct {
	Project, Card, Words, After string
	// Kinds are the types it asks for; none for all.
	Kinds []string
	// By is the list it asks for, one of those of brainLists; empty for all the notes.
	By string
	// Archived asks for the rows after some of the archived ones, in the place of the others.
	Archived bool
	// View is viewChanges for what changed in the place of the notes, which goes with no words nor list.
	View  string
	Limit int
}

var errBrain = errors.New("the brain cannot say that")

func readBrainAsk(q url.Values) (brainAsk, error) {
	a := brainAsk{Project: q.Get("project"), Card: q.Get("card"), Words: strings.TrimSpace(q.Get("q")), After: q.Get("after"), By: q.Get("by"), Archived: q.Get("archived") == "1", View: q.Get("view"), Limit: brainRows}
	if a.Card != "" && a.Project != "" {
		return a, fmt.Errorf("%w: ask for a card or for a project, not both", errBrain)
	}
	if v := q.Get("kind"); v != "" {
		a.Kinds = strings.Split(v, ",")
	}
	for _, kind := range a.Kinds {
		switch kind {
		case string(note.Pitfall), string(note.Decision), string(note.Preference), brainOther:
		default:
			return a, fmt.Errorf("%w: no type %q", errBrain, kind)
		}
	}
	if a.By != "" && !slices.Contains(brainLists, a.By) {
		return a, fmt.Errorf("%w: no list %q", errBrain, a.By)
	}
	if a.View != "" && (a.View != viewChanges || a.Words != "" || a.By != "") {
		return a, fmt.Errorf("%w: view is %s or none, with no words nor list", errBrain, viewChanges)
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > brainMostRows {
			return a, fmt.Errorf("%w: limit goes from 1 to %d, not %q", errBrain, brainMostRows, v)
		}
		a.Limit = n
	}
	if a.Archived && (a.Words == "" || a.By != "") {
		return a, fmt.Errorf("%w: the archived notes only answer some words, in no list", errBrain)
	}
	return a, nil
}

func (s *Server) getBrain(w http.ResponseWriter, r *http.Request) {
	a, err := readBrainAsk(r.URL.Query())
	var v brainView
	if err == nil {
		v, err = s.brainOf(r.Context(), a)
	}
	switch {
	case errors.Is(err, errNoProject), errors.Is(err, errBrain):
		fail(w, http.StatusBadRequest, err)
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
	default:
		reply(w, http.StatusOK, v)
	}
}

func (s *Server) brainOf(ctx context.Context, a brainAsk) (brainView, error) {
	r, err := s.brainReads(ctx)
	if err != nil {
		return brainView{}, err
	}
	if a.Project != "" && !slices.Contains(r.names, a.Project) {
		return brainView{}, fmt.Errorf("%w: %q", errNoProject, a.Project)
	}
	if a.Card != "" && a.Card != placeMe && a.Card != placeOthers && !slices.Contains(r.names, a.Card) {
		return brainView{}, fmt.Errorf("%w: a card is %s, %s or a project, not %q", errBrain, placeMe, placeOthers, a.Card)
	}
	v := brainView{Today: dateOf(s.now(), r.loc).Format(time.DateOnly), Learns: s.Config.Get().Learns(), Cards: []brainCard{}}
	if !r.uses.since.IsZero() {
		v.Since = dateOf(r.uses.since, r.loc).Format(time.DateOnly)
	}
	all := r.live.notes
	if a.Words != "" {
		all = r.search(r.live, a.Words)
	}
	if a.By != "" {
		if all, err = r.listed(a.By, all); err != nil {
			return brainView{}, err
		}
	}
	ofAny := a
	ofAny.Kinds = nil
	for _, k := range r.pick(ofAny, all) {
		v.Kinds.add(k.kind)
	}
	live := r.pick(a, all)
	for _, k := range live {
		v.Notes++
		v.Used += r.used(k)
	}
	r.cards(&v, a.Project, r.pick(brainAsk{Project: a.Project}, r.live.notes))
	if a.View == viewChanges {
		return v, r.past(&v, a)
	}
	if v.By = a.By; a.By != "" {
		if a.By == byUnused {
			v.Weeks = s.Config.Get().NoteUse.Weeks()
		}
		if v.Rows, v.Next, err = r.rows(a, live, a.After); err != nil {
			return v, err
		}
		return v, r.nameFails(v.Rows)
	}
	if a.Words == "" {
		return v, r.days(&v, a, live)
	}
	archived := r.pick(a, r.search(r.archived, a.Words))
	v.Archived = &brainArchived{Notes: len(archived), Rows: []brainRow{}}
	// Who asks for the rows after some has those of the other list.
	if !a.Archived {
		if v.Rows, v.Next, err = r.rows(a, live, a.After); err != nil || a.After != "" {
			return v, err
		}
		for _, k := range live {
			v.Matches = append(v.Matches, k.path)
		}
	}
	v.Archived.Rows, v.Archived.Next, err = r.rows(a, archived, a.After)
	return v, err
}

// pick are the notes of a card, a project and a type, when they are asked for.
func (r *brainReads) pick(a brainAsk, notes []*keptNote) []*keptNote {
	return slices.DeleteFunc(slices.Clone(notes), func(k *keptNote) bool {
		return len(a.Kinds) > 0 && !slices.Contains(a.Kinds, k.kind) || a.Card != "" && !r.onCard(k, a.Card) || a.Project != "" && !slices.Contains(r.projects[k.shelf], a.Project)
	})
}

// onCard says whether a note is among those of a card: the user's own, those of no project, or those of a project.
func (r *brainReads) onCard(k *keptNote, card string) bool {
	if card == placeMe || card == placeOthers {
		return r.placeOf(k.shelf, "").Place == card
	}
	return slices.Contains(r.projects[k.shelf], card)
}

// search are the notes that answer some words, the best first, and after them those that hold every piece of them
// inside a word, as one being typed does.
func (r *brainReads) search(in foundIn, words string) []*keptNote {
	scores := in.index.Scores(search.Query{Text: words})
	if u := r.utilities(); u.Weight > 0 {
		paths := make([]string, len(in.notes))
		for i, k := range in.notes {
			paths[i] = k.path
		}
		search.Nudge(scores, u.For(paths), u.Weight)
	}
	var out []*keptNote
	seen := map[*keptNote]bool{}
	for _, h := range search.Hits(scores) {
		out, seen[in.notes[h.I]] = append(out, in.notes[h.I]), true
	}
	pieces := strings.Fields(search.Fold(words))
	for i, k := range in.notes {
		if len(pieces) > 0 && !seen[k] && !slices.ContainsFunc(pieces, func(p string) bool { return !strings.Contains(in.folded[i], p) }) {
			out = append(out, k)
		}
	}
	return out
}

// utilities are what the search moves each note by, as the brain's own search does.
func (r *brainReads) utilities() search.Utilities {
	use := r.Config.Get().NoteUse
	if use.Weight() == 0 {
		return search.Utilities{}
	}
	return notemarks.Utilities(r.utility(), use)
}

// cards fills the cards of the page with these notes. Of a project, the only card is its own: those notes would be just
// some of the ones of another it shares a shelf with.
func (r *brainReads) cards(v *brainView, project string, notes []*keptNote) {
	cards := map[brainPlace]*brainCard{}
	for _, k := range notes {
		for _, p := range r.placesOf(k, project) {
			if cards[p] == nil {
				cards[p] = &brainCard{brainPlace: p}
			}
			cards[p].Notes++
			cards[p].Kinds.add(k.kind)
		}
	}
	order := []brainPlace{{Place: placeMe}}
	for _, p := range r.names {
		order = append(order, brainPlace{placeProject, p})
	}
	for _, p := range append(order, brainPlace{Place: placeOthers}) {
		if c := cards[p]; c != nil {
			c.About = r.about(p)
			v.Cards = append(v.Cards, *c)
		}
	}
}

// about are the subjects with most notes of the maps of a card's shelves, a subject of several counted once with all.
func (r *brainReads) about(p brainPlace) []string {
	shelves := map[string]bool{}
	for _, k := range r.live.notes {
		if p.Project != "" && slices.Contains(r.projects[k.shelf], p.Project) || p.Project == "" && r.placeOf(k.shelf, "") == p {
			shelves[k.shelf] = true
		}
	}
	notes := map[string]int{}
	var names []string
	for _, shelf := range slices.Sorted(maps.Keys(shelves)) {
		index := "projects/" + shelf + "/" + memory.Index
		if shelf == "me" {
			index = shelf + "/" + memory.Index
		}
		for _, t := range memory.Topics(string(r.sn.Files[index].Content)) {
			if _, ok := notes[t.Name]; !ok {
				names = append(names, t.Name)
			}
			notes[t.Name] += t.Notes
		}
	}
	slices.SortStableFunc(names, func(a, b string) int { return gocmp.Compare(notes[b], notes[a]) })
	return names[:min(len(names), brainAbout)]
}

// days fills the rows by their days, those after the one a.After names, which need not be there any more.
func (r *brainReads) days(v *brainView, a brainAsk, notes []*keptNote) error {
	v.Days = []brainDay{}
	dayOf := func(k *keptNote) string {
		if k.before {
			return ""
		}
		return dateOf(k.at, r.loc).Format(time.DateOnly)
	}
	all := map[string]int{}
	for _, k := range notes {
		all[dayOf(k)]++
	}
	if a.After != "" {
		spot, ok := spotOf(a.After)
		if !ok {
			return fmt.Errorf("%w: no rows after %q", errBrain, a.After)
		}
		notes = notes[slices.IndexFunc(append(slices.Clone(notes), nil), func(k *keptNote) bool { return k == nil || k.spot().compare(spot) > 0 }):]
	}
	for i, k := range notes {
		if i == a.Limit {
			v.Next = notes[i-1].spot().String()
			break
		}
		day := dayOf(k)
		if n := len(v.Days); n == 0 || v.Days[n-1].Day != day {
			v.Days = append(v.Days, brainDay{Day: day, Before: k.before, Notes: all[day]})
		}
		d := &v.Days[len(v.Days)-1]
		d.Rows = append(d.Rows, r.row(k, a.Project))
	}
	return nil
}

// rows are the first notes of a search, or those after some it gave, in the order it had them, with what to ask the
// following ones with.
func (r *brainReads) rows(a brainAsk, notes []*keptNote, after string) ([]brainRow, string, error) {
	rows, from, id := []brainRow{}, 0, ""
	if after != "" {
		var n string
		var ok bool
		var err error
		id, n, ok = strings.Cut(after, ".")
		if from, err = strconv.Atoi(n); !ok || err != nil || from < 0 {
			return nil, "", fmt.Errorf("%w: no rows after %q", errBrain, after)
		}
		if paths, kept := r.brainKept.find(id); kept {
			by := map[string]*keptNote{}
			for _, k := range notes {
				by[k.path] = k
			}
			notes = make([]*keptNote, len(paths))
			for i, p := range paths {
				notes[i] = by[p]
			}
		} else {
			// kamar no longer has the order it gave: the one of now is as good, and gets a name of its own.
			id = ""
		}
	}
	for ; from < len(notes) && len(rows) < a.Limit; from++ {
		if notes[from] != nil {
			rows = append(rows, r.row(notes[from], a.Project))
		}
	}
	if !slices.ContainsFunc(notes[min(from, len(notes)):], func(k *keptNote) bool { return k != nil }) {
		return rows, "", nil
	}
	if id == "" {
		id = r.brainKept.keep(notes)
	}
	return rows, fmt.Sprintf("%s.%d", id, from), nil
}

func (b *brainKept) find(id string) ([]string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	i := slices.IndexFunc(b.finds, func(f brainFind) bool { return f.id == id })
	if i < 0 {
		return nil, false
	}
	return b.finds[i].paths, true
}

func (b *brainKept) keep(notes []*keptNote) string {
	paths := make([]string, len(notes))
	for i, k := range notes {
		if k != nil {
			paths[i] = k.path
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.found == 0 {
		b.found = time.Now().UnixNano()
	}
	b.found++
	id := strconv.FormatInt(b.found, 36)
	b.finds = append(b.finds, brainFind{id, paths})
	b.finds = b.finds[max(0, len(b.finds)-brainFinds):]
	return id
}
