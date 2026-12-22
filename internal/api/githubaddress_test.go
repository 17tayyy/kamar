package api

import (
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
	k.s.Config.Follow(func(c config.Config) { github.Use(c.GitHub) })

	if code, body := k.do("GET", "/api/settings", ""); code != http.StatusOK || !strings.Contains(body, `"github":{"web":"https://github.com","api":""}`) {
		t.Errorf("before, Settings say %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/settings", `{"github":{"web":"http://github.example.com"}}`); code != http.StatusBadRequest {
		t.Errorf("an address with http://: %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/settings", `{"github":{"web":"https://github.example.com/"}}`); code != http.StatusOK {
		t.Fatalf("changing it: %d %s", code, body)
	}
	if got := k.s.Config.Get().GitHub; got != (config.GitHub{Web: "https://github.example.com"}) {
		t.Errorf("kamar.yaml has %+v", got)
	}
	if got := config.GitHubNow().API; got != "https://github.example.com/api/v3" {
		t.Errorf("kamar asks %s from then on", got)
	}
	if got := pullPath("https://github.example.com/acme/api/pull/7"); got != "/pulls/acme/api/7" {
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
