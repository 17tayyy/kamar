package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/17tayyy/kamar/internal/chat"
)

// The files the user attaches to a message reach Claude Code with it, where it runs; kamar's server keeps a copy of
// each, in chat-attachments/<conversation>/<id>, for the apps to show in the thread until the conversation is closed, or left to read only when its computer went off.

// readSaid reads what the user says to a conversation: its text, and the files attached to it, as base64, up to what
// chat.attach_mb lets a message carry.
func (s *Server) readSaid(w http.ResponseWriter, r *http.Request, into any) error {
	limit := int64(s.chatConfig().AttachLimit())*4/3 + 1<<20
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(into); err != nil {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			return s.tooBig()
		}
		return fmt.Errorf("the request's JSON: %v", err)
	}
	return nil
}

func (s *Server) tooBig() error {
	return fmt.Errorf("the files of a message may take up to %d MB in all (chat.attach_mb in kamar.yaml)", s.chatConfig().AttachLimit()>>20)
}

// checkFiles readies the files attached to a message: each with a name to keep, and with its type as its bytes say
// when it claims to be an image, for Claude to be shown only true images.
func (s *Server) checkFiles(files []chat.Attachment) error {
	total := 0
	for i := range files {
		a := &files[i]
		total += len(a.Data)
		if len(a.Data) == 0 {
			return fmt.Errorf("%s is empty", a.Name)
		}
		a.Name = chat.SafeName(a.Name)
		a.Type = fileType(a.Type, a.Data)
	}
	if total > s.chatConfig().AttachLimit() {
		return s.tooBig()
	}
	return nil
}

// fileType is the type of a file attached: the image its bytes are, or the type the app said, if it says no image.
func fileType(said string, data []byte) string {
	sniffed, _, _ := strings.Cut(http.DetectContentType(data), ";")
	if strings.HasPrefix(sniffed, "image/") {
		return sniffed
	}
	said, _, _ = mime.ParseMediaType(said)
	if said == "" || strings.HasPrefix(said, "image/") {
		return sniffed
	}
	return clip(said, 100)
}

func (s *Server) attachmentsDir(id string) string {
	return filepath.Join(s.Data, "chat-attachments", id)
}

// keepFiles keeps a copy of the files attached to a message of the conversation id, and says how its events name them.
func (s *Server) keepFiles(id string, files []chat.Attachment) ([]chat.File, error) {
	if len(files) == 0 {
		return nil, nil
	}
	dir := s.attachmentsDir(id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	out := make([]chat.File, 0, len(files))
	for _, a := range files {
		fid := randomID() + "-" + a.Name
		if err := os.WriteFile(filepath.Join(dir, fid), a.Data, 0o600); err != nil {
			return nil, err
		}
		out = append(out, chat.File{ID: fid, Name: a.Name, Type: a.Type, Size: len(a.Data)})
	}
	return out, nil
}

// chatFile gives a file attached to a message of a conversation: an image to show, or anything else to download.
func (s *Server) chatFile(w http.ResponseWriter, r *http.Request) {
	id, fid := r.PathValue("id"), r.PathValue("file")
	if _, err := s.Store.GetChat(id); err != nil {
		chatFail(w, err)
		return
	}
	if fid == "" || fid != filepath.Base(fid) || strings.HasPrefix(fid, ".") {
		fail(w, http.StatusBadRequest, errors.New("no such file"))
		return
	}
	f, err := os.Open(filepath.Join(s.attachmentsDir(id), fid))
	if err != nil {
		fail(w, http.StatusNotFound, fmt.Errorf("conversation %s has no such file", id))
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		fail(w, http.StatusNotFound, fmt.Errorf("conversation %s has no such file", id))
		return
	}
	head := make([]byte, 512)
	n, _ := f.Read(head)
	if _, err := f.Seek(0, 0); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	ctype, _, _ := strings.Cut(http.DetectContentType(head[:n]), ";")
	_, name, _ := strings.Cut(fid, "-")
	if ctype == "image/png" || ctype == "image/jpeg" || ctype == "image/gif" || ctype == "image/webp" {
		w.Header().Set("Content-Type", ctype)
		w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": name}))
	} else if shown := shownInline(name, ctype); shown != "" && r.URL.Query().Get("inline") == "1" {
		// A file the agent showed, opened beside the thread: in the sandbox below, where no script of it runs.
		w.Header().Set("Content-Type", shown)
		w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": name}))
	} else {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if policy := filePolicy(w.Header().Get("Content-Type")); policy != "" {
		w.Header().Set("Content-Security-Policy", policy)
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeContent(w, r, "", info.ModTime(), f)
}

// dropFiles takes away the server's copies of the files attached to the conversation id, once it is closed.
func (s *Server) dropFiles(id string) {
	if err := os.RemoveAll(s.attachmentsDir(id)); err != nil {
		log.Printf("conversation %s: removing its files: %v", id, err)
	}
}

// filePolicy is what a file of the conversation may do, by the type it goes with. Nothing, but for an HTML page its own
// styles, fonts and images, in a sandbox where no script of it runs and it reaches nothing of kamar's; a PDF none, as the
// browser's viewer of PDFs shows nothing in a sandbox, and runs no script of the file with kamar's pages either.
func filePolicy(ctype string) string {
	switch ctype {
	case "application/pdf":
		return ""
	case "text/html; charset=utf-8":
		return "default-src 'none'; style-src 'unsafe-inline' data:; img-src data:; font-src data:; sandbox"
	}
	return "default-src 'none'; sandbox"
}

// shownInline is the type a file opens beside the thread with, as its name and its first bytes say: an HTML page, text
// or a PDF; empty for one that only downloads.
func shownInline(name, sniffed string) string {
	byName, _, _ := strings.Cut(mime.TypeByExtension(strings.ToLower(filepath.Ext(name))), ";")
	switch {
	case sniffed == "application/pdf" || byName == "application/pdf":
		return "application/pdf"
	case sniffed == "text/html" || byName == "text/html":
		return "text/html; charset=utf-8"
	case sniffed == "text/plain" || strings.HasPrefix(byName, "text/"):
		return "text/plain; charset=utf-8"
	}
	return ""
}
