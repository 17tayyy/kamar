package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/memory/hook"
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
	ways := []string{hook.ViaPrompt, hook.ViaFile, hook.ViaSearch, hook.ViaIndex, hook.ViaOther}
	var keep []store.NoteRead
	for _, rd := range in.Reads {
		if !memory.IsNote(rd.Path) || !slices.Contains(ways, rd.Via) {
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
