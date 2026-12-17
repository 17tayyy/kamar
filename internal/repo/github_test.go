package repo

import (
	"context"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/network"
)

func init() { network.Waits = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond} }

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

// shaky serves a repository at url over git's smart HTTP, as GitHub does, but the next bad requests of service, any
// when empty, are answered by fail. asked counts those of service since it was told to fail.
type shaky struct {
	url     string
	service string
	bad     atomic.Int32
	asked   atomic.Int32
	fail    http.HandlerFunc
}

func newShaky(t *testing.T) *shaky {
	t.Helper()
	root := t.TempDir()
	run(t, root, "git", "clone", "--quiet", "--bare", source(t), filepath.Join(root, "api.git"))
	run(t, filepath.Join(root, "api.git"), "git", "config", "http.receivepack", "true")
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	backend := &cgi.Handler{Path: git, Args: []string{"http-backend"}, Env: []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1"}}
	s := &shaky{fail: cutOff}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.service == "" || r.URL.Query().Get("service") == s.service {
			s.asked.Add(1)
			if s.bad.Add(-1) >= 0 {
				s.fail(w, r)
				return
			}
		}
		backend.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	s.url = srv.URL + "/api.git"
	return s
}

// failing has fail answer the next n requests of service.
func (s *shaky) failing(service string, n int32, fail http.HandlerFunc) {
	s.service, s.fail = service, fail
	s.bad.Store(n)
	s.asked.Store(0)
}

func cutOff(w http.ResponseWriter, _ *http.Request) {
	if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
		conn.Close()
	}
}

func answers(status int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }
}

func TestGitIsTriedAgainWhileTheNetworkFails(t *testing.T) {
	ctx := context.Background()
	s := newShaky(t)
	for name, fail := range map[string]http.HandlerFunc{"cut": cutOff, "502": answers(http.StatusBadGateway), "429": answers(http.StatusTooManyRequests)} {
		dir := filepath.Join(t.TempDir(), "api")
		s.failing("", 2, fail)
		c, err := Sync(ctx, s.url, dir, "")
		if err != nil {
			t.Fatalf("%s: cloning: %v", name, err)
		}
		s.failing("", 2, fail)
		if _, err := Sync(ctx, s.url, dir, ""); err != nil {
			t.Errorf("%s: fetching: %v", name, err)
		}
		s.failing("", 2, fail)
		if err := c.Fetch(ctx, s.url, "", "+refs/heads/main:refs/kamar/base/main"); err != nil {
			t.Errorf("%s: fetching a ref: %v", name, err)
		}
		w, err := c.AddWorktree(ctx, filepath.Join(t.TempDir(), "t1"), "kamar/"+name, "main")
		if err != nil {
			t.Fatal(err)
		}
		s.failing("git-receive-pack", 2, fail)
		if err := w.Push(ctx, s.url, ""); err != nil || s.asked.Load() != 3 {
			t.Errorf("%s: pushing: %v, after %d requests", name, err, s.asked.Load())
		}
		// Kamar keeps no head it pushed: what the branch is there has to be read first.
		run(t, w.Dir, "git", "update-ref", "-d", pushedRef(w.Branch))
		run(t, w.Dir, "git", "commit", "--quiet", "--amend", "--allow-empty", "-m", "rewritten")
		s.failing("git-upload-pack", 2, fail)
		if err := w.Push(ctx, s.url, ""); err != nil || s.asked.Load() != 3 {
			t.Errorf("%s: pushing over what is there: %v, after %d requests", name, err, s.asked.Load())
		}
	}
}

func TestGitThatTheNetworkKeepsFailingSaysHowManyTimesItTried(t *testing.T) {
	ctx := context.Background()
	s := newShaky(t)
	c, err := Sync(ctx, s.url, filepath.Join(t.TempDir(), "api"), "")
	if err != nil {
		t.Fatal(err)
	}
	w, err := c.AddWorktree(ctx, filepath.Join(t.TempDir(), "t1"), "kamar/t1", "main")
	if err != nil {
		t.Fatal(err)
	}
	s.failing("git-receive-pack", 1000, cutOff)
	if err := w.Push(ctx, s.url, ""); err == nil || !strings.HasPrefix(err.Error(), "git push to "+s.url+": exit status 128 (tried 4 times): fatal: unable to access") {
		t.Errorf("Push = %v", err)
	}
	s.failing("", 1000, cutOff)
	if _, err := Sync(ctx, s.url, c.Dir, ""); err == nil || !strings.Contains(err.Error(), "(tried 4 times)") || s.asked.Load() != 4 {
		t.Errorf("Sync = %v, after %d requests", err, s.asked.Load())
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln.Close()
	if err := c.Fetch(ctx, "http://"+ln.Addr().String()+"/api.git", "", "main"); err == nil || !strings.Contains(err.Error(), "(tried 4 times)") {
		t.Errorf("fetching from where nobody listens = %v", err)
	}
}

func TestGitThatGitHubRefusesIsNotTriedAgain(t *testing.T) {
	ctx := context.Background()
	s := newShaky(t)
	c, err := Sync(ctx, s.url, filepath.Join(t.TempDir(), "api"), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range []int{http.StatusForbidden, http.StatusNotFound} {
		s.failing("", 1000, answers(status))
		if _, err := Sync(ctx, s.url, c.Dir, ""); err == nil || strings.Contains(err.Error(), "tried") || s.asked.Load() != 1 {
			t.Errorf("a %d: Sync = %v, after %d requests", status, err, s.asked.Load())
		}
	}
}

func TestGitStopsAsSoonAsItIsCancelled(t *testing.T) {
	s := newShaky(t)
	dir := filepath.Join(t.TempDir(), "api")
	stopped := errors.New("stopped by its user")
	// cancelled runs what reaches a GitHub that takes the request and never answers, and cancels it then.
	cancelled := func(name string, do func(context.Context) error) {
		t.Helper()
		ctx, cancel := context.WithCancelCause(context.Background())
		left := make(chan struct{})
		s.failing("", 1000, func(_ http.ResponseWriter, r *http.Request) {
			cancel(stopped)
			<-r.Context().Done()
			close(left)
		})
		done := make(chan error, 1)
		go func() { done <- do(ctx) }()
		select {
		case err := <-done:
			if err == nil || !strings.Contains(err.Error(), stopped.Error()) || s.asked.Load() != 1 {
				t.Errorf("%s = %v, after %d requests", name, err, s.asked.Load())
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("%s goes on after it was cancelled", name)
		}
		select {
		case <-left:
		case <-time.After(30 * time.Second):
			t.Fatalf("%s left a process connected", name)
		}
		s.failing("", 0, nil)
	}
	cancelled("a clone", func(ctx context.Context) error {
		_, err := Sync(ctx, s.url, dir, "")
		return err
	})
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the cancelled clone left its folder: %v", err)
	}
	c, err := Sync(context.Background(), s.url, dir, "")
	if err != nil {
		t.Fatalf("cloning after a cancelled clone: %v", err)
	}
	w, err := c.AddWorktree(context.Background(), filepath.Join(t.TempDir(), "t1"), "kamar/t1", "main")
	if err != nil {
		t.Fatal(err)
	}
	cancelled("a push", func(ctx context.Context) error { return w.Push(ctx, s.url, "") })
}
