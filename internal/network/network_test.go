package network

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func TestFailedGit(t *testing.T) {
	for _, c := range []struct {
		name, printed string
		want          bool
	}{
		{"no name", "fatal: unable to access 'https://github.com/acme/api.git/': Could not resolve host: github.com", true},
		{"no connection", "fatal: unable to access 'https://github.com/acme/api.git/': Failed to connect to github.com port 443 after 3 ms: Couldn't connect to server", true},
		{"no time", "fatal: unable to access 'https://github.com/acme/api.git/': Connection timed out after 300001 milliseconds", true},
		{"cut before the answer", "fatal: unable to access 'https://github.com/acme/api.git/': Empty reply from server", true},
		{"cut by the other side", "fatal: unable to access 'https://github.com/acme/api.git/': Recv failure: Connection reset by peer", true},
		{"cut under TLS", "fatal: unable to access 'https://github.com/acme/api.git/': GnuTLS recv error (-110): The TLS connection was non-properly terminated.", true},
		{"cut halfway", "error: RPC failed; curl 92 HTTP/2 stream 5 was not closed cleanly: CANCEL (err 8)\nfatal: early EOF", true},
		{"cut while pushing", "send-pack: unexpected disconnect while reading sideband packet\nfatal: the remote end hung up unexpectedly", true},
		{"a 502", "fatal: unable to access 'https://github.com/acme/api.git/': The requested URL returned error: 502", true},
		{"a 503 halfway", "error: RPC failed; HTTP 503 curl 22 The requested URL returned error: 503\nfatal: the remote end hung up unexpectedly", true},
		{"a 429", "fatal: unable to access 'https://github.com/acme/api.git/': The requested URL returned error: 429", true},
		{"ssh without a name", "ssh: Could not resolve hostname github.com: Temporary failure in name resolution\nfatal: Could not read from remote repository.", true},
		{"ssh without a connection", "ssh: connect to host github.com port 22: Network is unreachable\nfatal: Could not read from remote repository.", true},

		{"nothing", "", false},
		{"behind", " ! [rejected]        main -> main (fetch first)\nerror: failed to push some refs to 'https://github.com/acme/api.git'", false},
		{"a lease that does not hold", " ! [rejected]        main -> main (stale info)\nerror: failed to push some refs", false},
		{"a hook's refusal", "remote: error: the scan timed out\n ! [remote rejected] main -> main (pre-receive hook declined)", false},
		{"what the other side says", "remote: connection refused by policy\nfatal: refused", false},
		{"no permission", "remote: Permission to acme/api.git denied to ada.\nfatal: unable to access 'https://github.com/acme/api.git/': The requested URL returned error: 403", false},
		{"too large", "error: RPC failed; HTTP 413 curl 22 The requested URL returned error: 413\nsend-pack: unexpected disconnect while reading sideband packet\nfatal: the remote end hung up unexpectedly", false},
		{"no repository", "remote: Repository not found.\nfatal: repository 'https://github.com/acme/api.git/' not found", false},
		{"no repository over ssh", "ERROR: Repository not found.\nfatal: Could not read from remote repository.", false},
		{"a bad token", "remote: Invalid username or token.\nfatal: Authentication failed for 'https://github.com/acme/api.git/'", false},
		{"no token", "fatal: could not read Username for 'https://github.com': terminal prompts disabled", false},
		{"no key", "git@github.com: Permission denied (publickey).\nfatal: the remote end hung up unexpectedly", false},
		{"no branch", "fatal: couldn't find remote ref refs/heads/gone", false},
		{"no folder", "fatal: '/repos/api' does not appear to be a git repository\nfatal: Could not read from remote repository.", false},
		{"a bad certificate", "fatal: unable to access 'https://github.com/acme/api.git/': SSL certificate problem: self-signed certificate", false},
	} {
		if got := FailedGit(c.printed); got != c.want {
			t.Errorf("%s: FailedGit = %v", c.name, got)
		}
	}
}

func TestFailedStatus(t *testing.T) {
	for status, want := range map[int]bool{200: false, 301: false, 400: false, 401: false, 403: false, 404: false, 408: false,
		409: false, 422: false, 429: true, 500: true, 502: true, 503: true, 504: true} {
		if got := FailedStatus(status); got != want {
			t.Errorf("FailedStatus(%d) = %v", status, got)
		}
	}
}

