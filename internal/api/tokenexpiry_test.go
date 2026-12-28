package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
)

func TestAGitHubTokenThatEndsSoonRaisesItsAlertDaysBefore(t *testing.T) {
	k := setup(t)
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	day := 24 * time.Hour
	ends := map[string]string{
		"soon":    time.Now().Add(5 * day).UTC().Format("2006-01-02 15:04:05 MST"),
		"later":   time.Now().Add(20 * day).UTC().Format("2006-01-02 15:04:05 -0700"),
		"renewed": time.Now().Add(300 * day).UTC().Format("2006-01-02 15:04:05 MST"),
		"forever": "",
	}
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		at, ok := ends[r.Header.Get("Authorization")[len("Bearer "):]]
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if at != "" {
			w.Header().Set("github-authentication-token-expiration", at)
		}
		w.Write([]byte(`{"login":"ada"}`))
	}))
	defer gh.Close()
	was := config.GitHubNow()
	github.Use(config.GitHub{API: gh.URL, Web: was.Web})
	defer func() { github.Use(was) }()
	write := func(name, token string) {
		t.Helper()
		dir := filepath.Join(home, "kamar")
		os.MkdirAll(dir, 0o700)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(token), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	up := func() map[string]store.Alert {
		t.Helper()
		all, err := k.s.Store.Alerts()
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]store.Alert{}
		for _, a := range all {
			out[a.Name] = a
		}
		return out
	}

	write("github-token", "forever")
	write("github-token-acme", "soon")
	write("github-token-globex", "later")
	if err := k.s.CheckTokens(t.Context()); err != nil {
		t.Fatal(err)
	}
	a, ok := up()["acme"]
	if at, err := time.Parse(time.RFC3339, a.Ref); !ok || len(up()) != 1 || a.Kind != store.AlertGitHubToken || a.Fix != "renew" || err != nil ||
		time.Until(at) < 4*day || time.Until(at) > 5*day {
		t.Fatalf("the alerts: %+v", up())
	}
	first := a.At
	if err := k.s.CheckTokens(t.Context()); err != nil || !up()["acme"].At.Equal(first) {
		t.Errorf("looking again raised it anew: %v, %+v", err, up())
	}

	// The notice is a setting.
	k.s.Config.Update(func(c *config.Config) error { c.GitHubTokenNotice = 30; return nil })
	if err := k.s.CheckTokens(t.Context()); err != nil || len(up()) != 2 || up()["globex"].Key == "" {
		t.Errorf("with 30 days of notice: %v, %+v", err, up())
	}

	// One that GitHub no longer takes keeps its alert, and one renewed or removed loses it.
	write("github-token-acme", "ended")
	os.Remove(filepath.Join(home, "kamar", "github-token-globex"))
	if err := k.s.CheckTokens(t.Context()); err == nil || len(up()) != 1 || up()["acme"].Key == "" {
		t.Errorf("with a token GitHub refuses: %v, %+v", err, up())
	}
	write("github-token-acme", "renewed")
	if err := k.s.CheckTokens(t.Context()); err != nil || len(up()) != 0 {
		t.Errorf("once renewed: %v, %+v", err, up())
	}

	// So does what renews the token of kamar's app.
	if err := github.SaveApp(github.App{ClientID: "Iv1", Slug: "kamar-1a2b3c"}); err != nil {
		t.Fatal(err)
	}
	if err := github.SaveUser(github.UserToken{Access: "ghu", Refresh: "ghr", RefreshExpires: time.Now().Add(2 * day), Login: "ada"}); err != nil {
		t.Fatal(err)
	}
	if err := k.s.CheckTokens(t.Context()); err != nil || len(up()) != 1 || up()[""].Kind != store.AlertGitHubToken {
		t.Errorf("with the app's about to end: %v, %+v", err, up())
	}
}

func TestSavingANewTokenTakesItsAlertAwayWithoutWaiting(t *testing.T) {
	k := setup(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := github.SaveApp(github.App{ClientID: "Iv1", Slug: "kamar-1a2b3c"}); err != nil {
		t.Fatal(err)
	}
	soon := github.UserToken{Access: "ghu", Refresh: "ghr", RefreshExpires: time.Now().Add(24 * time.Hour), Login: "ada"}
	if err := github.SaveUser(soon); err != nil {
		t.Fatal(err)
	}
	if err := k.s.CheckTokens(t.Context()); err != nil {
		t.Fatal(err)
	}
	// Two saves at once may leave the file with one time, which here are a while apart.
	dir, err := config.Dir()
	if err != nil {
		t.Fatal(err)
	}
	then := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "github-user.json"), then, then); err != nil {
		t.Fatal(err)
	}
	seen := k.s.tokensSeen()
	if seen != k.s.tokensSeen() {
		t.Error("with nothing changed, kamar would ask GitHub again")
	}
	soon.RefreshExpires = time.Now().Add(180 * 24 * time.Hour)
	if err := github.SaveUser(soon); err != nil {
		t.Fatal(err)
	}
	if seen == k.s.tokensSeen() {
		t.Error("a renewed token goes unseen")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go k.s.KeepTokens(ctx, func(line string) { t.Log(line) })
	for start := time.Now(); ; time.Sleep(10 * time.Millisecond) {
		if all, _ := k.s.Store.Alerts(); len(all) == 0 {
			break
		}
		if time.Since(start) > 10*time.Second {
			t.Fatal("the alert of a renewed token stays")
		}
	}
}
