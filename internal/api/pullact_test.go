package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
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
