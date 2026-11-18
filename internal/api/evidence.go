package api

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/17tayyy/kamar/internal/factory"
)

// evidencePath is where a file of a task's evidence is on this computer, from the request's path, or an error when
// the path names no round or no file that may be evidence.
func (s *Server) evidencePath(r *http.Request, id string) (string, int, error) {
	round, err := strconv.Atoi(r.PathValue("round"))
	name := r.PathValue("name")
	if err != nil || round < 1 || factory.EvidenceKind(name) == "" {
		return "", 0, errors.New("name a round and a png, jpg, webm, mp4, md or json file of it")
	}
	return filepath.Join(factory.EvidenceDir(s.Data, id, round), name), round, nil
}

// taskEvidence sends a file of the evidence a task's agent left when it tried its change, to a paired device only.
func (s *Server) taskEvidence(w http.ResponseWriter, r *http.Request) {
	t, err := s.Store.Get(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	path, _, err := s.evidencePath(r, t.ID)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		fail(w, http.StatusNotFound, fmt.Errorf("task %s has no such evidence", t.ID))
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		fail(w, http.StatusNotFound, fmt.Errorf("task %s has no such evidence", t.ID))
		return
	}
	ctype := map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webm": "video/webm",
		".mp4": "video/mp4", ".md": "text/plain; charset=utf-8", ".json": "application/json"}[strings.ToLower(filepath.Ext(path))]
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, "", info.ModTime(), f)
}

// putEvidence keeps a file of the evidence of a task a computer runs, once its trial ends, within what a file and the
// task may take.
func (s *Server) putEvidence(w http.ResponseWriter, r *http.Request) {
	t, ok := s.workTask(w, r)
	if !ok {
		return
	}
	if ct := r.Header.Get("Content-Type"); ct != "application/octet-stream" {
		fail(w, http.StatusUnsupportedMediaType, errors.New("send the file as application/octet-stream"))
		return
	}
	path, round, err := s.evidencePath(r, t.ID)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	left := factory.EvidenceLeft(s.Data, t.ID, round)
	kept, _ := factory.Evidence(filepath.Dir(path), factory.EvidenceTaskMax)
	for _, f := range kept {
		if f.Name != filepath.Base(path) {
			left -= f.Size
		}
	}
	limit := min(factory.EvidenceFileMax, max(left, 0))
	if r.ContentLength > limit {
		fail(w, http.StatusRequestEntityTooLarge, fmt.Errorf("%s takes more than the %d bytes task %s may still keep", filepath.Base(path), limit, t.ID))
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".upload-*")
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	defer os.Remove(tmp.Name())
	_, err = io.Copy(tmp, http.MaxBytesReader(w, r.Body, limit))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		fail(w, http.StatusRequestEntityTooLarge, fmt.Errorf("%s takes more than the %d bytes task %s may still keep", filepath.Base(path), limit, t.ID))
		return
	case err != nil:
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"kept": filepath.Base(path)})
}

// Address is where the user last opened kamar's pages from, kept in the data folder across restarts, or nothing
// before they ever did: what a pull request links its task's page with.
func (s *Server) Address() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.address == "" {
		s.address = SavedAddress(s.Data)
	}
	return s.address
}

// SavedAddress is where the user last opened the pages of the kamar whose data folder is data, or nothing.
func SavedAddress(data string) string {
	if data == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(data, "address"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

// reached remembers the address a page of kamar's was opened at, as its request came.
func (s *Server) reached(r *http.Request) {
	base := s.publicBase(r)
	if s.Address() == base {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.address = base
	if s.Data != "" {
		_ = os.WriteFile(filepath.Join(s.Data, "address"), []byte(base+"\n"), 0o600)
	}
}
