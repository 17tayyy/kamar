package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory/hook"
	"github.com/17tayyy/kamar/internal/memory/noteuse"
	"github.com/17tayyy/kamar/internal/store"
)

// noteReads keeps the notes of the brain a session of the user read, with how each had reached it: only their paths,
// never what the session said.
func (s *Server) noteReads(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reads []hook.Read `json:"reads"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, fmt.Errorf("the request's JSON: %v", err))
		return
	}
	var keep []store.NoteRead
	for _, rd := range in.Reads {
		if !rd.Valid() {
			continue
		}
		at := rd.At
		if at.IsZero() || at.After(time.Now()) {
			at = time.Now().UTC()
		}
		keep = append(keep, store.NoteRead{At: at, Path: rd.Path, Via: rd.Via, Prompted: rd.Prompted})
	}
	if err := s.Store.AddNoteReads(keep); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]int{"kept": len(keep)})
}

// noteUtility is the utility of the notes of the brain, for a computer's search to move them by and its check to name
// those that confuse: only paths and figures, and why a note confused a task.
func (s *Server) noteUtility(w http.ResponseWriter, r *http.Request) {
	var use config.NoteUse
	if s.Config != nil {
		use = s.Config.Get().NoteUse
	}
	of, err := noteuse.Load(s.Store, use, time.Now())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, noteuse.Utilities(of, use))
}
