package web

import (
	"io/fs"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

func TestWithoutTheInterfaceItSaysHowToBuildIt(t *testing.T) {
	if dist() != nil {
		t.Skip("built with the interface")
	}
	w := httptest.NewRecorder()
	Handler("v1").ServeHTTP(w, httptest.NewRequest("GET", "/strange", nil))
	if !strings.Contains(w.Body.String(), "webui") {
		t.Errorf("the page = %s", w.Body.String())
	}
}

func TestTheInterfaceIsAtTheRootWithItsPageForEveryAddress(t *testing.T) {
	file := func(text string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(text)} }
	h := handler(fstest.MapFS{"index.html": file("page"), "assets/a.js": file("script"), "sw.js": file("worker")}, "v1")
	for _, c := range []struct{ path, body, cache string }{
		{"/", "page", "no-cache"},
		// The address of a task that pull requests link to, and those of notifications.
		{"/tasks/1a2b3c4d", "page", "no-cache"},
		{"/pulls/acme/api/3", "page", "no-cache"},
		{"/nextdoor", "page", "no-cache"},
		{"/assets", "page", "no-cache"},
		{"/sw.js", "worker", "no-cache"},
		{"/assets/a.js", "script", "public, max-age=31536000, immutable"},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", c.path, nil))
		if w.Code != 200 || w.Body.String() != c.body {
			t.Errorf("GET %s = %d %q, want %q", c.path, w.Code, w.Body.String(), c.body)
		}
		if got := w.Header().Get("Cache-Control"); got != c.cache {
			t.Errorf("GET %s: Cache-Control = %q, want %q", c.path, got, c.cache)
		}
		csp := w.Header().Get("Content-Security-Policy")
		if !strings.Contains(csp, "script-src 'self';") || strings.ContainsAny(csp, "\r\n") {
			t.Errorf("GET %s: Content-Security-Policy = %q", c.path, csp)
		}
	}
}

// The page says the version of the kamar that serves it, whose files are those of the same build: the app compares it
// with the one kamar's events say, to load again once kamar updated itself.
func TestThePageSaysTheVersionOfTheKamarThatServesIt(t *testing.T) {
	page := `<head><meta name="kamar-version" content="dev" /></head>`
	h := handler(fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte(page)}}, `v1.2"<x>`)
	for _, p := range []string{"/", "/tasks/1a2b", "/index.html"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		if want := `<meta name="kamar-version" content="v1.2&#34;&lt;x&gt;" />`; w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Errorf("GET %s = %d %q, want it to say %s", p, w.Code, w.Body.String(), want)
		}
		if got := w.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
			t.Errorf("GET %s: Content-Type = %q", p, got)
		}
	}
}

// A page loaded before kamar updated itself asks for the files of its own build, which the new one does not have: it
// has to fail to load them, so that the app loads again, rather than take the page for a script.
func TestAFileOfTheInterfaceThatIsNotThereIsNotFound(t *testing.T) {
	h := handler(fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("page")}, "assets/TaskPage-new.js": &fstest.MapFile{Data: []byte("script")}}, "v1")
	for _, p := range []string{"/assets/TaskPage-old.js", "/assets/old/index.css"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		if w.Code != 404 || w.Body.String() == "page" {
			t.Errorf("GET %s = %d %q, want 404", p, w.Code, w.Body.String())
		}
		if got := w.Header().Get("Cache-Control"); got != "no-cache" {
			t.Errorf("GET %s: Cache-Control = %q, want no-cache", p, got)
		}
	}
}

func TestWhatWasUnderNextOpensTheSamePageAtTheRoot(t *testing.T) {
	h := handler(fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("page")}}, "v1")
	for path, want := range map[string]string{
		"/next":                                  "/",
		"/next/":                                 "/",
		"/next/tasks/1a2b?tab=proofs":            "/tasks/1a2b?tab=proofs",
		"/next/pages/p1":                         "/pages/p1",
		"/next/settings/github?github=connected": "/settings/github?github=connected",
		"/next/sw.js":                            "/sw.js",
		"/next/a%20b%3Fc":                        "/a%20b%3Fc",
		// Never to another site.
		"/next//evil.example/x":  "/evil.example/x",
		"/next/%5Cevil.example/": "/%5Cevil.example/",
	} {
		// The redirects it takes, as a browser would, until it leaves /next.
		at, code := path, 0
		for range 3 {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", at, nil))
			if code = w.Code; code < 300 || code > 399 {
				break
			}
			if at = w.Header().Get("Location"); at != oldBase && !strings.HasPrefix(at, oldBase+"/") {
				break
			}
		}
		if code != 302 || at != want {
			t.Errorf("GET %s = %d to %q, want a redirect to %q", path, code, at, want)
		}
	}
}

// The service worker keeps on a device the files of the build kamar serves: it says another one for another version, for
// other files of the same version and for a page of its own, and a kamar without a version has nothing kept.
func TestTheServiceWorkerSaysTheVersionAndTheFilesItKeeps(t *testing.T) {
	read := func(name string) string {
		data, err := os.ReadFile("../../ui/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	source := read("public/sw.js")
	build := func(more map[string]string) fs.FS {
		files := fstest.MapFS{}
		for name, text := range map[string]string{"index.html": read("index.html"), "sw.js": source, "theme.js": "theme", "assets/TaskPage-1.js": "task"} {
			files[name] = &fstest.MapFile{Data: []byte(text)}
		}
		for name, text := range more {
			files[name] = &fstest.MapFile{Data: []byte(text)}
		}
		return files
	}
	get := func(files fs.FS, version, path string) string {
		w := httptest.NewRecorder()
		handler(files, version).ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-cache" {
			t.Errorf("GET %s = %d, Cache-Control %q", path, w.Code, w.Header().Get("Cache-Control"))
		}
		if got := w.Header().Get("Content-Type"); path == "/sw.js" && !strings.HasPrefix(got, "text/javascript") {
			t.Errorf("GET %s: Content-Type = %q", path, got)
		}
		return w.Body.String()
	}

	worker := get(build(nil), "v1", "/sw.js")
	if !strings.Contains(worker, `"files":["/assets/TaskPage-1.js","/theme.js"],"version":"v1"}`) {
		t.Errorf("the service worker does not say its version and files:\n%.900s", worker)
	}
	if get(build(nil), "v1", "/sw.js") != worker {
		t.Error("the same build says another service worker each time")
	}
	seen := map[string]string{worker: "v1"}
	for what, other := range map[string]string{
		"another version":             get(build(nil), "v2", "/sw.js"),
		"another file":                get(build(map[string]string{"assets/New-1.js": "new"}), "v1", "/sw.js"),
		"a file with other contents":  get(build(map[string]string{"theme.js": "other"}), "v1", "/sw.js"),
		"a page that is not the same": get(build(map[string]string{"index.html": "other"}), "v1", "/sw.js"),
	} {
		if was, ok := seen[other]; ok {
			t.Errorf("%s has the service worker of %s", what, was)
		}
		seen[other] = what
	}

	// The page is of the build the service worker says, which is how it knows it.
	_, rest, _ := strings.Cut(worker, `"build":"`)
	id, _, _ := strings.Cut(rest, `"`)
	page := get(build(nil), "v1", "/")
	if id == "" || !strings.Contains(page, `<meta name="kamar-build" content="`+id+`" />`) || !strings.Contains(page, `<meta name="kamar-version" content="v1" />`) {
		t.Errorf("the page is not of the build %q", id)
	}

	if got := get(build(nil), "dev", "/sw.js"); got != source {
		t.Errorf("a kamar without a version says what to keep:\n%.900s", got)
	}
}
