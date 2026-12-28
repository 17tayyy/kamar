// Package attach takes the files the user attaches to what they write in kamar's apps, keeps them, and gives them back
// for the browser to show or download.
package attach

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// Attachment is a file the user attached, whole.
type Attachment struct {
	Name string `json:"name"`
	Type string `json:"type,omitempty"`
	Data []byte `json:"data"`
}

// File is an attachment once kept: what the apps show and fetch it by.
type File struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type,omitempty"`
	Size int    `json:"size"`
}

// TooBig is the error of files that take more than Limit bytes in all.
type TooBig struct{ Limit int }

func (e TooBig) Error() string {
	return fmt.Sprintf("the files may take up to %d MB in all", e.Limit>>20)
}

var (
	// ErrName is the error of asking for a file by what is no name Keep gives.
	ErrName = errors.New("no such file")
	// ErrNone is the error of asking for a file that is not kept.
	ErrNone = errors.New("the file is not kept")
)

// Read reads the JSON of a request that carries files, as base64, of up to limit bytes in all.
func Read(w http.ResponseWriter, r *http.Request, into any, limit int) error {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, int64(limit)*4/3+1<<20)).Decode(into); err != nil {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			return TooBig{limit}
		}
		return fmt.Errorf("the request's JSON: %v", err)
	}
	return nil
}

// Check readies files, of up to limit bytes in all: each with a name to keep, and with its type as its bytes say when it
// claims to be an image, for Claude to be shown only true images.
func Check(files []Attachment, limit int) error {
	total := 0
	for i := range files {
		a := &files[i]
		total += len(a.Data)
		if len(a.Data) == 0 {
			return fmt.Errorf("%s is empty", a.Name)
		}
		a.Name = SafeName(a.Name)
		a.Type = typeOf(a.Type, a.Data)
	}
	if total > limit {
		return TooBig{limit}
	}
	return nil
}

// typeOf is the type of a file attached: the image its bytes are, or the type the app said, if it says no image.
func typeOf(said string, data []byte) string {
	sniffed, _, _ := strings.Cut(http.DetectContentType(data), ";")
	if strings.HasPrefix(sniffed, "image/") {
		return sniffed
	}
	said, _, _ = mime.ParseMediaType(said)
	if said == "" || strings.HasPrefix(said, "image/") {
		return sniffed
	}
	if r := []rune(said); len(r) > 100 {
		return string(r[:99]) + "…"
	}
	return said
}

// Keep keeps files in dir, each by an id of its own.
func Keep(dir string, files []Attachment) ([]File, error) {
	if len(files) == 0 {
		return nil, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	out := make([]File, 0, len(files))
	for _, a := range files {
		b := make([]byte, 6)
		_, _ = rand.Read(b)
		id := hex.EncodeToString(b) + "-" + a.Name
		if err := os.WriteFile(filepath.Join(dir, id), a.Data, 0o600); err != nil {
			return nil, err
		}
		out = append(out, File{ID: id, Name: a.Name, Type: a.Type, Size: len(a.Data)})
	}
	return out, nil
}

// Serve answers with the file Keep kept in dir as id: an image to show, or anything else to download, but for what the
// browser can show when the request asks for it with inline=1. It answers nothing when it gives an error, which is
// ErrName or ErrNone when there is no such file.
func Serve(w http.ResponseWriter, r *http.Request, dir, id string) error {
	if id == "" || id != filepath.Base(id) || strings.HasPrefix(id, ".") {
		return ErrName
	}
	f, err := os.Open(filepath.Join(dir, id))
	if err != nil {
		return ErrNone
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return ErrNone
	}
	head := make([]byte, 512)
	n, _ := f.Read(head)
	if _, err := f.Seek(0, 0); err != nil {
		return err
	}
	ctype, _, _ := strings.Cut(http.DetectContentType(head[:n]), ";")
	_, name, _ := strings.Cut(id, "-")
	if IsImage(ctype) {
		w.Header().Set("Content-Type", ctype)
		w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": name}))
	} else if shown := OpensAs(name, ctype); shown != "" && r.URL.Query().Get("inline") == "1" {
		// Opened in kamar's own pages: in the sandbox below, where no script of it runs.
		w.Header().Set("Content-Type", shown)
		w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": name}))
	} else {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if policy := policyOf(w.Header().Get("Content-Type")); policy != "" {
		w.Header().Set("Content-Security-Policy", policy)
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeContent(w, r, "", info.ModTime(), f)
	return nil
}

// policyOf is what a file may do, by the type it goes with. Nothing, but for an HTML page its own styles, fonts and
// images, in a sandbox where no script of it runs and it reaches nothing of kamar's; a PDF none, as the browser's viewer
// of PDFs shows nothing in a sandbox, and runs no script of the file with kamar's pages either.
func policyOf(ctype string) string {
	switch ctype {
	case "application/pdf":
		return ""
	case "text/html; charset=utf-8":
		return "default-src 'none'; style-src 'unsafe-inline' data:; img-src data:; font-src data:; sandbox"
	}
	return "default-src 'none'; sandbox"
}

// IsImage says whether ctype is one of the images the browser and Claude are shown as such.
func IsImage(ctype string) bool {
	return ctype == "image/png" || ctype == "image/jpeg" || ctype == "image/gif" || ctype == "image/webp"
}

// OpensAs is the type a file opens with in the browser, as its name and the type its first bytes
// sniff as say: an image as itself, a PDF, an HTML page or text; empty for one that only downloads.
func OpensAs(name, sniffed string) string {
	byName, _, _ := strings.Cut(mime.TypeByExtension(strings.ToLower(filepath.Ext(name))), ";")
	switch {
	case IsImage(sniffed):
		return sniffed
	case sniffed == "application/pdf" || byName == "application/pdf":
		return "application/pdf"
	case sniffed == "text/html" || byName == "text/html":
		return "text/html; charset=utf-8"
	case sniffed == "text/plain" || strings.HasPrefix(byName, "text/"):
		return "text/plain; charset=utf-8"
	}
	return ""
}

// SafeName is a file's name the user gave as a name of one file in a folder: no folders, nothing hidden, and short.
func SafeName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == 0 || unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)
	name = strings.TrimLeft(strings.TrimSpace(name), ".")
	if r := []rune(name); len(r) > 100 {
		ext := filepath.Ext(name)
		if len([]rune(ext)) > 12 {
			ext = ""
		}
		name = string(r[:100-len([]rune(ext))]) + ext
	}
	if name == "" {
		name = "file"
	}
	return name
}
