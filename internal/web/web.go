// Package web serves kamar's interface: the pages the desktop app, a phone and a browser show, built from web/ into
// dist/ and kept in the binary when it is built with the webui tag; and, at /next/, the one that will replace it,
// built from ui/ into next/.
package web

import (
	_ "embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// policy is the Content-Security-Policy of both interfaces; the dev server of ui/ reads the same file.
//
//go:embed csp.txt
var policy string

// nextBase is where the new interface, built from ui/ into next/, is served until it takes the place of web/.
const nextBase = "/next/"

// Handler serves the interface at /, and the new one at /next/. Built without them, it serves a page that says how to
// build them.
func Handler() http.Handler { return handler(dist(), next()) }

func handler(old, new fs.FS) http.Handler {
	if old == nil || new == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(missing))
		})
	}
	mux := http.NewServeMux()
	mux.Handle("/", pages(old))
	mux.Handle(nextBase, http.StripPrefix(strings.TrimSuffix(nextBase, "/"), pages(new)))
	return mux
}

// pages serves the files of an interface, and its page for any other path, so that its own links work when opened
// afresh.
func pages(files fs.FS) http.Handler {
	server := http.FileServerFS(files)
	csp := strings.TrimSpace(policy)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", csp)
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
which builds web/ and ui/, and then kamar with the <code>webui</code> tag.</p></body>`
