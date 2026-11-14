// Package web serves kamar's interface: the pages the desktop app, a phone and a browser show, built from web/ into
// dist/ and kept in the binary when it is built with the webui tag.
package web

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

const policy = "default-src 'self'; connect-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; " +
	"script-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'"

// Handler serves the interface: its files, and its page for any other path, so that its own links work when opened
// afresh. Built without it, it serves a page that says how to build it.
func Handler() http.Handler {
	files := dist()
	if files == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(missing))
		})
	}
	server := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", policy)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if info, err := fs.Stat(files, name); name == "" || err != nil || info.IsDir() {
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFileFS(w, r, files, "index.html")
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

const missing = `<!doctype html><meta charset="utf-8"><title>kamar</title>
<body style="font:16px system-ui;max-width:36rem;margin:4rem auto;padding:0 1rem">
<h1>kamar</h1><p>This kamar was built without its interface. Build it with <code>make</code> in kamar's repository,
which builds web/ and then kamar with the <code>webui</code> tag.</p></body>`
