package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

func TestMergingAPullRequestFromTheApp(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	k := setup(t)
	k.pair()
	woken := 0
	k.s.WakeWatcher = func() { woken++ }
	var merged []map[string]string
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && r.URL.Path == "/repos/acme/web/pulls/4/merge" && r.Header.Get("Authorization") == "Bearer ghp_test" {
			var in map[string]string
			body, _ := io.ReadAll(r.Body)
			json.Unmarshal(body, &in)
			if in["sha"] != "abc123" {
				w.WriteHeader(http.StatusConflict)
				w.Write([]byte(`{"message":"Head branch was modified"}`))
				return
			}
			merged = append(merged, in)
			w.Write([]byte(`{"merged":true}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer gh.Close()
	tokenFile := filepath.Join(home, "github-token")
	os.WriteFile(tokenFile, []byte("ghp_test\n"), 0o600)
	k.s.Keys = map[string]Key{"github": {File: func() (string, error) { return tokenFile, nil },
		Who: func(context.Context, string) (string, error) { return "me", nil }}}
	k.s.GitHubAPI = gh.URL
	k.s.Store.SavePull(store.Pull{Repo: "acme/web", Pull: github.Pull{Number: 4, Title: "Typo", State: "open", HeadSHA: "abc123"}})

	if code, body := k.do("POST", "/api/pulls/acme/web/4/act", `{"action":"merge","method":"squash","sha":"old"}`); code != http.StatusBadGateway || len(merged) != 0 {
		t.Errorf("merging at a commit that is no longer its head: %d %s", code, body)
	}
	code, body := k.do("POST", "/api/pulls/acme/web/4/act", `{"action":"merge","method":"squash","sha":"abc123"}`)
	if code != 200 || len(merged) != 1 || merged[0]["merge_method"] != "squash" || woken != 1 {
		t.Errorf("merging from the inbox: %d %s, GitHub got %+v, watcher woken %d", code, body, merged, woken)
	}
}

func TestMergesThatComeTogetherInARepositoryGoOneAtATime(t *testing.T) {
	k := setup(t)
	k.pair()
	var merging, crossed, merged atomic.Int32
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			http.NotFound(w, r)
			return
		}
		if merging.Add(1) > 1 {
			crossed.Add(1)
		}
		time.Sleep(30 * time.Millisecond)
		merging.Add(-1)
		merged.Add(1)
		w.Write([]byte(`{"merged":true}`))
	}))
	defer gh.Close()
	k.s.GitHubAPI = gh.URL
	var wg sync.WaitGroup
	for n := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if code, body := k.do("POST", fmt.Sprintf("/api/pulls/acme/web/%d/act", n+1), `{"action":"merge","sha":"abc"}`); code != 200 {
				t.Errorf("merging #%d: %d %s", n+1, code, body)
			}
		}()
	}
	wg.Wait()
	if merged.Load() != 4 || crossed.Load() != 0 {
		t.Errorf("%d merged, %d while another did", merged.Load(), crossed.Load())
	}
}

func TestAMergeThatWaitsItsTurnGoesThoughItsPageIsGone(t *testing.T) {
	k := setup(t)
	k.pair()
	var merged atomic.Int32
	first, release := make(chan struct{}), make(chan struct{})
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			http.NotFound(w, r)
			return
		}
		if strings.Contains(r.URL.Path, "/pulls/1/") {
			close(first)
			<-release
		}
		merged.Add(1)
		w.Write([]byte(`{"merged":true}`))
	}))
	defer gh.Close()
	k.s.GitHubAPI = gh.URL
	arrived, cut, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	app := k.s.Handler()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/web/2/") {
			defer close(done)
			context.AfterFunc(r.Context(), func() { close(cut) })
			close(arrived)
		}
		app.ServeHTTP(w, r)
	}))
	defer srv.Close()
	k.url = srv.URL

	var wg sync.WaitGroup
	wg.Go(func() {
		if code, body := k.do("POST", "/api/pulls/acme/web/1/act", `{"action":"merge","sha":"abc"}`); code != 200 {
			t.Errorf("merging #1: %d %s", code, body)
		}
	})
	<-first
	ctx, leave := context.WithCancel(context.Background())
	wg.Go(func() {
		req, _ := http.NewRequestWithContext(ctx, "POST", k.url+"/api/pulls/acme/web/2/act", strings.NewReader(`{"action":"merge","sha":"abc"}`))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: cookie, Value: k.token})
		if res, err := k.client.Do(req); err == nil {
			res.Body.Close()
			t.Errorf("the page heard of its merge: %d", res.StatusCode)
		}
	})
	<-arrived
	leave()
	<-cut
	close(release)
	<-done
	wg.Wait()
	if merged.Load() != 2 {
		t.Errorf("%d of 2 merged", merged.Load())
	}
}

func TestAskingToMergeAPullRequestThatWaitsForItsTurnPutsItNext(t *testing.T) {
	k := setup(t)
	k.pair()
	task, err := k.s.Store.Add(store.Task{Source: "/code/web", Text: "Fix a typo"})
	if err != nil {
		t.Fatal(err)
	}
	k.s.Store.Start(task.ID)
	k.s.Store.Finish(task.ID, store.Done, []byte(`{}`), "")
	first := func(n int) string { v, _, _ := k.s.Store.Flag(watch.BaseFirst("acme/web", n)); return v }
	for _, n := range []int{4, 5} {
		k.s.Store.SavePull(store.Pull{Repo: "acme/web", TaskID: task.ID, Pull: github.Pull{Number: n, State: "open", Base: "main"}})
	}
	k.s.Store.SetFlag(watch.BaseWait("acme/web", 4), `{"base":"main","behind":3,"turn":3}`)
	for _, n := range []int{4, 5} {
		if code, body := k.do("POST", fmt.Sprintf("/api/pulls/acme/web/%d/act", n), `{"action":"automerge"}`); code != 200 {
			t.Fatalf("asking to merge #%d: %d %s", n, code, body)
		}
	}
	if first(4) == "" || first(5) != "" {
		t.Errorf("#4, which waits for its turn, goes next %q; #5, which does not wait, %q", first(4), first(5))
	}
	if auto, _, _ := k.s.Store.Flag(watch.AutoMerge("acme/web", 4)); auto != "squash" {
		t.Errorf("#4 is not to merge once it is ready: %q", auto)
	}
	if code, body := k.do("POST", "/api/pulls/acme/web/4/act", `{"action":"automerge_off"}`); code != 200 || first(4) != "" {
		t.Errorf("#4 goes next %q once nobody asks to merge it: %d %s", first(4), code, body)
	}
}

func TestUndoingAPullRequestFromTheApp(t *testing.T) {
	k := setup(t)
	k.pair()
	if code, body := k.do("POST", "/api/pulls/acme/web/4/revert", `{}`); code != http.StatusServiceUnavailable {
		t.Errorf("undoing without a watcher: %d %s", code, body)
	}
	var asked []string
	k.s.Revert = func(_ context.Context, name string, number int, reason string) (github.Opened, error) {
		asked = append(asked, fmt.Sprintf("%s#%d %s", name, number, reason))
		switch number {
		case 4:
			return github.Opened{Number: 9, URL: "https://github.com/acme/web/pull/9"}, nil
		case 5:
			return github.Opened{}, &watch.RevertConflict{Files: []string{"a.go", "b.go"}}
		}
		return github.Opened{}, watch.ErrNotAlone
	}
	code, body := k.do("POST", "/api/pulls/acme/web/4/revert", `{"reason":"It broke the login."}`)
	if code != 200 || !strings.Contains(body, `"number":9`) || !slices.Equal(asked, []string{"acme/web#4 It broke the login."}) {
		t.Errorf("undoing: %d %s, asked %v", code, body, asked)
	}
	code, body = k.do("POST", "/api/pulls/acme/web/5/revert", `{}`)
	if code != http.StatusConflict || !strings.Contains(body, `"conflicts":["a.go","b.go"]`) {
		t.Errorf("undoing what conflicts: %d %s", code, body)
	}
	if code, body = k.do("POST", "/api/pulls/acme/web/6/revert", `{}`); code != http.StatusBadRequest {
		t.Errorf("undoing what kamar did not merge by itself: %d %s", code, body)
	}
}