func TestFailed(t *testing.T) {
	serve := func(h http.HandlerFunc) string {
		srv := httptest.NewServer(h)
		t.Cleanup(srv.Close)
		return srv.URL
	}
	cut := func(w http.ResponseWriter, after string) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		conn.Write([]byte(after))
		conn.Close()
	}
	get := func(c *http.Client, url string) error {
		resp, err := c.Get(url)
		if err == nil {
			defer resp.Body.Close()
			_, err = fmt.Fscan(resp.Body, new(string), new(string))
		}
		return err
	}
	closed := httptest.NewServer(nil)
	closed.Close()
	gone := make(chan struct{})
	hangs := serve(func(http.ResponseWriter, *http.Request) { <-gone })
	t.Cleanup(func() { close(gone) })
	loop := serve(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/", http.StatusFound) })
	tls := httptest.NewTLSServer(nil)
	t.Cleanup(tls.Close)
	for _, c := range []struct {
		name           string
		err            error
		failed, unsent bool
	}{
		{"no connection", get(http.DefaultClient, closed.URL), true, true},
		{"no name", &url.Error{Op: "Get", URL: "https://api.github.com", Err: &net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", IsNotFound: true}}}, true, true},
		{"no time", get(&http.Client{Timeout: 50 * time.Millisecond}, hangs), true, false},
		{"cut before the answer", get(http.DefaultClient, serve(func(w http.ResponseWriter, _ *http.Request) { cut(w, "") })), true, false},
		{"cut halfway", get(http.DefaultClient, serve(func(w http.ResponseWriter, _ *http.Request) {
			cut(w, "HTTP/1.1 200 OK\r\nContent-Length: 50\r\n\r\nhalf")
		})), true, false},
		{"cut under HTTP/2", errors.New("http2: client connection lost"), true, false},

		{"none", nil, false, false},
		{"cancelled", &url.Error{Op: "Get", URL: "https://api.github.com", Err: context.Canceled}, false, false},
		{"a bad certificate", get(http.DefaultClient, tls.URL), false, false},
		{"a certificate of somebody else", x509.UnknownAuthorityError{}, false, false},
		{"redirected for ever", get(http.DefaultClient, loop), false, false},
		{"something else", errors.New("github: the response is larger than 5 bytes"), false, false},
	} {
		if c.err == nil && c.name != "none" {
			t.Errorf("%s: no error", c.name)
		}
		if failed, unsent := Failed(c.err), Unsent(c.err); failed != c.failed || unsent != c.unsent {
			t.Errorf("%s: Failed = %v, Unsent = %v, of %v", c.name, failed, unsent, c.err)
		}
	}
}

func TestRetry(t *testing.T) {
	// tries runs Retry with a try that fails for the network the first failures times, and says when each ran.
	tries := func(ctx context.Context, failures int) (int, []time.Duration) {
		start := time.Now()
		var at []time.Duration
		n := Retry(ctx, func() bool {
			at = append(at, time.Since(start))
			return len(at) <= failures
		})
		return n, at
	}
	second := time.Second
	for _, c := range []struct {
		name     string
		failures int
		timeout  time.Duration
		at       []time.Duration
	}{
		{"works at once", 0, time.Minute, []time.Duration{0}},
		{"works at the third", 2, time.Minute, []time.Duration{0, second, 4 * second}},
		{"never works", 100, time.Minute, []time.Duration{0, second, 4 * second, 13 * second}},
		{"has no time for a third", 100, 3 * second, []time.Duration{0, second}},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), c.timeout)
				defer cancel()
				if n, at := tries(ctx, c.failures); n != len(c.at) || !slices.Equal(at, c.at) {
					t.Errorf("Retry = %d, at %v; want %v", n, at, c.at)
				}
				if ctx.Err() != nil {
					t.Error("it waited until its time ended")
				}
			})
		})
	}
	t.Run("stops once cancelled", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			time.AfterFunc(2*second, cancel)
			start := time.Now()
			if n, _ := tries(ctx, 100); n != 2 || time.Since(start) != 2*second {
				t.Errorf("Retry = %d after %v", n, time.Since(start))
			}
		})
	})
}

func TestTriedSaysHowManyTimes(t *testing.T) {
	err := errors.New("no connection")
	if got := Tried(1, err); got != err {
		t.Errorf("once: %v", got)
	}
	if got := Tried(4, err); !errors.Is(got, err) || got.Error() != "no connection (tried 4 times)" {
		t.Errorf("four times: %v", got)
	}
	if got := Tried(4, nil); got != nil {
		t.Errorf("one that worked: %v", got)
	}
}
