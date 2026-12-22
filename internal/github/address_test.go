package github

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
)

// using makes g the GitHub kamar works with for one test.
func using(t *testing.T, g config.GitHub) {
	t.Helper()
	was := config.GitHubNow()
	Use(g)
	t.Cleanup(func() { Use(was) })
}

func TestRepositoriesAreThoseOfTheConfiguredGitHub(t *testing.T) {
	want := Repo{Owner: "acme", Name: "api"}
	if got := want.CloneURL(); got != "https://github.com/acme/api.git" {
		t.Errorf("with nothing configured, its address is %s", got)
	}
	using(t, config.GitHub{Web: "https://github.example.com:8443"})
	if got := want.CloneURL(); got != "https://github.example.com:8443/acme/api.git" {
		t.Errorf("its address is %s", got)
	}
	for _, in := range []string{"https://github.example.com:8443/acme/api.git", "https://github.example.com:8443/acme/api/",
		"git@github.example.com:acme/api.git", "ssh://git@github.example.com/acme/api"} {
		if got, ok := ParseRemote(in); !ok || got != want {
			t.Errorf("%s is %v, %v", in, got, ok)
		}
	}
	// kamar's token is for the configured GitHub: one of another is not on it.
	for _, in := range []string{"https://github.com/acme/api.git", "git@github.com:acme/api.git", "https://github.example.com.evil.test/acme/api"} {
		if got, ok := ParseRemote(in); ok {
			t.Errorf("%s passes for %v", in, got)
		}
	}
	if got := (App{Slug: "kamar-x"}).InstallURL(); got != "https://github.example.com:8443/apps/kamar-x/installations/new" {
		t.Errorf("the app is installed at %s", got)
	}
}

func TestTheAppsTokenStaysOnItsGitHub(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	using(t, config.GitHub{Web: "https://github.example.com"})
	if err := SaveApp(App{Slug: "kamar-x", ClientID: "Iv1.x", ClientSecret: "s", Owner: "me"}); err != nil {
		t.Fatal(err)
	}
	if err := SaveUser(UserToken{Access: "ghu_company", Expires: time.Now().Add(8 * time.Hour), Refresh: "ghr", Login: "me"}); err != nil {
		t.Fatal(err)
	}
	var tokens []string
	public := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokens = append(tokens, r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusForbidden)
	}))
	defer public.Close()
	if _, err := (Client{API: public.URL}).Checks(t.Context(), Repo{Owner: "me", Name: "api"}, "abc"); err == nil {
		t.Error("the checks were read")
	}
	if len(tokens) != 1 || tokens[0] != "" {
		t.Errorf("another GitHub was asked with %q", tokens)
	}
}

func TestGraphQLIsWhereEachGitHubHasIt(t *testing.T) {
	for api, want := range map[string]string{"": "https://api.github.com/graphql", "https://api.acme.ghe.com": "https://api.acme.ghe.com/graphql",
		"https://github.example.com/api/v3/": "https://github.example.com/api/graphql"} {
		if got := (Client{API: api}).at("/graphql"); got != want {
			t.Errorf("with %q, it is %s, not %s", api, got, want)
		}
	}
}

func TestAClientAsksTheConfiguredAPI(t *testing.T) {
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v3/user" || r.Header.Get("Authorization") != "Bearer ghp_x" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"login":"me"}`))
	}))
	defer gh.Close()
	using(t, config.GitHub{Web: gh.URL})
	if who, err := (Client{Token: "ghp_x"}).User(t.Context()); who != "me" || err != nil {
		t.Errorf("User = %q, %v", who, err)
	}
}
