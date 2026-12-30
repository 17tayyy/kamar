package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	pathpkg "path"
	"slices"
	"strconv"
	"strings"
	"time"

	wongmemory "github.com/17tayyy/wong/memory"
	"github.com/17tayyy/wong/memory/note"
	"github.com/17tayyy/wong/memory/noteuse"
	"github.com/17tayyy/wong/memory/secrets"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory"
	infront "github.com/17tayyy/kamar/internal/memory/lead"
	"github.com/17tayyy/kamar/internal/memory/notemarks"
	"github.com/17tayyy/kamar/internal/store"
)

// The brain's routes: its shelves and notes for the app, and its files for the user's computers, which keep a copy
// that Claude Code reads, and sync it.

func (s *Server) brain() memory.Brain {
	b := memory.Brain{Store: s.Store}
	if s.Config != nil {
		use := s.Config.Get().NoteUse
		b.Use = &use
	}
	return b
}

// utility is the utility of each note of the brain, by path, or none when it cannot be read.
func (s *Server) utility() map[string]*noteuse.Utility {
	var use config.NoteUse
	if s.Config != nil {
		use = s.Config.Get().NoteUse
	}
	of, err := notemarks.Load(s.Store, use, time.Now())
	if err != nil {
		return nil
	}
	return of
}

// writer is who writes to the brain: the name of the device that asks.
func writer(r *http.Request) string {
	if d, ok := r.Context().Value(deviceKey{}).(store.Device); ok {
		return d.Name
	}
	return "kamar"
}

func (s *Server) memoryShelves(w http.ResponseWriter, r *http.Request) {
	shelves, err := s.brain().Shelves()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"shelves": shelves})
}

// saidInFront is what the user said of each note they corrected, which goes in front of it until an agent writes it again.
func (s *Server) saidInFront() (map[string]string, error) {
	words, err := s.Store.NoteWords()
	if err != nil {
		return nil, err
	}
	said := map[string]string{}
	for _, w := range words {
		if w.Kind == store.Corrected && !w.Taught() {
			said[w.Path] = w.Said
		}
	}
	return said, nil
}

// foundNote is a note with its title as the app shows it, without what the user said of it in front.
type foundNote struct {
	memory.Summary
	Title string `json:"title"`
}

func (s *Server) memoryNotes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	notes, err := s.brain().Typed(q.Get("shelf"), q.Get("archived") == "1", q.Get("q"))
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	said, err := s.saidInFront()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	found := make([]foundNote, len(notes))
	for i, n := range notes {
		bare, _ := infront.Without(&note.Note{Name: n.Name, Description: n.Description}, said[n.Path])
		found[i] = foundNote{n, memory.TitleOf(bare)}
	}
	reply(w, http.StatusOK, found)
}

type versionView struct {
	Seq     int64     `json:"seq"`
	At      time.Time `json:"at"`
	Machine string    `json:"machine"`
	Op      string    `json:"op"`
	Removed bool      `json:"removed,omitempty"`
}

func (s *Server) memoryNote(w http.ResponseWriter, r *http.Request) {
	d, err := s.brain().Read(r.URL.Query().Get("path"))
	if errors.Is(err, store.ErrNotFound) {
		fail(w, http.StatusNotFound, err)
		return
	} else if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	versions := []versionView{}
	for _, v := range d.Versions {
		versions = append(versions, versionView{Seq: v.Seq, At: v.At, Machine: v.Machine, Op: v.Op, Removed: v.Sha == ""})
	}
	reply(w, http.StatusOK, map[string]any{"note": d, "versions": versions})
}

// saveNote writes a note: over the version it read, or, given a shelf and no path, as a new note there.
func (s *Server) saveNote(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path    string `json:"path"`
		Shelf   string `json:"shelf"`
		Content string `json:"content"`
		Base    string `json:"base"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	var p, sha string
	var err error
	if in.Path == "" {
		p, err = s.brain().Create(in.Shelf, []byte(in.Content), writer(r))
	} else {
		p = in.Path
		sha, err = s.brain().Save(in.Path, []byte(in.Content), in.Base, writer(r))
	}
	switch {
	case errors.Is(err, store.ErrConflict):
		fail(w, http.StatusConflict, errors.New("the note changed since you opened it: open it again"))
		return
	case err != nil:
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"path": p, "sha": sha})
}

func (s *Server) archiveNote(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path     string `json:"path"`
		Archived bool   `json:"archived"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	p, err := s.brain().Archive(in.Path, in.Archived, writer(r))
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"path": p})
}

