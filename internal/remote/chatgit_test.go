package remote

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent/chattest"
	"github.com/17tayyy/kamar/internal/api"
	"github.com/17tayyy/kamar/internal/chat"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo/repotest"
	"github.com/17tayyy/kamar/internal/store"
)

func TestAComputerCommitsAndPushesTheWorktreeOfAConversationItRuns(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	for _, v := range []string{"GIT_AUTHOR", "GIT_COMMITTER"} {
		t.Setenv(v+"_NAME", "Ada")
		t.Setenv(v+"_EMAIL", "ada@example.com")
	}
	// acme/shop on GitHub is the bare repository here that git pushes to, and git reaches nothing over the network.
	root, seed := t.TempDir(), t.TempDir()
	bare, folder := filepath.Join(root, "acme", "shop.git"), filepath.Join(t.TempDir(), "shop")
	git(t, seed, "init", "-q", "-b", "main")
	git(t, seed, "commit", "-q", "--allow-empty", "-m", "first")
	git(t, seed, "clone", "-q", "--bare", seed, bare)
	git(t, seed, "clone", "-q", bare, folder)
	// Without .git, so that rewriting the address kamar pushes to leaves the origin reading as GitHub's.
	git(t, folder, "remote", "set-url", "origin", "https://github.com/acme/shop")
	repotest.GitHub(t, repotest.Repos(t, root, "ghp_test"))

	var mu sync.Mutex
	var asked []github.PR
	var auth []string
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		auth = append(auth, r.Header.Get("Authorization"))
		if r.Method != "POST" || r.URL.Path != "/repos/acme/shop/pulls" {
			http.NotFound(w, r)
			return
		}
		var pr github.PR
		json.NewDecoder(r.Body).Decode(&pr)
		asked = append(asked, pr)
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{"number":7,"html_url":"https://github.com/acme/shop/pull/7"}`))
	}))
	t.Cleanup(gh.Close)

	s, st, url, token := server(t)
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: folder, GitHub: "acme/shop"}}})
	s.GitHubAPI = gh.URL
	tokenFile := filepath.Join(home, "github-token")
	os.WriteFile(tokenFile, []byte("ghp_test\n"), 0o600)
	s.Keys = map[string]api.Key{"github": {File: func() (string, error) { return tokenFile, nil }}}
	d, err := st.DeviceByToken(token)
	if err != nil {
		t.Fatal(err)
	}
	st.SetMachine(d.ID, "desk", 2)
	bin, _ := chattest.Claude(t)
	c := &Chats{Client: Client{Server: url, Token: token}, Host: &chat.Host{Binary: bin, Data: t.TempDir()}, Every: 10 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		(&Listener{Client: c.Client, Chats: c, Wait: time.Second}).Run(ctx)
	}()
	t.Cleanup(func() { cancel(); <-done; c.Host.CloseAll() })

	var made store.ClaudeChat
	chattest.Eventually(t, "the computer to say it takes worktrees", func() bool {
		code, body := call(t, url, token, "POST", "/api/chats", `{"where":"desk","repo":"shop","worktree":true,"text":"Write the plan down"}`)
		return code == http.StatusCreated && json.Unmarshal([]byte(body), &made) == nil
	})
	chattest.Eventually(t, "its turn", func() bool {
		got, _ := st.GetChat(made.ID)
		return got.Session != "" && got.State == store.ChatIdle
	})
	dir := filepath.Join(c.Host.Data, "chats", made.ID)
	if err := os.WriteFile(filepath.Join(dir, "plan.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	type gitView struct {
		chat.GitState
		Message string
		Unread  string
	}
	var v gitView
	code, body := call(t, url, token, "GET", "/api/chats/"+made.ID+"/git", "")
	if code != http.StatusOK || json.Unmarshal([]byte(body), &v) != nil || v.Unread != "" || v.Branch != "kamar/chat-"+made.ID || v.Base != "main" ||
		len(v.Uncommitted.Files) != 1 || v.Uncommitted.Files[0].Path != "plan.txt" || v.Message != "Write the plan down" {
		t.Fatalf("its worktree there = %d %s", code, body)
	}
	if code, body := call(t, url, token, "POST", "/api/chats/"+made.ID+"/commit", `{"message":"Write the plan down"}`); code != http.StatusOK ||
		!strings.Contains(body, `"subject":"Write the plan down"`) {
		t.Fatalf("the commit = %d %s", code, body)
	}
	head, err := exec.Command("git", "-C", dir, "log", "-1", "--format=%H %s %an").Output()
	if err != nil || !strings.HasSuffix(strings.TrimSpace(string(head)), " Write the plan down Ada") {
		t.Fatalf("the worktree there is at %q, %v", head, err)
	}
	sha, _, _ := strings.Cut(string(head), " ")

	trap := repotest.Set(t, dir, "https://github.com/acme/shop.git")
	code, body = call(t, url, token, "POST", "/api/chats/"+made.ID+"/pr", `{}`)
	trap.Check(t, "ghp_test", body, dir, folder)
	if code != http.StatusOK || !strings.Contains(body, `"number":7`) {
		t.Fatalf("the pull request = %d %s", code, body)
	}
	if tags, err := exec.Command("git", "--git-dir", bare, "tag", "--list").CombinedOutput(); err != nil || len(tags) != 0 {
		t.Errorf("the push took a tag too: %s, %v", tags, err)
	}
	if got, err := exec.Command("git", "--git-dir", bare, "rev-parse", "kamar/chat-"+made.ID).Output(); err != nil || strings.TrimSpace(string(got)) != sha {
		t.Errorf("GitHub has the branch at %q, %v, not at %s", got, err, sha)
	}
	mu.Lock()
	if len(asked) != 1 || asked[0] != (github.PR{Title: "Write the plan down", Head: "kamar/chat-" + made.ID, Base: "main", Draft: true}) ||
		len(auth) != 1 || auth[0] != "Bearer ghp_test" {
		t.Errorf("GitHub was asked %+v with %v", asked, auth)
	}
	mu.Unlock()
	var kept int
	st.DB().QueryRow(`SELECT COUNT(*) FROM chat_commands WHERE data LIKE '%ghp_test%'`).Scan(&kept)
	if kept != 0 {
		t.Errorf("the store keeps the token in %d commands", kept)
	}

	_, body = call(t, url, token, "GET", "/api/chats/"+made.ID, "")
	var got struct{ Events []chat.Event }
	json.Unmarshal([]byte(body), &got)
	var codes []string
	for _, e := range got.Events {
		if e.Kind == chat.Git {
			codes = append(codes, e.Code)
		}
	}
	if strings.Join(codes, " ") != "committed pushed pr_opened" {
		t.Errorf("its thread says %v", codes)
	}
}
