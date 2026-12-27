package connect

import (
	"html"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/app/words"
)

func get(t *testing.T, h http.Handler, path string) string {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("%s gives %d", path, w.Code)
	}
	return w.Body.String()
}

func at(server string) func() string { return func() string { return server } }

func TestThePageIsInTheLanguageOfTheApp(t *testing.T) {
	for _, l := range []words.Lang{words.English, words.Spanish} {
		page := html.UnescapeString(get(t, Handler(l, at("http://127.0.0.1:7473"), nil), "/"))
		if !strings.Contains(page, `<html lang="`+string(l)+`">`) || !strings.Contains(page, `value="http://127.0.0.1:7473"`) {
			t.Errorf("%s: the page does not say its language or its server", l)
		}
		lead, _, _ := strings.Cut(l.Say(words.ConnectLead), "{command}")
		for _, want := range []string{l.Say(words.ConnectTitle), lead, l.Say(words.ConnectAddress), l.Say(words.Connect), l.Say(words.Connecting), l.Say(words.AppSilent),
			l.Say(words.NotAnAddress), l.Say(words.NoAnswer), l.Say(words.NotKamar)} {
			// The words of the script are escaped as JavaScript has them.
			if !strings.Contains(page, want) && !strings.Contains(page, strings.ReplaceAll(want, "/", `\/`)) {
				t.Errorf("%s: the page does not say %q", l, want)
			}
		}
	}
}

func TestTheServerIsWrittenAsText(t *testing.T) {
	page := get(t, Handler(words.English, at(`http://a"><script>alert(1)</script>`), nil), "/")
	if strings.Contains(page, "<script>alert") {
		t.Error("the address the app keeps can run code in the page")
	}
}

func TestTheAppTellsWhatIsWrongWithAnAddress(t *testing.T) {
	kamar := func(status int) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/me" {
				t.Errorf("asks for %s", r.URL.Path)
			}
			w.WriteHeader(status)
		}))
		t.Cleanup(s.Close)
		return s.URL
	}
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	open, paired, other := kamar(http.StatusUnauthorized), kamar(http.StatusOK), kamar(http.StatusBadGateway)
	for _, c := range []struct{ written, body, connected string }{
		{"", `{"error":"address"}`, ""},
		{"ftp://computer", `{"error":"address"}`, ""},
		{"http://", `{"error":"address"}`, ""},
		{"http://a b", `{"error":"address"}`, ""},
		{gone.URL, `{"error":"silent","server":"` + gone.URL + `"}`, ""},
		{other, `{"error":"other","server":"` + other + `","status":502}`, ""},
		{open, `{"server":"` + open + `"}`, open},
		{" " + strings.TrimPrefix(paired, "http://") + "/ ", `{"server":"` + paired + `"}`, paired},
	} {
		connected := ""
		h := Handler(words.English, at(""), func(server string) { connected = server })
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/shell/connect", strings.NewReader(`{"server":"`+c.written+`"}`)))
		if got := strings.TrimSpace(w.Body.String()); got != c.body || connected != c.connected || (w.Code == http.StatusOK) != (c.connected != "") {
			t.Errorf("%q: %d %s, connected to %q", c.written, w.Code, got, connected)
		}
	}
}

func TestThePageHasTheLookOfTheDesign(t *testing.T) {
	design, err := os.ReadFile("../../docs/app/DESIGN.md")
	if err != nil {
		t.Fatal(err)
	}
	said := map[string][]string{}
	for _, m := range regexp.MustCompile("(?m)^\\| `(app-[a-z0-9-]+)` \\| `([^`]+)` \\| `([^`]+)` \\|").FindAllStringSubmatch(string(design), -1) {
		said[m[1]] = m[2:4]
	}
	light, dark, _ := strings.Cut(page, "prefers-color-scheme: dark")
	color := regexp.MustCompile(`(?m)^ +--(app-[a-z0-9-]+): ([^;]+);`)
	for i, part := range []string{light, dark} {
		colors := color.FindAllStringSubmatch(part, -1)
		if len(colors) < 10 {
			t.Fatalf("the page has %d colors", len(colors))
		}
		for _, m := range colors {
			if want := said[m[1]]; want == nil || want[i] != m[2] {
				t.Errorf("%s is %s, and in DESIGN.md %v", m[1], m[2], want)
			}
		}
	}
	_, rest, _ := strings.Cut(page, "@font-face")
	style, _, _ := strings.Cut(rest, "</style>")
	if own := regexp.MustCompile(`#[0-9a-f]{3,8}\b|rgba?\(`).FindAllString(style, -1); own != nil {
		t.Errorf("the page writes colors of its own: %v", own)
	}
	for _, m := range regexp.MustCompile(`border-radius: ([^;]+);`).FindAllStringSubmatch(style, -1) {
		if m[1] != "50%" && !strings.Contains(string(design), "| "+strings.TrimSuffix(m[1], "px")+" px |") {
			t.Errorf("a corner of %s is not one of the design", m[1])
		}
	}
	icon, err := os.ReadFile("../../scripts/icons/icon.svg")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(page, strings.TrimPrefix(strings.TrimSpace(string(icon)), "<svg ")) {
		t.Error("the icon is not that of scripts/icons/icon.svg")
	}
	if font := get(t, Handler(words.English, at(""), nil), "/inter.woff2"); !strings.HasPrefix(font, "wOF2") {
		t.Error("the page's font is not there")
	}
}
