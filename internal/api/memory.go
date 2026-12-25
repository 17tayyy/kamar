package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	pathpkg "path"
	"strconv"
	"strings"
	"time"

	wongmemory "github.com/17tayyy/wong/memory"
	"github.com/17tayyy/wong/memory/secrets"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/memory/noteuse"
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
	of, err := noteuse.Load(s.Store, use, time.Now())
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

func (s *Server) memoryNotes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	notes, err := s.brain().Typed(q.Get("shelf"), q.Get("archived") == "1", q.Get("q"))
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, notes)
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

// saidAt is, by path, the change with which the user corrected each note or had it forgotten, where it was and where it is.
func (s *Server) saidAt() (map[string]int64, error) {
	all, err := s.Store.NoteWords()
	out := map[string]int64{}
	for _, w := range all {
		out[w.Origin] = max(out[w.Origin], w.SaidSeq)
		out[w.Path] = max(out[w.Path], w.SaidSeq)
	}
	return out, err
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
	said, err := s.saidAt()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	out := []brainChangeView{}
	cursor := since
	for _, c := range changes {
		out = append(out, brainChangeView{Seq: c.Seq, Path: c.Path, Sha: c.Sha, Content: c.Content, Said: said[c.Path]})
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
	content, err := s.Store.BrainAs(q.Get("path"), q.Get("sha"))
	switch {
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, err)
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
	default:
		reply(w, http.StatusOK, map[string]any{"content": content})
	}
}

type brainUpload struct {
	Path    string `json:"path"`
	Base    string `json:"base"`
	Content []byte `json:"content"`
	Removed bool   `json:"removed"`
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
	pushed := make([]memory.Pushed, len(in.Uploads))
	for i, u := range in.Uploads {
		pushed[i] = memory.Pushed{Path: u.Path, Content: u.Content, Removed: u.Removed}
	}
	refused, err := s.brain().Refused(pushed)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	moved, err := s.movedBy(in.Uploads)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	results := make([]brainResult, len(in.Uploads))
	changed := false
	// put writes one of the files, and says how it went.
	put := func(i int) {
		u, res := in.Uploads[i], brainResult{Path: in.Uploads[i].Path}
		defer func() { results[i] = res }()
		var content []byte
		if !u.Removed {
			content = u.Content
			if content == nil {
				content = []byte{}
			}
		}
		to, follows := moved[i]
		switch {
		case follows && results[to].Error != "":
			// Gone without the file it moved to, the note would leave what the user said of it behind.
			res.Error = "it stays on kamar, with what the user said of it, until " + in.Uploads[to].Path + ", where it moved, can go up"
		case !synced(u.Path):
			res.Error = "kamar keeps no file at " + u.Path
		case len(content) > wongmemory.MaxFileSize:
			res.TooLarge = true
			res.Error = fmt.Sprintf("a file of up to %d bytes", wongmemory.MaxFileSize)
		case len(secrets.Scan(content)) > 0:
			res.Error = "it holds what looks like a secret: " + secrets.List(secrets.Scan(content))
		case refused[u.Path] != nil:
			res.Error = "it stays on this computer until it passes the brain's checks: " + refused[u.Path].Error()
		default:
			op := map[bool]string{true: "remove", false: "push"}[u.Removed]
			sha, err := s.Store.PutBrain(u.Path, content, u.Base, writer(r), op)
			switch {
			case errors.Is(err, store.ErrConflict):
				res.Conflict, res.Sha = true, sha
			case err != nil:
				res.Error = err.Error()
			default:
				res.Sha, changed = sha, true
			}
		}
	}
	for i := range in.Uploads {
		if _, follows := moved[i]; !follows {
			put(i)
		}
	}
	for from, to := range moved {
		put(from)
		if results[from].Error != "" || results[from].Conflict || results[to].Conflict {
			continue
		}
		if err := s.Store.MoveWords(in.Uploads[from].Path, in.Uploads[to].Path); err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
	}
	if changed {
		s.Hub.Publish(Event{Type: "changed"})
	}
	reply(w, http.StatusOK, map[string]any{"results": results})
}

// movedBy finds, among the files a computer pushes, the notes the user corrected that it moved: each it removed and the
// new one that is the same note, by its name, by what it says under another, or by its subject when both changed. What the
// user said of a note goes with it.
func (s *Server) movedBy(uploads []brainUpload) (map[int]int, error) {
	var gone, made []int
	said := map[int]*store.Words{}
	for i, u := range uploads {
		switch {
		case !memory.IsNote(u.Path):
		case u.Removed:
			w, err := s.Store.WordsOn(u.Path)
			if err != nil {
				return nil, err
			}
			if gone = append(gone, i); w != nil && w.Kind == store.Corrected {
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

// versionsOf are those by which to know a note a computer removed: the one it had and, once the user said w of it, those
// it has had since and the one from before, as the computer may have moved it before it had the last.
func (s *Server) versionsOf(gone brainUpload, w *store.Words) ([][]byte, error) {
	var out [][]byte
	had, err := s.Store.BrainAs(gone.Path, gone.Base)
	if err == nil {
		out = append(out, had)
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
