// Package web serves kamar's interface: the pages the desktop app, a phone and a browser show, built from ui/ into
// dist/ and kept in the binary when it is built with the webui tag.
package web

import (
	"bytes"
	_ "embed"
	"html"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

// policy is the Content-Security-Policy of the interface; the dev server of ui/ reads the same file.
//
//go:embed csp.txt
var policy string

// oldBase is where the interface was served while it took the place of the first one; links and installed apps of
// that time still use it.
const oldBase = "/next"

// Handler serves the interface at /, its page saying the version of kamar given, and sends what is under /next/ to the
// same page without it. Built without the interface, it serves a page that says how to build it.
func Handler(version string) http.Handler { return handler(dist(), version) }

func handler(files fs.FS, version string) http.Handler {
	if files == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(missing))
		})
	}
	mux := http.NewServeMux()
	mux.Handle("/", pages(files, version))
	// The path stays as it came, escaped, and starts with one slash alone, so that it names a page of kamar's.
	moved := func(w http.ResponseWriter, r *http.Request) {
		to := "/" + strings.TrimLeft(strings.TrimPrefix(r.URL.EscapedPath(), oldBase), "/")
		if r.URL.RawQuery != "" {
			to += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, to, http.StatusFound)
	}
	mux.HandleFunc(oldBase, moved)
	mux.HandleFunc(oldBase+"/", moved)
	return mux
}

// pages serves the files of the interface, and its page for any other path, so that its own links work when opened
// afresh. A file under assets/ that is not there is not found: a page of an earlier build asks for its own, and its
// import has to fail for it to load again.
func pages(files fs.FS, version string) http.Handler {
	server := http.FileServerFS(files)
	csp := strings.TrimSpace(policy)
	page := stamped(files, version)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", csp)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if info, err := fs.Stat(files, name); name == "" || name == "index.html" || err != nil || info.IsDir() {
			w.Header().Set("Cache-Control", "no-cache")
			if err != nil && strings.HasPrefix(name, "assets/") {
				http.NotFound(w, r)
				return
			}
			http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(page))
			return
		}
		if strings.HasPrefix(name, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		server.ServeHTTP(w, r)
	})
}

// stamped is the page of the interface saying the version of the kamar that serves it, whose files are those of the
// same build: the app compares it with the version kamar's events say, and loads again once kamar updated itself.
func stamped(files fs.FS, version string) []byte {
	page, err := fs.ReadFile(files, "index.html")
	if err != nil {
		return []byte(missing)
	}
	return bytes.Replace(page, []byte(`<meta name="kamar-version" content="dev" />`),
		[]byte(`<meta name="kamar-version" content="`+html.EscapeString(version)+`" />`), 1)
}

const missing = `<!doctype html><meta charset="utf-8"><title>kamar</title>
<body style="font:16px system-ui;max-width:36rem;margin:4rem auto;padding:0 1rem">
<h1>kamar</h1><p>This kamar was built without its interface. Build it with <code>make</code> in kamar's repository,
which builds ui/, and then kamar with the <code>webui</code> tag.</p></body>`
