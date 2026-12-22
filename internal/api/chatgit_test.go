package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent/chattest"
	"github.com/17tayyy/kamar/internal/chat"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/repo/repotest"
	"github.com/17tayyy/kamar/internal/store"
)

// hub is GitHub as far as a conversation's pull request goes: acme/shop, whose branches are those of the bare repository
// at bare, when it has one, into whose main it squashes what it merges. Its pull request is number 7, or the next one
// once that is merged, and it says whatever its fields hold of it, its checks and statuses a page at a time.
type hub struct {
	bare   string
	number int
	mu     sync.Mutex
	seen   hubSeen
	// head is the branch of the pull request once open; sha, its head when bare has none.
	head, sha      string
	draft, merged  bool
	mergeable      *bool
	mergeableState string
	checks         []map[string]string
	// statuses are the commit statuses of its head, which it fails to give when unread.
	statuses []map[string]string
	unread   bool
}

// hubSeen is what a hub was asked: the pull requests to open, with the tokens it was reached with, how many times to
// mark one ready, and the merges it did.
type hubSeen struct {
	PRs     []github.PR
	Auth    []string
	Readied int
	Merges  []map[string]string
}

func newHub(t *testing.T, bare string) (*hub, string) {
	h := &hub{bare: bare, number: 7, mergeableState: "clean"}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return h, srv.URL
}

const hubPull = "https://github.com/acme/shop/pull/7"

func (h *hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seen.Auth = append(h.seen.Auth, r.Header.Get("Authorization"))
	answer := func(status int, v any) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(v)
	}
	pull := fmt.Sprintf("/repos/acme/shop/pulls/%d", h.number)
	opened := map[string]any{"number": h.number, "html_url": fmt.Sprintf("https://github.com/acme/shop/pull/%d", h.number)}
	switch p := r.URL.Path; {
	case r.Method == "POST" && p == "/repos/acme/shop/pulls":
		var pr github.PR
		json.NewDecoder(r.Body).Decode(&pr)
		h.seen.PRs = append(h.seen.PRs, pr)
		if h.merged {
			h.number++
			h.head, h.sha, h.merged, h.mergeable, h.checks, h.statuses = "", "", false, nil, nil, nil
			opened = map[string]any{"number": h.number, "html_url": fmt.Sprintf("https://github.com/acme/shop/pull/%d", h.number)}
		}
		if h.head != "" {
			answer(http.StatusUnprocessableEntity, map[string]any{"message": "Validation Failed",
				"errors": []map[string]string{{"message": "A pull request already exists for acme:" + pr.Head + "."}}})
			return
		}
		h.head, h.draft = pr.Head, pr.Draft
		answer(http.StatusCreated, opened)
	case r.Method == "GET" && p == "/repos/acme/shop/pulls":
		if h.head == "" || h.merged || r.URL.Query().Get("head") != "acme:"+h.head {
			answer(http.StatusOK, []any{})
			return
		}
		answer(http.StatusOK, []any{opened})
	case r.Method == "GET" && p == pull:
		state := "open"
		if h.merged {
			state = "closed"
		}
		answer(http.StatusOK, map[string]any{"node_id": "PR_7", "draft": h.draft, "state": state, "merged": h.merged, "mergeable": h.mergeable,
			"mergeable_state": h.mergeableState, "head": map[string]string{"sha": h.headSHA(), "ref": h.head}})
	case r.Method == "GET" && strings.HasSuffix(p, "/check-runs"):
		answer(http.StatusOK, map[string]any{"total_count": len(h.checks), "check_runs": pageOf(r, h.checks)})
	case r.Method == "GET" && strings.HasSuffix(p, "/status"):
		if h.unread {
			answer(http.StatusForbidden, map[string]string{"message": "Resource not accessible by personal access token"})
			return
		}
		state := "pending"
		for i, st := range h.statuses {
			switch {
			case st["state"] == "failure" || st["state"] == "error":
				state = "failure"
			case state == "failure":
			case st["state"] == "pending":
				state = "pending"
			case i == 0 || state == "success":
				state = "success"
			}
		}
		answer(http.StatusOK, map[string]any{"state": state, "total_count": len(h.statuses), "statuses": pageOf(r, h.statuses)})
	case r.Method == "POST" && p == "/graphql":
		h.seen.Readied++
		h.draft = false
		answer(http.StatusOK, map[string]any{"data": map[string]any{}})
	case r.Method == "PUT" && p == pull+"/merge":
		var in map[string]string
		json.NewDecoder(r.Body).Decode(&in)
		if h.draft || in["sha"] != h.headSHA() {
			answer(http.StatusMethodNotAllowed, map[string]string{"message": "Pull Request is not mergeable"})
			return
		}
		h.seen.Merges = append(h.seen.Merges, in)
		h.sha, h.merged = h.headSHA(), true
		if h.bare != "" {
			tree, _ := exec.Command("git", "--git-dir", h.bare, "rev-parse", h.sha+"^{tree}").Output()
			squashed, err := exec.Command("git", "--git-dir", h.bare, "commit-tree", strings.TrimSpace(string(tree)), "-p", "refs/heads/main",
				"-m", fmt.Sprintf("Squashed #%d", h.number)).Output()
			if err == nil {
				exec.Command("git", "--git-dir", h.bare, "update-ref", "refs/heads/main", strings.TrimSpace(string(squashed))).Run()
			}
		}
		answer(http.StatusOK, map[string]any{"merged": true})
	default:
		http.NotFound(w, r)
	}
}

