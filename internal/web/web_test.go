package web

import (
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestWithoutTheInterfaceItSaysHowToBuildIt(t *testing.T) {
	if dist() != nil {
		t.Skip("built with the interface")
	}
	w := httptest.NewRecorder()
	Handler().ServeHTTP(w, httptest.NewRequest("GET", "/strange", nil))
	if !strings.Contains(w.Body.String(), "webui") {
		t.Errorf("the page = %s", w.Body.String())
	}
}

func TestTheInterfaceIsAtTheRootWithItsPageForEveryAddress(t *testing.T) {
	file := func(text string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(text)} }
	h := handler(fstest.MapFS{"index.html": file("page"), "assets/a.js": file("script"), "sw.js": file("worker")})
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

func TestWhatWasUnderNextOpensTheSamePageAtTheRoot(t *testing.T) {
	h := handler(fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("page")}})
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