func (s *Server) removeNote(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path string `json:"path"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := s.brain().Remove(in.Path, writer(r)); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"removed": in.Path})
}

func (s *Server) restoreNote(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Seq int64 `json:"seq"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if _, err := s.brain().Restore(in.Seq, writer(r)); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"restored": in.Seq})
}

// synced says whether a path of the brain travels between kamar and the user's computers: the shelves, the skills
// and the map of repositories to projects. A computer's own state, and the Linear token wong kept, stay on it.
func synced(p string) bool {
	if p == "" || strings.Contains(p, "..") || strings.HasPrefix(p, "/") || strings.Contains(p, "\\") || pathpkg.Clean(p) != p {
		return false
	}
	switch {
	case strings.HasPrefix(p, "me/"), strings.HasPrefix(p, "projects/"), strings.HasPrefix(p, "skills/"):
		return true
	case p == "remotes.yaml":
		return true
	}
	return false
}

type brainChangeView struct {
	Seq     int64  `json:"seq"`
	Path    string `json:"path"`
	Sha     string `json:"sha"`
	Content []byte `json:"content,omitempty"`
	// Said is the change with which the user corrected the note or had it forgotten, if they did: a computer that did not
	// have it yet takes kamar's version over its own.
	Said int64 `json:"said,omitempty"`
}

// saidAt tells the change with which the user corrected the note a path has, or had it forgotten, where it was and where it
// is, or 0; and of a path with no note any more, that of the note it had for who knew the brain up to since, wherever it
// went before they spoke of it.
func (s *Server) saidAt(since int64) (func(c store.BrainChange) int64, error) {
	all, err := s.Store.NoteWords()
	at := map[string]int64{}
	for _, w := range all {
		at[w.Origin] = max(at[w.Origin], w.SaidSeq)
		at[w.Path] = max(at[w.Path], w.SaidSeq)
	}
	var trail *memory.Trail
	return func(c store.BrainChange) int64 {
		if at[c.Path] != 0 || len(all) == 0 || c.Sha != "" || !memory.IsNote(c.Path) {
			return at[c.Path]
		}
		if trail == nil {
			tr, err := s.trail()
			if err != nil {
				log.Printf("reading the brain for a computer that syncs: %v", err)
				return 0
			}
			trail = &tr
		}
		if w := trail.Knew(all, c.Path, since); w != nil {
			return w.SaidSeq
		}
		return 0
	}, err
}

func (s *Server) trail() (memory.Trail, error) {
	sn, err := s.brain().Snapshot()
	if err != nil {
		return memory.Trail{}, err
	}
	return s.brain().Trail(sn), nil
}

// brainChanges gives a computer the latest version of each file changed after since, a page at a time.
func (s *Server) brainChanges(w http.ResponseWriter, r *http.Request) {
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	const page = 500
	changes, err := s.Store.BrainChanges(since, page)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	said, err := s.saidAt(since)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	out := []brainChangeView{}
	cursor := since
	for _, c := range changes {
		out = append(out, brainChangeView{Seq: c.Seq, Path: c.Path, Sha: c.Sha, Content: c.Content, Said: said(c)})
		cursor = c.Seq
	}
	if len(changes) < page {
		if c, err := s.Store.BrainCursor(); err == nil && c > cursor {
			cursor = c
		}
	}
	reply(w, http.StatusOK, map[string]any{"cursor": cursor, "more": len(changes) == page, "changes": out})
}

// brainVersion gives a computer what a file of the brain said at a version it had, to know the file by it once it moved.
func (s *Server) brainVersion(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	c, err := s.Store.BrainAs(q.Get("path"), q.Get("sha"))
	switch {
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, err)
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
	default:
		reply(w, http.StatusOK, map[string]any{"content": c.Content})
	}
}

type brainUpload struct {
	Path    string `json:"path"`
	Base    string `json:"base"`
	Content []byte `json:"content"`
	Removed bool   `json:"removed"`
}

// write is the file as the store writes it, without content when it was removed.
func (u brainUpload) write() store.BrainWrite {
	w := store.BrainWrite{Path: u.Path, Base: u.Base}
	if !u.Removed {
		w.Content = append([]byte{}, u.Content...)
	}
	return w
}

type brainResult struct {
	Path     string `json:"path"`
	Sha      string `json:"sha,omitempty"`
	Conflict bool   `json:"conflict,omitempty"`
	TooLarge bool   `json:"too_large,omitempty"`
	Error    string `json:"error,omitempty"`
}

