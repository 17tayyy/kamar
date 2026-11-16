package github

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTheAppsTokenGoesWhereTheAppIsInstalled(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/user/installations" && r.Header.Get("Authorization") == "Bearer ghu_me" {
			w.Write([]byte(`{"installations":[{"id":7,"account":{"login":"Me"}}]}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer gh.Close()
	was := Endpoints
	Endpoints.API, Endpoints.Web = gh.URL, gh.URL
	defer func() { Endpoints = was; Forget() }()
	Forget()

	if _, err := TokenFor("me"); err != ErrNotConnected {
		t.Errorf("with nothing: %v", err)
	}
	SaveApp(App{Slug: "kamar-x", ClientID: "Iv1.x", ClientSecret: "s", Owner: "me"})
	SaveUser(UserToken{Access: "ghu_me", Expires: time.Now().Add(8 * time.Hour), Refresh: "ghr", Login: "me"})
	write := func(name, token string) {
		dir := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "kamar")
		os.MkdirAll(dir, 0o700)
		os.WriteFile(filepath.Join(dir, name), []byte(token), 0o600)
	}
	for owner, want := range map[string]string{"me": "ghu_me", "someone": "ghu_me"} {
		if got, err := TokenFor(owner); got != want || err != nil {
			t.Errorf("only the app, for %s: %q %v", owner, got, err)
		}
	}
	write("github-token", "ghp_default")
	write("github-token-me", "ghp_mine")
	for owner, want := range map[string]string{"me": "ghp_mine", "ME": "ghp_mine", "someone": "ghp_default"} {
		if got, err := TokenFor(owner); got != want || err != nil {
			t.Errorf("tokens too, for %s: %q %v", owner, got, err)
		}
	}
	os.Remove(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "kamar", "github-token-me"))
	if got, _ := TokenFor("me"); got != "ghu_me" {
		t.Errorf("where the app is installed, over kamar's token: %q", got)
	}
}
