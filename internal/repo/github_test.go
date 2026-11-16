package repo

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// privateGitHub serves the repositories under root over git's smart HTTP, as GitHub does a private one: only to
// x-access-token with token. git reaches it for https://github.com/, as if it were GitHub.
func privateGitHub(t *testing.T, root, token string) {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	backend := &cgi.Handler{Path: git, Args: []string{"http-backend"}, Env: []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1"}}
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != want {
			w.Header().Set("WWW-Authenticate", `Basic realm="GitHub"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		backend.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	global := filepath.Join(t.TempDir(), "gitconfig")
	os.WriteFile(global, []byte("[url \""+srv.URL+"/\"]\n\tinsteadOf = https://github.com/\n"), 0o644)
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
}

func TestAPrivateRepositoryOnGitHubIsReadWithTheToken(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	src := source(t)
	run(t, root, "git", "clone", "--quiet", "--bare", src, filepath.Join(root, "acme", "api.git"))
	privateGitHub(t, root, "s3cret")
	dir := filepath.Join(t.TempDir(), "api")

	if _, err := Sync(ctx, "https://github.com/acme/api.git", dir, ""); err == nil {
		t.Fatal("a private repository was cloned without a token")
	}
	c, err := Sync(ctx, "https://github.com/acme/api.git", dir, "s3cret")
	if err != nil {
		t.Fatal(err)
	}
	if base, err := c.DefaultBranch(ctx); err != nil || base != "main" {
		t.Errorf("DefaultBranch = %q, %v", base, err)
	}
	if _, err := Sync(ctx, "https://github.com/acme/api.git", dir, "s3cret"); err != nil {
		t.Errorf("fetching again: %v", err)
	}
	config, _ := os.ReadFile(filepath.Join(dir, ".git", "config"))
	if strings.Contains(string(config), "s3cret") || strings.Contains(string(config), "helper") {
		t.Errorf("the clone keeps the token:\n%s", config)
	}
	if got := run(t, dir, "git", "remote", "get-url", "--push", "origin"); got != noPush {
		t.Errorf("the clone pushes to %q", got)
	}

	other := filepath.Join(t.TempDir(), "elsewhere")
	if _, err := Sync(ctx, src, other, "s3cret"); err != nil {
		t.Errorf("a folder with a token: %v", err)
	}
}
