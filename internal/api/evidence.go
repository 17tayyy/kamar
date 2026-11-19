package api

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
)

// evidencePath is where a file of a task's evidence is on this computer, from the request's path, or an error when
// the path names no round or no file that may be evidence.
func (s *Server) evidencePath(r *http.Request, id string) (string, int, error) {
	round, err := strconv.Atoi(r.PathValue("round"))
	name := r.PathValue("name")
	if err != nil || round < 1 || !factory.EvidenceName(name) {
		return "", 0, errors.New("name a round and a file of it, of letters, digits, dots, dashes and underscores")
	}
	return filepath.Join(factory.EvidenceDir(s.Data, id, round), name), round, nil
}

// taskEvidence sends a file of the evidence a task's agent left when it tried its change, to a paired device only:
// its images and videos as such, and any other file, which kamar kept because it is text, as plain text, never as a
// page or a script the browser may run, html and svg included.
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
	ctype, ok := map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webm": "video/webm",
		".mp4": "video/mp4"}[strings.ToLower(filepath.Ext(path))]
	if !ok {
		ctype = "text/plain; charset=utf-8"
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, "", info.ModTime(), f)
}

// putEvidence keeps a file of the evidence of a task a computer runs, once its trial ends, within what a file and the
// task may take, when it is an image, a video or text.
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
	if factory.MediaKind(path) == "" {
		f, err := os.Open(tmp.Name())
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		kind := factory.EvidenceKind(filepath.Base(path), f)
		f.Close()
		if kind == "" {
			fail(w, http.StatusUnprocessableEntity, fmt.Errorf("%s is binary, and kamar keeps only images (png, jpg), videos (webm, mp4) and text files", filepath.Base(path)))
			return
		}
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"kept": filepath.Base(path)})
}

// Address is where the user opens kamar, which pull requests link their tasks' pages with: kamar.yaml's address,
// or else the first public one a page of kamar's was opened at, or nothing.
func (s *Server) Address() string {
	if s.Config != nil {
		if a := s.Config.Get().Address; a != "" {
			return strings.TrimRight(a, "/")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.address == "" {
		s.address = SavedAddress(s.Data)
	}
	return s.address
}

// PublicAddress is Address for the kamar whose settings are cfg and whose data folder is data, without its server.
func PublicAddress(cfg *config.Live, data string) string {
	if cfg != nil {
		if a := cfg.Get().Address; a != "" {
			return strings.TrimRight(a, "/")
		}
	}
	return SavedAddress(data)
}

// SavedAddress is the public address a page of the kamar whose data folder is data was first opened at, or nothing.
func SavedAddress(data string) string {
	if data == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(data, "address"))
	if a := strings.TrimSpace(string(raw)); err == nil && Public(a) {
		return a
	}
	return ""
}

// reached keeps the address a page of kamar's was opened at, when kamar.yaml names none and none is kept yet, and it
// is one others could reach too: not this machine nor an address of a private network.
func (s *Server) reached(r *http.Request) {
	if s.Config != nil && s.Config.Get().Address != "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.address == "" {
		s.address = SavedAddress(s.Data)
	}
	if s.address != "" {
		return
	}
	base := s.publicBase(r)
	if !Public(base) {
		return
	}
	s.address = base
	if s.Data != "" {
		_ = os.WriteFile(filepath.Join(s.Data, "address"), []byte(base+"\n"), 0o600)
	}
}

// cgnat holds the shared addresses carriers and Tailscale hand out, which reach no one outside their network.
var cgnat = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

// Public says whether address names a host others could reach kamar at: not this machine, not an address of a
// private network, not a name only a local network knows.
func Public(address string) bool {
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if ip := net.ParseIP(host); ip != nil {
		return !ip.IsLoopback() && !ip.IsPrivate() && !ip.IsLinkLocalUnicast() && !ip.IsUnspecified() && !cgnat.Contains(ip)
	}
	if !strings.Contains(host, ".") || host == "localhost" {
		return false
	}
	for _, local := range []string{".localhost", ".local", ".internal", ".lan", ".home", ".arpa", ".localdomain"} {
		if strings.HasSuffix(host, local) {
			return false
		}
	}
	return true
}