// pageOf is the page of all that r asks for, 30 to a page unless it says.
func pageOf(r *http.Request, all []map[string]string) []map[string]string {
	per, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
	if per <= 0 {
		per = 30
	}
	n, _ := strconv.Atoi(r.URL.Query().Get("page"))
	from := min(max(n-1, 0)*per, len(all))
	return all[from:min(from+per, len(all))]
}

func (h *hub) headSHA() string {
	if h.merged || h.bare == "" || h.head == "" {
		return h.sha
	}
	out, err := exec.Command("git", "--git-dir", h.bare, "rev-parse", "refs/heads/"+h.head).Output()
	if err != nil {
		return h.sha
	}
	return strings.TrimSpace(string(out))
}

func (h *hub) got() hubSeen {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.seen
}

func (h *hub) set(f func(h *hub)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	f(h)
}

// gitHubOf gives the kit's server a home of its own, the GitHub token ghp_test and hub as GitHub's API, and has git
// reach github.com, with that token alone, in the folder it returns, where acme/shop is the bare repository
// acme/shop.git, cloned from a repository with main and next. git reaches nothing over the network.
func (k *kit) gitHubOf() (gh *hub, root string) {
	k.t.Helper()
	home := k.t.TempDir()
	k.t.Setenv("HOME", home)
	k.t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	for _, v := range []string{"GIT_AUTHOR", "GIT_COMMITTER"} {
		k.t.Setenv(v+"_NAME", "Ada")
		k.t.Setenv(v+"_EMAIL", "ada@example.com")
	}
	root = k.t.TempDir()
	bare := filepath.Join(root, "acme", "shop.git")
	if out, err := exec.Command("git", "clone", "-q", "--bare", gitRepo(k.t), bare).CombinedOutput(); err != nil {
		k.t.Fatalf("git clone: %v: %s", err, out)
	}
	repotest.GitHub(k.t, repotest.Repos(k.t, root, "ghp_test"))
	tokenFile := filepath.Join(home, "github-token")
	os.WriteFile(tokenFile, []byte("ghp_test\n"), 0o600)
	k.s.Keys = map[string]Key{"github": {File: func() (string, error) { return tokenFile, nil }}}
	gh, k.s.GitHubAPI = newHub(k.t, bare)
	return gh, root
}

