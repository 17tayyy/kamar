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

func TestTheNewInterfaceIsAtNextAndTheOldOneEverywhereElse(t *testing.T) {
	file := func(text string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(text)} }
	h := handler(
		fstest.MapFS{"index.html": file("old page"), "assets/a.js": file("old script")},
		fstest.MapFS{"index.html": file("new page"), "assets/b.js": file("new script"), "theme.js": file("new theme")},
	)
	for _, c := range []struct{ path, body, cache string }{
		{"/", "old page", "no-cache"},
		{"/tasks/1", "old page", "no-cache"},
		{"/nextdoor", "old page", "no-cache"},
		{"/assets/a.js", "old script", "public, max-age=31536000, immutable"},
		{"/next/", "new page", "no-cache"},
		{"/next/chat/1", "new page", "no-cache"},
		{"/next/assets", "new page", "no-cache"},
		{"/next/theme.js", "new theme", "no-cache"},
		{"/next/assets/b.js", "new script", "public, max-age=31536000, immutable"},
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
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/next", nil))
	if w.Code < 300 || w.Code > 399 || w.Header().Get("Location") != "/next/" {
		t.Errorf("GET /next = %d to %q, want a redirect to /next/", w.Code, w.Header().Get("Location"))
	}
}
