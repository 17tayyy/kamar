package watch

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
)

// movedWorld is a Go repository whose main has IsWithinQuota in quota.go, called from handler.go, and the open pull
// request #7 of a task, which calls it too from a new function at the end of handler.go and whose gate is go vet.
// GitHub says #7 merges clean, with its checks green.
type movedWorld struct {
	src     string
	head7   string
	store   *store.Store
	watcher *Watcher
	repo    config.Repo
	taskID  string
	said    *[]string
	merged  int
}

const handlerGo = `package api

// Handle answers a webhook.
func Handle() bool { return IsWithinQuota() }

// The handlers of the webhooks follow.

// Each one answers one kind.
`

func newMovedWorld(t *testing.T) *movedWorld {
	t.Helper()
	m := &movedWorld{src: t.TempDir(), said: &[]string{}}
	write := func(file, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(m.src, file), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git(t, m.src, "init", "--quiet", "--initial-branch=main")
	write("go.mod", "module acme/api\n\ngo 1.21\n")
	write("quota.go", "package api\n\n// IsWithinQuota says whether the AI takes a new conversation.\nfunc IsWithinQuota() bool { return true }\n")
	write("handler.go", handlerGo)
	git(t, m.src, "add", ".")
	git(t, m.src, "commit", "--quiet", "-m", "A webhook handler")
	git(t, m.src, "switch", "--quiet", "-c", "b7")
	write("handler.go", handlerGo+"\n// Retry answers a webhook again.\nfunc Retry() bool { return IsWithinQuota() }\n")
	git(t, m.src, "commit", "--quiet", "-am", "Retry the webhooks")
	m.head7 = git(t, m.src, "rev-parse", "HEAD")
	git(t, m.src, "update-ref", "refs/pull/7/head", m.head7)
	git(t, m.src, "switch", "--quiet", "main")

	var err error
	if m.store, err = store.Open(filepath.Join(t.TempDir(), "kamar.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.store.Close() })
	task, _ := m.store.Add(store.Task{Source: m.src, Text: "Retry the webhooks", Gates: []gates.Gate{{Name: "vet", Command: "go vet ./..."}}})
	m.taskID = task.ID
	m.done(t)
	now := time.Now().UTC()
	if err := m.store.SavePull(store.Pull{Repo: "acme/api", TaskID: task.ID, Files: []github.File{{Path: "handler.go", Status: "modified"}},
		Pull: github.Pull{Number: 7, Title: "Retry the webhooks", State: "open", Head: "kamar/" + task.ID, HeadSHA: m.head7, Base: "main",
			Created: now, Updated: now}}); err != nil {
		t.Fatal(err)
	}

	api := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/check-runs"):
			fmt.Fprintf(rw, `{"check_runs":[{"id":1,"name":"test","status":"completed","conclusion":"success","head_sha":%q}]}`, m.head7)
		case strings.HasSuffix(r.URL.Path, "/status"):
			rw.Write([]byte(`{"statuses":[]}`))
		case r.URL.Path == "/repos/acme/api/pulls/7":
			fmt.Fprintf(rw, `{"state":"open","draft":false,"merged":false,"mergeable":true,"mergeable_state":"clean","head":{"sha":%q},"base":{"ref":"main","sha":"0"}}`, m.head7)
		default:
			http.NotFound(rw, r)
		}
	}))
	t.Cleanup(api.Close)
	m.repo = config.Repo{Source: m.src}
	m.watcher = &Watcher{
		Store:   m.store,
		Factory: factory.Factory{Data: t.TempDir()},
		Config:  config.Fixed(config.Config{Repos: []config.Repo{m.repo}}),
		GitHub: func(context.Context, string) (github.Repo, github.Client, error) {
			return github.Repo{Owner: "acme", Name: "api"}, github.Client{Token: "tok", API: api.URL}, nil
		},
		Say:   func(s string) { *m.said = append(*m.said, s) },
		fetch: func(github.Repo) string { return m.src },
	}
	// The first look only notes where kamar starts from.
	m.follow(t)
	return m
}

// done has the task's run end done, as it does after each round.
func (m *movedWorld) done(t *testing.T) {
	t.Helper()
	m.store.Start(m.taskID)
	if err := m.store.Finish(m.taskID, store.Done, []byte(`{"Worktree":{"Dir":"/w"},"Rounds":[{"Agent":{"SessionID":"s"}}]}`), ""); err != nil {
		t.Fatal(err)
	}
}

