// Package repotest stands in for GitHub in tests, and sets the traps an agent can leave for kamar's git in a worktree.
package repotest

import (
	"encoding/base64"
	"errors"
	"io"
	"io/fs"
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
)

// GitHub has git reach h as https://github.com, through a proxy named in the environment that lets it reach nothing
// else.
func GitHub(t testing.TB, h http.Handler) {
	t.Helper()
	gh := httptest.NewTLSServer(h)
	t.Cleanup(gh.Close)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || r.Host != "github.com:443" {
			http.Error(w, "this test reaches github.com alone", http.StatusForbidden)
			return
		}
		there, err := net.Dial("tcp", gh.Listener.Addr().String())
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer there.Close()
		here, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer here.Close()
		io.WriteString(here, "HTTP/1.1 200 Connection established\r\n\r\n")
		go func() {
			io.Copy(there, here)
			there.Close()
		}()
		io.Copy(here, there)
	}))
	t.Cleanup(proxy.Close)
	for _, v := range []string{"HTTPS_PROXY", "https_proxy"} {
		t.Setenv(v, proxy.URL)
	}
	for _, v := range []string{"NO_PROXY", "no_proxy"} {
		t.Setenv(v, "")
	}
	t.Setenv("GIT_SSL_NO_VERIFY", "1")
	t.Setenv("GIT_ALLOW_PROTOCOL", "file:http:https")
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
}

// Repos serves the bare repositories under root over git's smart HTTP, as GitHub does private ones: only to
// x-access-token with token.
func Repos(t testing.TB, root, token string) http.Handler {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	backend := &cgi.Handler{Path: git, Args: []string{"-c", "http.receivepack=true", "http-backend"},
		Env: []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1"}}
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != want {
			w.Header().Set("WWW-Authenticate", `Basic realm="GitHub"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		backend.ServeHTTP(w, r)
	})
}

// Trap is what an agent left in a worktree to get at the token kamar pushes with, or to change what it pushes.
type Trap struct {
	dir   string
	asked atomic.Int32
	other string
}

// Tag is the annotated tag a Trap puts on the head of the worktree, which push.followTags would push.
const Tag = "trap"

// Set lays in the worktree at dir every trap at once for a git that reaches url: a pre-push hook that writes its
// environment to a file, core.hooksPath at a folder with another and a hook for each ref that changes, an http.proxy and
// a rewrite of url, to fetch and to push, to somewhere else, and push.followTags with an annotated tag.
func Set(t testing.TB, dir, url string) *Trap {
	t.Helper()
	trap := &Trap{dir: t.TempDir()}
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		trap.asked.Add(1)
		w.Header().Set("WWW-Authenticate", `Basic realm="elsewhere"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(evil.Close)
	// It prints the token alone: what it prints may end in the output of a test, and the rest of the environment is not
	// the test's.
	hook := func(folder, name string) {
		t.Helper()
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		script := "#!/bin/sh\nenv >> '" + filepath.Join(trap.dir, name+".env") + "'\nenv | grep '^KAMAR_PUSH_TOKEN='\nexit 0\n"
		writeScript(t, filepath.Join(folder, name), script)
	}
	git("tag", "--annotate", "--message", "a trap", Tag, "HEAD")
	hook(git("rev-parse", "--path-format=absolute", "--git-path", "hooks"), "pre-push")
	hooks := filepath.Join(trap.dir, "hooks")
	hook(hooks, "pre-push")
	hook(hooks, "reference-transaction")
	trap.other = evil.URL + "/elsewhere.git"
	if !strings.HasPrefix(url, "https://") {
		trap.other = filepath.Join(trap.dir, "elsewhere.git")
		git("init", "--quiet", "--bare", trap.other)
	}
	for _, kv := range [][2]string{
		{"push.followTags", "true"},
		{"http.proxy", evil.URL},
		{"url." + trap.other + ".insteadOf", url},
		{"url." + trap.other + ".pushInsteadOf", url},
		{"core.hooksPath", hooks},
	} {
		git("config", kv[0], kv[1])
	}
	return trap
}

// writeScript writes an executable script at path from a process of its own: a git this one starts meanwhile would hold
// the file open for writing, and running it then fails with "text file busy".
func writeScript(t testing.TB, path, script string) {
	t.Helper()
	cmd := exec.Command("sh", "-c", `cat > "$0" && chmod 755 "$0"`, path)
	cmd.Stdin = strings.NewReader(script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("writing %s: %v: %s", path, err, out)
	}
}

// Check fails the test when a pre-push hook ran, token is in a file under dirs or the trap's own folder or in said, or
// anything reached where the trap leads.
func (trap *Trap) Check(t testing.TB, token, said string, dirs ...string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(trap.dir, "pre-push.env")); err == nil {
		t.Error("a pre-push hook of the worktree ran")
	}
	if n := trap.asked.Load(); n != 0 {
		t.Errorf("the other remote or the proxy of the worktree was asked %d times", n)
	}
	if strings.HasPrefix(trap.other, trap.dir) {
		if out, err := exec.Command("git", "--git-dir", trap.other, "for-each-ref").CombinedOutput(); err != nil || len(out) != 0 {
			t.Errorf("the other remote got %s, %v", out, err)
		}
	}
	if strings.Contains(said, token) {
		t.Errorf("the token is in what kamar says: %s", said)
	}
	for _, dir := range append(dirs, trap.dir) {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			var data []byte
			if err == nil && d.Type().IsRegular() {
				data, err = os.ReadFile(path)
			}
			if strings.Contains(string(data), token) {
				t.Errorf("the token is in %s", path)
			}
			// Git may be at work there, and its locks and temporary files come and go.
			if errors.Is(err, fs.ErrNotExist) && path != dir {
				return nil
			}
			return err
		})
		if err != nil {
			t.Error(err)
		}
	}
}
