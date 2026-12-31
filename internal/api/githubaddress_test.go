package api

import (
	"encoding/json"
	"html"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
)

func TestTheAddressOfGitHubChangesInSettingsWhileNotConnected(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	was := config.GitHubNow()
	t.Cleanup(func() { github.Use(was) })
	k := setup(t)
	k.pair()
	k.s.Config.OnChange(func(c config.Config) { github.Use(c.GitHub.GitHub) })

	if code, body := k.do("GET", "/api/settings", ""); code != http.StatusOK || !strings.Contains(body, `"github":{"web":"https://github.com","api":"",`) {
		t.Errorf("before, Settings say %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/settings", `{"github":{"web":"http://github.example.com"}}`); code != http.StatusBadRequest {
		t.Errorf("an address with http://: %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/settings", `{"github":{"label":"for agents","every":"5m","plan":false}}`); code != http.StatusOK {
		t.Fatalf("changing how its issues are taken: %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/settings", `{"github":{"web":"https://github.example.com/"}}`); code != http.StatusOK {
		t.Fatalf("changing it: %d %s", code, body)
	}
	if got := k.s.Config.Get().GitHub; got.GitHub != (config.GitHub{Web: "https://github.example.com"}) || got.Label != "for agents" || got.Every != "5m" || got.Plans() {
		t.Errorf("kamar.yaml has %+v", got)
	}
	if got := config.GitHubNow().API; got != "https://github.example.com/api/v3" {
		t.Errorf("kamar asks %s from then on", got)
	}
	if got := pullPath("https://github.example.com/acme/api/pull/7"); got != "/tasks?pulls=all&work=acme/api/7" {
		t.Errorf("a pull request there opens at %q", got)
	}
	if got := pullPath("https://github.com/acme/api/pull/7"); got != "" {
		t.Errorf("a pull request of another GitHub opens at %q", got)
	}

	path, err := github.TokenFile()
	if err != nil {
		t.Fatal(err)
	}
	if err := config.WriteSecret(path, "ghp_of_the_company"); err != nil {
		t.Fatal(err)
	}
	code, body := k.do("POST", "/api/settings", `{"github":{"web":"https://github.com"}}`)
	if code != http.StatusBadRequest || !strings.Contains(body, "its token would go to the new address") {
		t.Errorf("with a token of that GitHub: %d %s", code, body)
	}
	if got := config.GitHubNow().Web; got != "https://github.example.com" {
		t.Errorf("refused, kamar works with %s", got)
	}
	if code, body := k.do("POST", "/api/settings", `{"github":{"web":"https://github.example.com"},"rounds":4}`); code != http.StatusOK {
		t.Errorf("saved as it is: %d %s", code, body)
	}
}

func TestConnectingAfterMovingToAnotherGitHubRegistersAnAppThere(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	one := fakeGitHub(t)
	two := fakeGitHub(t)
	k := setup(t)
	k.pair()
	if code, body := k.do("POST", "/api/settings", `{"github":{"web":"`+one.URL+`","api":"`+one.URL+`"}}`); code != http.StatusOK {
		t.Fatalf("the first GitHub: %d %s", code, body)
	}
	k.s.Config.OnChange(func(c config.Config) { github.Use(c.GitHub.GitHub) })
	browser := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	// get opens a link as the browser that comes from GitHub does, and says where it is sent on.
	get := func(link string) (int, string, string) {
		t.Helper()
		res, err := browser.Get(k.url + strings.TrimPrefix(link, k.url))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, res.Header.Get("Location"), html.UnescapeString(string(body))
	}
	connect := func(gh string) {
		t.Helper()
		_, body := k.do("POST", "/api/github/connect", `{"origin":"`+k.url+`"}`)
		var got struct{ URL string }
		if err := json.Unmarshal([]byte(body), &got); err != nil || got.URL == "" {
			t.Fatalf("connecting: %s", body)
		}
		_, state, _ := strings.Cut(got.URL, "state=")
		if code, to, page := get(got.URL); code != http.StatusOK || !strings.Contains(page, `action="`+gh+`/settings/apps/new?state=`) {
			t.Fatalf("connecting does not register an app on %s: %d, to %q", gh, code, to)
		}
		if code, to, page := get("/api/github/created?code=c0de&state=" + state); code != http.StatusSeeOther || to != gh+"/apps/kamar-1a2b3c/installations/new" {
			t.Fatalf("once registered: %d, to %q %s", code, to, page)
		}
		if _, body := k.do("GET", "/api/github", ""); !strings.Contains(body, `"app":true`) || !strings.Contains(body, `"connected":false`) {
			t.Errorf("before the user installs it: %s", body)
		}
		if code, _, page := get("/api/github/callback?code=ok"); code != http.StatusSeeOther {
			t.Fatalf("once installed: %d %s", code, page)
		}
		if _, body := k.do("GET", "/api/github", ""); !strings.Contains(body, `"connected":true`) {
			t.Errorf("once connected: %s", body)
		}
	}
	move := `{"github":{"web":"` + two.URL + `","api":"` + two.URL + `"}}`

	connect(one.URL)
	if code, body := k.do("POST", "/api/settings", move); code != http.StatusBadRequest {
		t.Errorf("moving while connected: %d %s", code, body)
	}
	k.do("POST", "/api/github/disconnect", `{}`)
	if code, body := k.do("POST", "/api/settings", move); code != http.StatusOK {
		t.Fatalf("moving once disconnected: %d %s", code, body)
	}
	if _, body := k.do("GET", "/api/github", ""); !strings.Contains(body, `"app":false`) {
		t.Errorf("the other GitHub has no app of kamar's yet: %s", body)
	}
	connect(two.URL)
}