// brainPush takes what a computer changed in its copy of the brain, each file over the version it last had; a file
// that changed here since comes back as a conflict, for the computer to keep both.
func (s *Server) brainPush(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Uploads []brainUpload `json:"uploads"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<20)).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, fmt.Errorf("the request's JSON: %v", err))
		return
	}
	moved, err := s.movedBy(in.Uploads)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	refused, err := s.refusedOf(in.Uploads, moved)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	results := make([]brainResult, len(in.Uploads))
	changed := false
	// The notes that moved go first. waiting has the one that does not go up by the shelf it left and the one it went to.
	pairs, waiting := map[int]bool{}, map[string]string{}
	for from, to := range moved {
		pairs[from], pairs[to] = true, true
		gone, made := in.Uploads[from], in.Uploads[to]
		left, res := brainResult{Path: gone.Path}, checked(made, refused)
		if res.Error == "" {
			stale, err := s.Store.PutMoved(made.write(), gone.write(), writer(r))
			switch {
			case err != nil:
				res.Error = err.Error()
			case slices.Contains(stale, gone.Path):
				// It moved a version that is not kamar's any more. Its next pull settles the two, with what the user said of the
				// note since when this computer did not know it.
				left.Conflict = true
				res.Error = "it waits for the next sync: it was " + gone.Path + ", which the user corrected or had forgotten, and which changed on kamar since"
			case len(stale) > 0:
				res.Conflict = true
			default:
				res.Sha, changed = store.Sha(made.Content), true
			}
		}
		if !left.Conflict && (res.Error != "" || res.Conflict) {
			// Gone without the file it moved to, the note would leave what the user said of it behind.
			if f, err := s.Store.BrainFile(gone.Path); errors.Is(err, store.ErrNotFound) || err == nil && f.Sha != gone.Base {
				left.Conflict = true
			} else {
				left.Error = "it stays on kamar, with what the user said of it, until " + made.Path + ", where it moved, can go up"
			}
		}
		if left.Conflict || left.Error != "" {
			waiting[pathpkg.Dir(gone.Path)], waiting[pathpkg.Dir(made.Path)] = made.Path, made.Path
		}
		results[from], results[to] = left, res
	}
	for i, u := range in.Uploads {
		if pairs[i] {
			continue
		}
		res := checked(u, refused)
		if note := waiting[pathpkg.Dir(u.Path)]; res.Error == "" && note != "" && pathpkg.Base(u.Path) == memory.Index {
			// The index of the computer has the note where it moved it, which kamar does not.
			res.Error = "it waits for the next sync, as " + note + " does"
		}
		if res.Error == "" {
			op := map[bool]string{true: "remove", false: "push"}[u.Removed]
			sha, err := s.Store.PutBrain(u.Path, u.write().Content, u.Base, writer(r), op)
			switch {
			case errors.Is(err, store.ErrConflict):
				res.Conflict, res.Sha = true, sha
			case err != nil:
				res.Error = err.Error()
			default:
				res.Sha, changed = sha, true
			}
		}
		results[i] = res
	}
	if changed {
		s.Hub.Publish(Event{Type: "changed"})
	}
	reply(w, http.StatusOK, map[string]any{"results": results})
}

// checked says how a file a computer pushes goes before it is written: with why it is not, when it is not. refused are the
// notes that do not pass the brain's checks.
func checked(u brainUpload, refused map[string]error) brainResult {
	res := brainResult{Path: u.Path}
	switch found := secrets.Scan(u.Content); {
	case !synced(u.Path):
		res.Error = "kamar keeps no file at " + u.Path
	case u.Removed:
	case len(u.Content) > wongmemory.MaxFileSize:
		res.TooLarge = true
		res.Error = fmt.Sprintf("a file of up to %d bytes", wongmemory.MaxFileSize)
	case len(found) > 0:
		res.Error = "it holds what looks like a secret: " + secrets.List(found)
	case refused[u.Path] != nil:
		res.Error = "it stays on this computer until it passes the brain's checks: " + refused[u.Path].Error()
	}
	return res
}

// refusedOf says why the brain's checks refuse each note of a push that they do. A note of moved that cannot go up now,
// with the file it moved to, stays out of the brain the others are checked against: none goes up with a link to a note
// that waits, and those that moved wait for one another too.
func (s *Server) refusedOf(uploads []brainUpload, moved map[int]int) (map[string]error, error) {
	waits, why := map[int]bool{}, map[string]error{}
	// Those moved from a version that is not kamar's any more wait whatever the checks say, and come out first.
	for first := true; ; first = false {
		var going []memory.Pushed
		for i, u := range uploads {
			if !waits[i] {
				going = append(going, memory.Pushed{Path: u.Path, Content: u.Content, Removed: u.Removed})
			}
		}
		refused, err := s.brain().Refused(going)
		if err != nil {
			return nil, err
		}
		settled := !first || len(moved) == 0
		for from, to := range moved {
			if waits[from] {
				continue
			}
			gone, made := uploads[from], uploads[to]
			goes := checked(made, refused).Error == ""
			if first {
				if goes, err = s.unchanged(gone, made); err != nil {
					return nil, err
				}
			}
			if goes {
				continue
			}
			waits[from], waits[to], settled = true, true, false
			if refused[made.Path] != nil {
				why[made.Path] = refused[made.Path]
			}
		}
		if settled {
			maps.Copy(refused, why)
			return refused, nil
		}
	}
}

// unchanged says whether kamar still has the version of a note that a computer moved, and nothing else where it moved it.
func (s *Server) unchanged(gone, made brainUpload) (bool, error) {
	f, err := s.Store.BrainFile(gone.Path)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	} else if err != nil {
		return false, err
	} else if f.Sha != gone.Base {
		return false, nil
	}
	f, err = s.Store.BrainFile(made.Path)
	if errors.Is(err, store.ErrNotFound) {
		return true, nil
	}
	return err == nil && f.Sha == store.Sha(made.Content), err
}

// movedBy finds, among the files a computer pushes, the notes the user corrected, or had forgotten, that it moved: each it
// removed and the new one that is the same note, by its name, by what it says under another, or by its subject when both
// changed. What the user said of a note goes with it.
func (s *Server) movedBy(uploads []brainUpload) (map[int]int, error) {
	var gone, made []int
	said := map[int]*store.Words{}
	for i, u := range uploads {
		switch {
		case !memory.IsNote(u.Path):
		case u.Removed:
			w, err := s.saidOf(u)
			if err != nil {
				return nil, err
			}
			if gone = append(gone, i); w != nil {
				said[i] = w
			}
		case u.Base == "":
			made = append(made, i)
		}
	}
	if len(said) == 0 || len(made) == 0 {
		return nil, nil
	}
	was := map[int][][]byte{}
	for _, i := range gone {
		var err error
		if was[i], err = s.versionsOf(uploads[i], said[i]); err != nil {
			return nil, err
		}
	}
	// Each file it made is the removed note it is most like, and the words of one go to the file most like it.
	to, most := map[int]int{}, map[int]float64{}
	for _, m := range made {
		from, best := -1, 0.0
		for _, i := range gone {
			if like := memory.Alike(uploads[m].Path, uploads[m].Content, uploads[i].Path, uploads[i].Base, was[i]...); like > best {
				from, best = i, like
			}
		}
		if from >= 0 && best > most[from] {
			to[from], most[from] = m, best
		}
	}
	maps.DeleteFunc(to, func(from, _ int) bool { return said[from] == nil })
	return to, nil
}

// saidOf is what the user said of a note a computer removed, wherever it is now when it is not where that computer had it;
// nil when they said nothing.
func (s *Server) saidOf(gone brainUpload) (*store.Words, error) {
	f, err := s.Store.BrainFile(gone.Path)
	if err == nil && f.Sha == gone.Base {
		return s.Store.WordsOn(gone.Path)
	} else if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	all, err := s.Store.NoteWords()
	if err != nil || len(all) == 0 {
		return nil, err
	}
	had, err := s.Store.BrainAs(gone.Path, gone.Base)
	if errors.Is(err, store.ErrNotFound) {
		return s.Store.WordsOn(gone.Path)
	} else if err != nil {
		return nil, err
	}
	trail, err := s.trail()
	if err != nil {
		return nil, err
	}
	return trail.Knew(all, gone.Path, had.Seq), nil
}

// versionsOf are those by which to know a note a computer removed: the one it had and, once the user said w of it, those
// it has had since and the one from before, as the computer may have moved it before it had the last.
func (s *Server) versionsOf(gone brainUpload, w *store.Words) ([][]byte, error) {
	var out [][]byte
	had, err := s.Store.BrainAs(gone.Path, gone.Base)
	if err == nil {
		out = append(out, had.Content)
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	if w == nil {
		return out, nil
	}
	const most = 20
	vs, err := s.Store.BrainVersions(gone.Path, most)
	if err != nil {
		return nil, err
	}
	for _, v := range vs {
		if v.Sha != "" && v.Sha != gone.Base && v.Seq >= w.SaidSeq {
			out = append(out, v.Content)
		}
	}
	return append(out, w.Before), nil
}