// merge has pull request number, which rewrites files as given, merge into main, as GitHub keeps it.
func (m *movedWorld) merge(t *testing.T, number int, title string, files map[string]string) {
	t.Helper()
	branch := fmt.Sprint("b", number)
	git(t, m.src, "switch", "--quiet", "-c", branch, "main")
	var changed []github.File
	for file, text := range files {
		if err := os.WriteFile(filepath.Join(m.src, file), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		changed = append(changed, github.File{Path: file, Status: "modified"})
	}
	git(t, m.src, "commit", "--quiet", "-am", title)
	head := git(t, m.src, "rev-parse", "HEAD")
	git(t, m.src, "switch", "--quiet", "main")
	git(t, m.src, "merge", "--quiet", "--no-ff", "-m", fmt.Sprintf("Merge pull request #%d", number), branch)
	m.merged++
	at := time.Now().UTC().Add(time.Duration(m.merged) * time.Minute)
	if err := m.store.SavePull(store.Pull{Repo: "acme/api", Files: changed, Pull: github.Pull{Number: number, Title: title, State: "closed",
		Head: branch, HeadSHA: head, Base: "main", MergeCommit: git(t, m.src, "rev-parse", "HEAD"), Merged: &at, Created: at, Updated: at}}); err != nil {
		t.Fatal(err)
	}
}

// rename has a pull request merge that renames IsWithinQuota, where it is defined and where main calls it.
func (m *movedWorld) rename(t *testing.T, number int, from, to string) {
	t.Helper()
	quota, _ := os.ReadFile(filepath.Join(m.src, "quota.go"))
	handler, _ := os.ReadFile(filepath.Join(m.src, "handler.go"))
	m.merge(t, number, fmt.Sprintf("Rename %s to %s", from, to), map[string]string{
		"quota.go":   strings.ReplaceAll(string(quota), from, to),
		"handler.go": strings.ReplaceAll(string(handler), from, to),
	})
}

func (m *movedWorld) follow(t *testing.T) store.Task {
	t.Helper()
	if err := m.watcher.Follow(context.Background()); err != nil {
		t.Fatal(err)
	}
	task, err := m.store.Get(m.taskID)
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func TestAMergedPullRequestThatBreaksATasksWithoutConflictHasItCatchUpAndAutomergeSayItsChecksAreStale(t *testing.T) {
	m := newMovedWorld(t)
	m.store.SetFlag(ByKamar("acme/api", 7), m.head7)
	m.store.SetFlag(AutoMerge("acme/api", 7), "squash")
	m.rename(t, 9, "IsWithinQuota", "AITakesNewConversations")
	tip := git(t, m.src, "rev-parse", "main")

	task := m.follow(t)
	if task.State != store.Queued || !strings.HasPrefix(task.Reply, BaseBroke+": #7, main, moved on to "+tip[:7]) {
		t.Fatalf("the task does not go on to bring #7 up to date: %s %q", task.State, task.Reply)
	}
	for _, want := range []string{"- #9 Rename IsWithinQuota to AITakesNewConversations", "- vet (exit 1)", "undefined: IsWithinQuota",
		"git fetch origin main, then git merge origin/main", "run your gates again"} {
		if !strings.Contains(task.Reply, want) {
			t.Errorf("the task is not told %q:\n%s", want, task.Reply)
		}
	}
	if replies, _ := m.store.RepliesOf(m.taskID); len(replies) != 1 || replies[0].By != store.ByKamar {
		t.Errorf("replies = %+v", replies)
	}
	if tries, _, _ := m.store.Flag("basebroke:" + m.taskID); !strings.HasPrefix(tries, "1 "+m.head7+" "+tip+" ") {
		t.Errorf("the try is not counted: %q", tries)
	}
	if m.watcher.Stale(context.Background(), task) {
		t.Errorf("the round is given back because #7 does not conflict")
	}

	p, _ := m.store.GetPull("acme/api", 7)
	v := Assess(m.store, m.repo, p)
	if !slices.Contains(v.Missing, Missing{Code: MissChecks, Detail: "stale"}) || v.Marked {
		t.Errorf("automerge does not say #7's checks are stale: %+v", v)
	}
	said := strings.Join(*m.said, "\n")
	for _, want := range []string{
		"acme/api#7's checks are stale: its gates fail on it merged into main as it is now (" + tip[:7] + "), after #9",
		"acme/api#7 no longer merges by itself: checks (stale)",
		"task " + m.taskID + " goes on to bring it up to date (1 of 2)",
	} {
		if !strings.Contains(said, want) {
			t.Errorf("kamar does not say %q:\n%s", want, said)
		}
	}
	t.Logf("automerge: %+v\nkamar said:\n%s\nthe task's reply:\n%s", v, said, task.Reply)

	m.done(t)
	if task := m.follow(t); task.State != store.Done {
		t.Errorf("the task goes on again with no new merge: %s", task.State)
	}
}

func TestAMergedPullRequestThatBreaksNothingStartsNoRound(t *testing.T) {
	m := newMovedWorld(t)
	handler, _ := os.ReadFile(filepath.Join(m.src, "handler.go"))
	m.merge(t, 10, "Say what Handle answers", map[string]string{
		"handler.go": strings.Replace(string(handler), "// Handle answers a webhook.", "// Handle answers a webhook, once.", 1),
	})
	tip := git(t, m.src, "rev-parse", "main")

	task := m.follow(t)
	if task.State != store.Done || task.Reply != "" {
		t.Fatalf("the task goes on: %s %q", task.State, task.Reply)
	}
	if replies, _ := m.store.RepliesOf(m.taskID); len(replies) != 0 {
		t.Errorf("replies = %+v", replies)
	}
	for _, flag := range []string{"basebroke:" + m.taskID, StaleChecks("acme/api", 7)} {
		if v, _, _ := m.store.Flag(flag); v != "" {
			t.Errorf("%s = %q", flag, v)
		}
	}
	p, _ := m.store.GetPull("acme/api", 7)
	if v := Assess(m.store, m.repo, p); slices.Contains(v.Missing, Missing{Code: MissChecks, Detail: "stale"}) {
		t.Errorf("automerge says #7's checks are stale: %+v", v)
	}
	said := strings.Join(*m.said, "\n")
	if !strings.Contains(said, "acme/api#7 still passes its gates merged into main as it is now ("+tip[:7]+"), after #10") {
		t.Errorf("kamar did not check #7:\n%s", said)
	}
	t.Logf("kamar said:\n%s", said)
}

func TestAMergedPullRequestThatTouchesNoneOfAPullRequestsFilesIsNotCheckedAgainstIt(t *testing.T) {
	m := newMovedWorld(t)
	m.merge(t, 11, "Raise the quota", map[string]string{"quota.go": "package api\n\nfunc IsWithinQuota() bool { return false }\n"})
	if task := m.follow(t); task.State != store.Done {
		t.Fatalf("the task goes on: %s", task.State)
	}
	if strings.Contains(strings.Join(*m.said, "\n"), "#7") {
		t.Errorf("kamar checked #7: %q", *m.said)
	}
}

func TestAtTheLimitABaseThatBreaksThePullRequestLeavesItToTheUser(t *testing.T) {
	m := newMovedWorld(t)
	names := []string{"IsWithinQuota", "AITakesNewConversations", "TakesConversations", "Takes"}
	for i := range BaseFixes {
		m.rename(t, 20+i, names[i], names[i+1])
		if task := m.follow(t); task.State != store.Queued {
			t.Fatalf("try %d: %s %q", i+1, task.State, task.Error)
		}
		m.done(t)
	}
	m.rename(t, 30, names[BaseFixes], names[BaseFixes+1])
	task := m.follow(t)
	if task.State != store.NeedsHuman || !strings.Contains(task.Error, "#7 still fails its gates merged into main after kamar had its agent bring it up to date 2 times") {
		t.Fatalf("at the limit the task does not wait for the user with why: %s %q", task.State, task.Error)
	}
	if replies, _ := m.store.RepliesOf(m.taskID); len(replies) != BaseFixes {
		t.Errorf("kamar had the task go on %d times", len(replies))
	}
	t.Logf("kamar said: %q\nthe task waits with: %s", *m.said, task.Error)
}