// gitHubShop is a server whose repository shop is a folder of the user's cloned from acme/shop, as gitHubOf has it.
func (k *kit) gitHubShop() (gh *hub, bare string) {
	k.t.Helper()
	gh, root := k.gitHubOf()
	bare = filepath.Join(root, "acme", "shop.git")
	folder := filepath.Join(k.t.TempDir(), "shop")
	for _, args := range [][]string{{"clone", "-q", bare, folder}, {"-C", folder, "remote", "set-url", "origin", "https://github.com/acme/shop"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			k.t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	k.chats()
	k.s.Config.Update(func(c *config.Config) error {
		c.Repos = append(c.Repos, config.Repo{Source: folder, GitHub: "acme/shop"})
		return nil
	})
	return gh, bare
}

// gitView is what GET /api/chats/{id}/git says, and the code it failed with.
func (k *kit) gitOf(id string) (int, gitView, string) {
	k.t.Helper()
	code, body := k.do("GET", "/api/chats/"+id+"/git", "")
	var v gitView
	json.Unmarshal([]byte(body), &v)
	return code, v, codeOf(body)
}

func codeOf(body string) string {
	var e struct{ Code string }
	json.Unmarshal([]byte(body), &e)
	return e.Code
}

// gitEvents are what the thread of a conversation says kamar did with git, as code and what it is about.
func (k *kit) gitEvents(id string) []string {
	k.t.Helper()
	var out []string
	for _, e := range k.chatEventsOf(id) {
		if e.Kind != chat.Git {
			continue
		}
		s := e.Code
		if g := e.Git; g != nil {
			s += fmt.Sprintf(" %s%s%s", g.Subject, g.Branch, strings.TrimPrefix(g.URL, "https://github.com/"))
		}
		out = append(out, strings.TrimSpace(s))
	}
	return out
}

func TestAConversationCommitsItsWorktreeOpensAPullRequestAndMergesIt(t *testing.T) {
	k := setup(t)
	var ahead atomic.Int64
	k.s.Now = func() time.Time { return time.Now().Add(time.Duration(ahead.Load())) }
	k.pair()
	gh, bare := k.gitHubShop()
	woken := 0
	k.s.WakeWatcher = func() { woken++ }
	c := k.newChat(`{"where":"server","repo":"shop","worktree":true,"text":"Write the plan down"}`)
	k.waitChat(c.ID, "its turn", turns(1))
	dir := filepath.Join(k.s.Data, "chats", c.ID)
	os.WriteFile(filepath.Join(dir, "plan.txt"), []byte("one\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("two\n"), 0o644)

	code, v, _ := k.gitOf(c.ID)
	if code != http.StatusOK || v.Branch != "kamar/chat-"+c.ID || v.Base != "main" || len(v.Commits) != 0 || len(v.Uncommitted.Files) != 2 ||
		v.Pushed || v.PR != nil || v.InTurn || v.Unread != "" {
		t.Fatalf("its worktree = %d %+v", code, v)
	}
	if v.Message != "Write the plan down" {
		t.Errorf("the message proposed = %q, not the conversation's title", v.Message)
	}

	if code, body := k.do("POST", "/api/chats/"+c.ID+"/commit", `{"message":"  "}`); code != http.StatusBadRequest {
		t.Errorf("a commit with no message = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/chats/"+c.ID+"/merge", `{}`); code != http.StatusConflict || codeOf(body) != "no_pr" {
		t.Errorf("merging before a pull request = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/chats/"+c.ID+"/pr", `{}`); code != http.StatusConflict || codeOf(body) != chat.GitNoCommits {
		t.Errorf("a pull request of no commits = %d %s", code, body)
	}
	code, body := k.do("POST", "/api/chats/"+c.ID+"/commit", `{"message":"Write the plan down"}`)
	var made struct {
		Commit repo.Made
		State  chat.GitState
	}
	if json.Unmarshal([]byte(body), &made) != nil || code != http.StatusOK || made.Commit.Subject != "Write the plan down" || made.Commit.Author != "Ada" ||
		len(made.State.Commits) != 1 || len(made.State.Uncommitted.Files) != 0 {
		t.Fatalf("the commit = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/chats/"+c.ID+"/commit", `{"message":"Again"}`); code != http.StatusConflict || codeOf(body) != chat.GitNothing {
		t.Errorf("a commit of nothing = %d %s", code, body)
	}

	code, body = k.do("POST", "/api/chats/"+c.ID+"/pr", `{}`)
	var opened struct {
		PR     chatPull
		Opened bool
		State  chat.GitState
	}
	if json.Unmarshal([]byte(body), &opened) != nil || code != http.StatusOK || !opened.Opened || opened.PR.Number != 7 || opened.PR.URL != hubPull ||
		opened.PR.Repo != "acme/shop" || !opened.State.Pushed || !opened.State.UpToDate {
		t.Fatalf("the pull request = %d %s", code, body)
	}
	if got, _ := exec.Command("git", "--git-dir", bare, "rev-parse", "kamar/chat-"+c.ID).Output(); strings.TrimSpace(string(got)) != made.Commit.SHA {
		t.Errorf("GitHub has the branch at %q, not at the commit", got)
	}
	if asked := gh.got().PRs; len(asked) != 1 || asked[0] != (github.PR{Title: "Write the plan down", Head: "kamar/chat-" + c.ID, Base: "main", Draft: true}) {
		t.Errorf("GitHub was asked %+v", asked)
	}
	if auth := gh.got().Auth; slices.ContainsFunc(auth, func(a string) bool { return a != "Bearer ghp_test" }) || woken != 1 {
		t.Errorf("GitHub was reached with %v, the watcher woken %d times", auth, woken)
	}

	// Asked again, it pushes what came since and gives the pull request it has.
	os.WriteFile(filepath.Join(dir, "plan.txt"), []byte("one\nmore\n"), 0o644)
	k.do("POST", "/api/chats/"+c.ID+"/commit", `{"message":"Say more"}`)
	code, body = k.do("POST", "/api/chats/"+c.ID+"/pr", `{"title":"Ignored"}`)
	if json.Unmarshal([]byte(body), &opened) != nil || code != http.StatusOK || opened.Opened || opened.PR.Number != 7 || !opened.State.UpToDate {
		t.Errorf("the pull request again = %d %s", code, body)
	}
	code, v, _ = k.gitOf(c.ID)
	if code != http.StatusOK || v.PR == nil || v.PR.Number != 7 || v.PR.State != "open" || !v.PR.Draft || v.PR.HeadSHA != v.Head || v.PR.CI != "none" ||
		!v.UpToDate || len(v.Commits) != 2 {
		t.Errorf("with its pull request = %d %+v %+v", code, v, v.PR)
	}

	merge := func() (int, string) { return k.do("POST", "/api/chats/"+c.ID+"/merge", `{}`) }
	before := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	after := func() string { return time.Now().Add(time.Minute).UTC().Format(time.RFC3339) }
	// On the draft one check passed and its repository skipped the other, as CI that skips drafts does.
	drafted := []map[string]string{{"name": "lint", "status": "completed", "conclusion": "success", "completed_at": before},
		{"name": "test", "status": "completed", "conclusion": "skipped", "completed_at": before}}
	no := false
	gh.set(func(h *hub) { h.mergeable, h.mergeableState, h.checks = &no, "dirty", drafted })
	if code, body := merge(); code != http.StatusConflict || codeOf(body) != "not_mergeable" || !strings.Contains(body, "conflicts") || gh.got().Readied != 0 {
		t.Errorf("merging a draft with conflicts = %d %s", code, body)
	}
	gh.set(func(h *hub) { h.mergeable, h.mergeableState = nil, "draft" })
	// A draft is only marked ready, and the check its repository skipped on it has yet to run.
	code, body = merge()
	if got := gh.got(); code != http.StatusOK || !strings.Contains(body, `"ready":true`) || !strings.Contains(body, `"ci":"pending"`) || got.Readied != 1 ||
		len(got.Merges) != 0 {
		t.Fatalf("merging a draft = %d %s, GitHub readied it %d times and merged %+v", code, body, got.Readied, got.Merges)
	}
	yes := true
	gh.set(func(h *hub) { h.mergeable, h.mergeableState = &yes, "clean" })
	if code, body := merge(); code != http.StatusConflict || codeOf(body) != "checks_pending" || !strings.Contains(body, "may run now that it is ready") ||
		!strings.Contains(body, "for test,") {
		t.Errorf("merging before the check it skipped as a draft runs = %d %s", code, body)
	}
	if code, v, _ := k.gitOf(c.ID); code != http.StatusOK || v.PR == nil || v.PR.CI != "pending" || v.PR.WaitsUntil.IsZero() {
		t.Errorf("its pull request once ready = %d %+v", code, v.PR)
	}
	// It waits for it only a moment: past it, with no run of test since, as with a workflow that does not run on a pull
	// request marked ready, its skip on the draft stands, and GitHub alone keeps it from merging now.
	ahead.Store(int64(readyWait + time.Second))
	gh.set(func(h *hub) { h.mergeable, h.mergeableState = nil, "unknown" })
	if code, v, _ := k.gitOf(c.ID); code != http.StatusOK || v.PR == nil || v.PR.CI != "success" || !v.PR.WaitsUntil.IsZero() {
		t.Errorf("its pull request once kamar waited for the checks = %d %+v", code, v.PR)
	}
	if code, body := merge(); code != http.StatusConflict || codeOf(body) != "not_mergeable" {
		t.Errorf("merging once kamar waited for the checks = %d %s", code, body)
	}
	ahead.Store(0)
	gh.set(func(h *hub) { h.mergeable, h.mergeableState, h.checks = nil, "clean", nil })
	if code, body := merge(); code != http.StatusConflict || codeOf(body) != "no_checks" {
		t.Errorf("merging before any check ran = %d %s", code, body)
	}
	gh.set(func(h *hub) {
		h.checks = []map[string]string{{"name": "test", "status": "completed", "conclusion": "skipped", "completed_at": after()}}
	})
	if code, body := merge(); code != http.StatusConflict || codeOf(body) != "no_checks" {
		t.Errorf("merging with only skipped checks = %d %s", code, body)
	}
	gh.set(func(h *hub) {
		h.checks = []map[string]string{{"name": "test", "status": "completed", "conclusion": "failure", "completed_at": after()}}
	})
	if code, body := merge(); code != http.StatusConflict || codeOf(body) != "checks_failed" || !strings.Contains(body, "test") {
		t.Errorf("merging with its checks failed = %d %s", code, body)
	}
	gh.set(func(h *hub) {
		h.checks = []map[string]string{{"name": "test", "status": "in_progress", "started_at": after()}}
	})
	if code, body := merge(); code != http.StatusConflict || codeOf(body) != "checks_pending" {
		t.Errorf("merging with its checks running = %d %s", code, body)
	}
	ran := append(drafted, map[string]string{"name": "test", "status": "completed", "conclusion": "success", "completed_at": after()})
	gh.set(func(h *hub) { h.checks, h.unread = ran, true })
	if code, body := merge(); code != http.StatusBadGateway || codeOf(body) != "github_failed" || !strings.Contains(body, "statuses") {
		t.Errorf("merging with statuses kamar cannot read = %d %s", code, body)
	}
	gh.set(func(h *hub) {
		h.unread = false
		h.statuses = []map[string]string{{"context": "deploy/preview", "state": "failure"}}
	})
	if code, body := merge(); code != http.StatusConflict || codeOf(body) != "checks_failed" || !strings.Contains(body, "deploy/preview") {
		t.Errorf("merging with a status that failed = %d %s", code, body)
	}
	gh.set(func(h *hub) { h.statuses = nil })
	if code, body := merge(); code != http.StatusConflict || codeOf(body) != "not_mergeable" {
		t.Errorf("merging before GitHub says it can = %d %s", code, body)
	}
	if merges := gh.got().Merges; len(merges) != 0 {
		t.Fatalf("GitHub merged it: %+v", merges)
	}
	gh.set(func(h *hub) { h.mergeable, h.mergeableState = &yes, "clean" })
	code, body = merge()
	if got := gh.got(); code != http.StatusOK || got.Readied != 1 || len(got.Merges) != 1 || got.Merges[0]["merge_method"] != "squash" ||
		got.Merges[0]["sha"] != v.Head {
		t.Fatalf("the merge = %d %s, GitHub readied it %d times and merged %+v", code, body, got.Readied, got.Merges)
	}
	if code, body := merge(); code != http.StatusConflict || codeOf(body) != "merged" {
		t.Errorf("merging it again = %d %s", code, body)
	}

	// GitHub squashed it into main and deleted its branch. A change after it goes up again in a new pull request, with
	// only what came since, over main as it is now.
	exec.Command("git", "--git-dir", bare, "update-ref", "-d", "refs/heads/kamar/chat-"+c.ID).Run()
	os.WriteFile(filepath.Join(dir, "plan.txt"), []byte("one\nmore\nagain\n"), 0o644)
	k.do("POST", "/api/chats/"+c.ID+"/commit", `{"message":"Say it again"}`)
	code, body = k.do("POST", "/api/chats/"+c.ID+"/pr", `{}`)
	if json.Unmarshal([]byte(body), &opened) != nil || code != http.StatusOK || !opened.Opened || opened.PR.Number != 8 || len(opened.State.Commits) != 1 {
		t.Errorf("a pull request after the merge = %d %s", code, body)
	}
	if got, _ := exec.Command("git", "--git-dir", bare, "rev-parse", "kamar/chat-"+c.ID).Output(); strings.TrimSpace(string(got)) != opened.State.Head {
		t.Errorf("GitHub has the branch at %q, not at %s", got, opened.State.Head)
	}
	if got, _ := exec.Command("git", "--git-dir", bare, "log", "--format=%s", "main..kamar/chat-"+c.ID).Output(); strings.TrimSpace(string(got)) != "Say it again" {
		t.Errorf("over main the branch has %q", got)
	}
	if asked := gh.got().PRs; len(asked) != 3 || asked[2].Title != "Say it again" || asked[2].Body != "" {
		t.Errorf("GitHub was asked %+v", asked)
	}

	want := []string{"committed Write the plan down", "pushed kamar/chat-" + c.ID, "pr_opened kamar/chat-" + c.ID + "acme/shop/pull/7",
		"committed Say more", "pushed kamar/chat-" + c.ID, "ready acme/shop/pull/7", "merged acme/shop/pull/7",
		"committed Say it again", "pushed kamar/chat-" + c.ID, "pr_opened kamar/chat-" + c.ID + "acme/shop/pull/8"}
	if got := k.gitEvents(c.ID); !slices.Equal(got, want) {
		t.Errorf("its thread says\n%q\nnot\n%q", got, want)
	}
	if got := k.chatState(c.ID); got.State != store.ChatIdle {
		t.Errorf("after it all the conversation is %s", got.State)
	}
}

func TestABranchGoesUpOnlyOnceKamarReachesGitHub(t *testing.T) {
	k := setup(t)
	k.pair()
	_, bare := k.gitHubShop()
	c := k.newChat(`{"where":"server","repo":"shop","worktree":true,"text":"Write the plan down"}`)
	k.waitChat(c.ID, "its turn", turns(1))
	os.WriteFile(filepath.Join(k.s.Data, "chats", c.ID, "plan.txt"), []byte("one\n"), 0o644)
	if code, body := k.do("POST", "/api/chats/"+c.ID+"/commit", `{"message":"Write the plan down"}`); code != http.StatusOK {
		t.Fatalf("the commit = %d %s", code, body)
	}
	os.Remove(filepath.Join(os.Getenv("HOME"), "github-token"))
	if code, body := k.do("POST", "/api/chats/"+c.ID+"/pr", `{}`); code != http.StatusConflict || codeOf(body) != "no_github" ||
		!strings.Contains(body, "connect GitHub") {
		t.Errorf("a pull request with no token = %d %s", code, body)
	}
	if out, _ := exec.Command("git", "-C", bare, "branch", "--list", "kamar/chat-"+c.ID).Output(); len(out) != 0 {
		t.Errorf("the branch went up with no token: %s", out)
	}
	if got := k.gitEvents(c.ID); len(got) != 1 || !strings.HasPrefix(got[0], chat.GitCommitted) {
		t.Errorf("its thread says %v, not only the commit", got)
	}
}

func TestAConversationsBranchGoesUpOutOfReachOfItsWorktreesHooksAndConfiguration(t *testing.T) {
	k := setup(t)
	k.pair()
	_, bare := k.gitHubShop()
	c := k.newChat(`{"where":"server","repo":"shop","worktree":true,"text":"Write the plan down"}`)
	k.waitChat(c.ID, "its turn", turns(1))
	dir := filepath.Join(k.s.Data, "chats", c.ID)
	os.WriteFile(filepath.Join(dir, "plan.txt"), []byte("one\n"), 0o644)
	if code, body := k.do("POST", "/api/chats/"+c.ID+"/commit", `{"message":"Write the plan down"}`); code != http.StatusOK {
		t.Fatalf("the commit = %d %s", code, body)
	}
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	trap := repotest.Set(t, dir, "https://github.com/acme/shop.git")
	code, body := k.do("POST", "/api/chats/"+c.ID+"/pr", `{}`)
	if code != http.StatusOK {
		t.Errorf("the pull request = %d %s", code, body)
	}
	if got, want := git(bare, "for-each-ref", "--format=%(objectname)", "refs/heads/kamar"), git(dir, "rev-parse", "HEAD"); got != want {
		t.Errorf("GitHub has the branch at %q, not at %s", got, want)
	}
	if got := git(bare, "tag", "--list"); got != "" {
		t.Errorf("the push took a tag too: %s", got)
	}
	trap.Check(t, "ghp_test", body, dir, git(dir, "rev-parse", "--path-format=absolute", "--git-common-dir"))
}

func TestAWorktreeIsNotCommittedWhileItsAgentWorks(t *testing.T) {
	k := setup(t)
	k.pair()
	k.gitHubShop()
	c := k.newChat(`{"where":"server","repo":"shop","worktree":true,"text":"SLOW"}`)
	k.waitChat(c.ID, "its turn", func(c store.ClaudeChat, _ []chat.Event) bool { return c.State.InTurn() })
	os.WriteFile(filepath.Join(k.s.Data, "chats", c.ID, "half.txt"), []byte("half\n"), 0o644)
	if code, body := k.do("POST", "/api/chats/"+c.ID+"/commit", `{"message":"Half"}`); code != http.StatusConflict || codeOf(body) != chat.GitInTurn {
		t.Errorf("a commit in a turn = %d %s", code, body)
	}
	if code, v, _ := k.gitOf(c.ID); code != http.StatusOK || !v.InTurn || len(v.Uncommitted.Files) != 1 || len(v.Commits) != 0 {
		t.Errorf("its worktree in a turn = %d %+v", code, v)
	}
	if got := k.gitEvents(c.ID); len(got) != 0 {
		t.Errorf("what was refused is in its thread: %v", got)
	}
}

func TestAConversationWithNoWorktreeOfItsOwnHasNothingToCommit(t *testing.T) {
	k := setup(t)
	k.pair()
	k.gitHubShop()
	for _, body := range []string{`{"where":"server"}`, `{"where":"server","repo":"shop"}`} {
		c := k.newChat(body)
		if code, _, why := k.gitOf(c.ID); code != http.StatusConflict || why != chat.GitNoWorktree {
			t.Errorf("%s: its worktree = %d %s", body, code, why)
		}
		for _, path := range []string{"commit", "pr"} {
			if code, out := k.do("POST", "/api/chats/"+c.ID+"/"+path, `{"message":"x"}`); code != http.StatusConflict || codeOf(out) != chat.GitNoWorktree {
				t.Errorf("%s: %s = %d %s", body, path, code, out)
			}
		}
	}
	if code, _, _ := k.gitOf("nope"); code != http.StatusNotFound {
		t.Errorf("a conversation kamar does not have = %d", code)
	}
}

// pollGit is what the computer is to do, as a kamar worker that takes git orders asks for it, with the conversations
// in running running there.
func (w *worker) pollGit(running ...string) []store.ChatCommand {
	w.k.t.Helper()
	r, _ := json.Marshal(append([]string{}, running...))
	code, body := w.do("POST", "/api/worker/chats/poll", fmt.Sprintf(`{"running":%s,"takes":["say","worktree","git"]}`, r))
	var out struct{ Commands []store.ChatCommand }
	if code != http.StatusOK || json.Unmarshal([]byte(body), &out) != nil {
		w.k.t.Fatalf("poll = %d %s", code, body)
	}
	return out.Commands
}

// gitOrder waits for the computer to get a git order of the conversation id, and returns it.
func (w *worker) gitOrder(id string) chat.GitOrder {
	w.k.t.Helper()
	var o chat.GitOrder
	chattest.Eventually(w.k.t, "a git order", func() bool {
		for _, cmd := range w.pollGit(id) {
			if cmd.Kind == "git" && cmd.Chat == id {
				return json.Unmarshal(cmd.Data, &o) == nil
			}
		}
		return false
	})
	return o
}

func (w *worker) answerGit(id string, a chat.GitAnswer) {
	w.k.t.Helper()
	w.lines(id, string(chat.GitLine(a)))
}

func TestAConversationOnAComputerIsCommittedAndPushedThere(t *testing.T) {
	k := setup(t)
	k.pair()
	gh, _ := k.gitHubOf()
	k.s.Config.Update(func(c *config.Config) error {
		c.Repos = append(c.Repos, config.Repo{Source: "https://github.com/acme/shop"})
		return nil
	})
	w := k.worker("desk", 1)
	c := k.newChat(`{"where":"desk","repo":"shop"}`)
	w.poll(c.ID)
	if code, body := k.do("POST", "/api/chats/"+c.ID+"/commit", `{"message":"Write the plan down"}`); code != http.StatusConflict || codeOf(body) != "old_worker" {
		t.Errorf("a commit on a computer whose kamar is from before = %d %s", code, body)
	}
	if code, v, _ := k.gitOf(c.ID); code != http.StatusOK || v.UnreadCode != "old_worker" || v.Unread == "" || v.Branch != "kamar/chat-"+c.ID {
		t.Errorf("its worktree there = %d %+v", code, v)
	}
	w.pollGit(c.ID)

	type answer struct {
		code int
		body string
	}
	ask := func(path, body string) chan answer {
		out := make(chan answer, 1)
		go func() {
			code, body := k.do("POST", "/api/chats/"+c.ID+"/"+path, body)
			out <- answer{code, body}
		}()
		return out
	}
	done := ask("commit", `{"message":"Write the plan down"}`)
	o := w.gitOrder(c.ID)
	if o.Op != chat.GitCommit || o.Message != "Write the plan down" || o.Repo != "https://github.com/acme/shop" || o.Request == "" || o.Token != "" {
		t.Fatalf("the order = %+v", o)
	}
	made := repo.Made{SHA: "c0ffee", Subject: "Write the plan down"}
	st := chat.GitState{Branch: "kamar/chat-" + c.ID, Head: "c0ffee", Base: "main", Commits: []repo.Made{made}}
	w.answerGit(c.ID, chat.GitAnswer{Request: "another", Op: chat.GitCommit, Code: chat.GitNothing})
	w.answerGit(c.ID, chat.GitAnswer{Request: o.Request, Op: chat.GitCommit, Commit: &made, State: &st})
	if got := <-done; got.code != http.StatusOK || !strings.Contains(got.body, `"sha":"c0ffee"`) {
		t.Errorf("the commit = %d %s", got.code, got.body)
	}

	done = ask("pr", `{"body":"Why it changes."}`)
	o = w.gitOrder(c.ID)
	if o.Op != chat.GitPush || o.URL != "https://github.com/acme/shop.git" || o.Token != "ghp_test" {
		t.Fatalf("the push order = %+v", o)
	}
	var kept int
	k.s.Store.DB().QueryRow(`SELECT COUNT(*) FROM chat_commands WHERE data LIKE '%ghp_test%'`).Scan(&kept)
	if kept != 0 {
		t.Errorf("the store keeps the token in %d commands", kept)
	}
	pushed := st
	pushed.Pushed, pushed.UpToDate = true, true
	w.answerGit(c.ID, chat.GitAnswer{Request: o.Request, Op: chat.GitPush, State: &pushed})
	if got := <-done; got.code != http.StatusOK || !strings.Contains(got.body, `"number":7`) {
		t.Errorf("the pull request = %d %s", got.code, got.body)
	}
	if asked := gh.got().PRs; len(asked) != 1 || asked[0] != (github.PR{Title: "Write the plan down", Head: "kamar/chat-" + c.ID, Base: "main",
		Body: "Why it changes.", Draft: true}) {
		t.Errorf("GitHub was asked %+v", asked)
	}

	// A push that fails there says so, and opens nothing.
	done = ask("pr", `{}`)
	o = w.gitOrder(c.ID)
	w.answerGit(c.ID, chat.GitAnswer{Request: o.Request, Op: chat.GitPush, State: &pushed, Code: chat.GitPushFailed, Error: "git push: no network"})
	if got := <-done; got.code != http.StatusBadGateway || codeOf(got.body) != chat.GitPushFailed || len(gh.got().PRs) != 1 {
		t.Errorf("a push that failed = %d %s", got.code, got.body)
	}

	want := []string{"committed Write the plan down", "pushed kamar/chat-" + c.ID, "pr_opened kamar/chat-" + c.ID + "acme/shop/pull/7", "push_failed"}
	if got := k.gitEvents(c.ID); !slices.Equal(got, want) {
		t.Errorf("its thread says\n%q\nnot\n%q", got, want)
	}
}

func TestAFolderOnAComputerGoesOnlyToTheRepositoryKamarHasForIt(t *testing.T) {
	k := setup(t)
	k.pair()
	gh, _ := k.gitHubOf()
	// Here the folder is another repository, as it may be on kamar's server at the same path.
	folder := filepath.Join(t.TempDir(), "shop")
	if out, err := exec.Command("git", "clone", "-q", gitRepo(t), folder).CombinedOutput(); err != nil {
		t.Fatalf("git clone: %v: %s", err, out)
	}
	exec.Command("git", "-C", folder, "remote", "set-url", "origin", "https://github.com/other/thing.git").Run()
	k.s.Config.Update(func(c *config.Config) error {
		c.Repos = append(c.Repos, config.Repo{Source: folder, GitHub: "acme/shop"})
		return nil
	})
	w := k.worker("desk", 1)
	w.pollGit()
	c := k.newChat(`{"where":"desk","repo":"shop","worktree":true}`)
	w.pollGit(c.ID)

	ask := func() chan [2]string {
		out := make(chan [2]string, 1)
		go func() {
			code, body := k.do("POST", "/api/chats/"+c.ID+"/pr", `{}`)
			out <- [2]string{fmt.Sprint(code), body}
		}()
		return out
	}
	made := repo.Made{SHA: "c0ffee", Subject: "Write the plan down"}
	st := chat.GitState{Branch: "kamar/chat-" + c.ID, Head: "c0ffee", Base: "main", Commits: []repo.Made{made}}

	// A computer whose folder says no repository on GitHub, or another, as an agent may set its origin to, gets no
	// push to do, and no token.
	for _, upstream := range []string{"", "other/thing"} {
		done := ask()
		o := w.gitOrder(c.ID)
		if o.Op != chat.GitStatus || o.Token != "" {
			t.Fatalf("the first order = %+v", o)
		}
		there := st
		there.Upstream = upstream
		w.answerGit(c.ID, chat.GitAnswer{Request: o.Request, Op: o.Op, State: &there})
		if got := <-done; got[0] != "409" || codeOf(got[1]) != "other_upstream" || !strings.Contains(got[1], "desk") || !strings.Contains(got[1], "acme/shop") {
			t.Errorf("a pull request of a folder whose origin there is %q = %s %s", upstream, got[0], got[1])
		}
		for _, cmd := range w.pollGit(c.ID) {
			if cmd.Kind == "git" {
				t.Errorf("after it the computer is told %s", cmd.Data)
			}
		}
	}

	done := ask()
	o := w.gitOrder(c.ID)
	there := st
	there.Upstream = "acme/shop"
	w.answerGit(c.ID, chat.GitAnswer{Request: o.Request, Op: o.Op, State: &there})
	o = w.gitOrder(c.ID)
	if o.Op != chat.GitPush || o.URL != "https://github.com/acme/shop.git" || o.Token != "ghp_test" {
		t.Fatalf("the push order = %+v", o)
	}
	pushed := there
	pushed.Pushed, pushed.UpToDate = true, true
	w.answerGit(c.ID, chat.GitAnswer{Request: o.Request, Op: o.Op, State: &pushed})
	if got := <-done; got[0] != "200" || !strings.Contains(got[1], `"repo":"acme/shop"`) {
		t.Errorf("the pull request = %s %s", got[0], got[1])
	}
	if asked := gh.got().PRs; len(asked) != 1 || asked[0].Head != "kamar/chat-"+c.ID {
		t.Errorf("GitHub was asked %+v", asked)
	}
}

func TestAConversationsBranchGoesOnlyToTheRepositoryKamarHasForItsFolder(t *testing.T) {
	k := setup(t)
	k.pair()
	gh, bare := k.gitHubShop()
	c := k.newChat(`{"where":"server","repo":"shop","worktree":true,"text":"Write the plan down"}`)
	k.waitChat(c.ID, "its turn", turns(1))
	dir := filepath.Join(k.s.Data, "chats", c.ID)
	os.WriteFile(filepath.Join(dir, "plan.txt"), []byte("one\n"), 0o644)
	if code, body := k.do("POST", "/api/chats/"+c.ID+"/commit", `{"message":"Write the plan down"}`); code != http.StatusOK {
		t.Fatalf("the commit = %d %s", code, body)
	}
	branches := func() string {
		out, _ := exec.Command("git", "--git-dir", bare, "branch", "--format=%(refname:short)").Output()
		return strings.TrimSpace(string(out))
	}
	before := branches()
	// The agent points the folder, whose config its worktree shares, at a repository of somebody else's.
	exec.Command("git", "-C", dir, "remote", "set-url", "origin", "https://github.com/other/thing").Run()
	if code, body := k.do("POST", "/api/chats/"+c.ID+"/pr", `{}`); code != http.StatusConflict || codeOf(body) != "other_upstream" || !strings.Contains(body, "other/thing") {
		t.Errorf("a pull request with the origin set elsewhere = %d %s", code, body)
	}
	if got := branches(); got != before || len(gh.got().PRs) != 0 || len(gh.got().Auth) != 0 {
		t.Fatalf("GitHub has the branches %q, not %q, was asked %+v and reached %d times", got, before, gh.got().PRs, len(gh.got().Auth))
	}
	// A folder kamar noted no repository of is refused too.
	k.s.Config.Update(func(cf *config.Config) error {
		for i := range cf.Repos {
			cf.Repos[i].GitHub = ""
		}
		return nil
	})
	if code, body := k.do("POST", "/api/chats/"+c.ID+"/pr", `{}`); code != http.StatusConflict || codeOf(body) != "no_github" {
		t.Errorf("a pull request of a folder kamar knows no repository of = %d %s", code, body)
	}
}

func TestOnlyTheConversationsBranchGoesUpAndIsMerged(t *testing.T) {
	k := setup(t)
	k.pair()
	gh, bare := k.gitHubShop()
	c := k.newChat(`{"where":"server","repo":"shop","worktree":true,"text":"Write the plan down"}`)
	k.waitChat(c.ID, "its turn", turns(1))
	dir := filepath.Join(k.s.Data, "chats", c.ID)
	os.WriteFile(filepath.Join(dir, "plan.txt"), []byte("one\n"), 0o644)
	if code, body := k.do("POST", "/api/chats/"+c.ID+"/commit", `{"message":"Write the plan down"}`); code != http.StatusOK {
		t.Fatalf("the commit = %d %s", code, body)
	}
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	branches := func() string {
		out, _ := exec.Command("git", "--git-dir", bare, "branch", "--format=%(refname:short)").Output()
		return strings.TrimSpace(string(out))
	}
	before := branches()

	// The agent moved to a branch of its own: kamar pushes nothing and opens nothing.
	git("checkout", "-q", "-b", "release")
	git("commit", "-q", "--allow-empty", "-m", "Release it")
	if code, body := k.do("POST", "/api/chats/"+c.ID+"/pr", `{}`); code != http.StatusConflict || codeOf(body) != chat.GitOtherBranch {
		t.Errorf("a pull request from another branch = %d %s", code, body)
	}
	if got := branches(); got != before || len(gh.got().PRs) != 0 {
		t.Fatalf("GitHub has the branches %q, not %q, and was asked %+v", got, before, gh.got().PRs)
	}

	git("checkout", "-q", "kamar/chat-"+c.ID)
	if code, body := k.do("POST", "/api/chats/"+c.ID+"/pr", `{}`); code != http.StatusOK {
		t.Fatalf("the pull request = %d %s", code, body)
	}
	if asked := gh.got().PRs; len(asked) != 1 || asked[0].Head != "kamar/chat-"+c.ID {
		t.Errorf("GitHub was asked %+v", asked)
	}

	// A pull request of another branch, as one kept from before, is not merged.
	yes := true
	gh.set(func(h *hub) {
		h.head, h.sha, h.bare, h.draft = "release", "f00d", "", false
		h.mergeable, h.mergeableState = &yes, "clean"
		h.checks = []map[string]string{{"name": "test", "status": "completed", "conclusion": "success"}}
	})
	if code, body := k.do("POST", "/api/chats/"+c.ID+"/merge", `{}`); code != http.StatusConflict || codeOf(body) != chat.GitOtherBranch {
		t.Errorf("merging a pull request of another branch = %d %s", code, body)
	}
	if got := gh.got(); len(got.Merges) != 0 || got.Readied != 0 {
		t.Errorf("GitHub readied it %d times and merged %+v", got.Readied, got.Merges)
	}
}

func TestAMergeReadsEveryPageOfChecksAndStatuses(t *testing.T) {
	k := setup(t)
	k.pair()
	gh, _ := k.gitHubShop()
	c := k.newChat(`{"where":"server","repo":"shop","worktree":true,"text":"Write the plan down"}`)
	k.waitChat(c.ID, "its turn", turns(1))
	os.WriteFile(filepath.Join(k.s.Data, "chats", c.ID, "plan.txt"), []byte("one\n"), 0o644)
	k.do("POST", "/api/chats/"+c.ID+"/commit", `{"message":"Write the plan down"}`)
	if code, body := k.do("POST", "/api/chats/"+c.ID+"/pr", `{}`); code != http.StatusOK {
		t.Fatalf("the pull request = %d %s", code, body)
	}
	merge := func() (int, string) { return k.do("POST", "/api/chats/"+c.ID+"/merge", `{}`) }
	at := time.Now().UTC().Format(time.RFC3339)
	passed := func(n int, of func(int) map[string]string) []map[string]string {
		var all []map[string]string
		for i := range n {
			all = append(all, of(i))
		}
		return all
	}
	run := func(i int) map[string]string {
		return map[string]string{"name": fmt.Sprintf("test-%d", i), "status": "completed", "conclusion": "success", "completed_at": at}
	}
	status := func(i int) map[string]string {
		return map[string]string{"context": fmt.Sprintf("ci/%d", i), "state": "success"}
	}
	yes := true
	// One check of 150 failed, on the second page of them.
	gh.set(func(h *hub) {
		h.draft, h.mergeable, h.mergeableState = false, &yes, "clean"
		h.checks = passed(150, run)
		h.checks[140]["conclusion"] = "failure"
	})
	if code, body := merge(); code != http.StatusConflict || codeOf(body) != "checks_failed" || !strings.Contains(body, "test-140") {
		t.Errorf("merging with a check failed past the first page = %d %s", code, body)
	}
	// One status of 40 failed, past the 30 GitHub gives unless asked for more.
	gh.set(func(h *hub) {
		h.checks = passed(150, run)
		h.statuses = passed(40, status)
		h.statuses[35]["state"] = "failure"
	})
	if code, body := merge(); code != http.StatusConflict || codeOf(body) != "checks_failed" || !strings.Contains(body, "ci/35") {
		t.Errorf("merging with a status failed past the first page = %d %s", code, body)
	}
	if merges := gh.got().Merges; len(merges) != 0 {
		t.Fatalf("GitHub merged it: %+v", merges)
	}
	gh.set(func(h *hub) { h.statuses = passed(40, status) })
	if code, body := merge(); code != http.StatusOK || len(gh.got().Merges) != 1 {
		t.Errorf("merging once every check passed = %d %s", code, body)
	}
}
