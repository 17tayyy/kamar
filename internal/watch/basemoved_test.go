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
	gone    string
	head7   string
	store   *store.Store
	watcher *Watcher
	repo    config.Repo
	taskID  string
	said    *[]string
	merged  int
	// merges are the times kamar asked GitHub to merge #7.
	merges int
}

const handlerGo = `package api

// Handle answers a webhook.
func Handle() bool { return IsWithinQuota() }

// The handlers of the webhooks follow.

// Each one answers one kind.
`

func newMovedWorld(t *testing.T) *movedWorld {
	t.Helper()
	return newMovedWorldWith(t, "go vet ./...")
}

// newMovedWorldWith is newMovedWorld with the gate command given.
func newMovedWorldWith(t *testing.T, gate string) *movedWorld {
	t.Helper()
	return newMovedWorldOn(t, gate, "")
}

// newMovedWorldOn is newMovedWorldWith with the task run on the computer called machine, or on kamar's server when it
// is empty.
func newMovedWorldOn(t *testing.T, gate, machine string) *movedWorld {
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
	task, _ := m.store.Add(store.Task{Source: m.src, Text: "Retry the webhooks", Gates: []gates.Gate{{Name: "vet", Command: gate}}, Machine: machine})
	m.taskID = task.ID
	m.store.SetPR(task.ID, 7, "https://github.com/acme/api/pull/7")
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
		case r.Method == http.MethodPut && r.URL.Path == "/repos/acme/api/pulls/7/merge":
			m.merges++
			rw.Write([]byte(`{"merged":true}`))
		case strings.HasSuffix(r.URL.Path, "/status"):
			rw.Write([]byte(`{"statuses":[]}`))
		case r.URL.Path == "/repos/acme/api/pulls/7":
			state := map[bool]string{true: "closed", false: "open"}[m.gone != ""]
			fmt.Fprintf(rw, `{"state":%q,"draft":false,"merged":%v,"mergeable":true,"mergeable_state":"clean","head":{"sha":%q},"base":{"ref":"main","sha":"0"}}`,
				state, m.gone == "merged", m.head7)
		default:
			http.NotFound(rw, r)
		}
	}))
	t.Cleanup(api.Close)
	m.repo = config.Repo{Source: m.src, Gates: []string{"vet=" + gate}}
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
	m.watcher.Wait()
	task, err := m.store.Get(m.taskID)
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func TestAMergedPullRequestThatBreaksATasksWithoutConflictHasItCatchUpAndAutomergeSayItsChecksAreStale(t *testing.T) {
	m := newMovedWorld(t)
	// The user asked to merge #7 when ready: GitHub says it merges clean, with its checks green.
	m.store.SetFlag(AutoMerge("acme/api", 7), "squash")
	m.rename(t, 9, "IsWithinQuota", "AITakesNewConversations")
	tip := git(t, m.src, "rev-parse", "main")

	task := m.follow(t)
	if m.merges != 0 {
		t.Fatalf("kamar merged #7 with the checks it ran before #9: %d times", m.merges)
	}
	if task.State != store.Queued || !strings.HasPrefix(task.Reply, BaseBroke+": #7, main, moved on to "+tip[:7]) {
		t.Fatalf("the task does not go on to bring #7 up to date: %s %q", task.State, task.Reply)
	}
	for _, want := range []string{"- #9 Rename IsWithinQuota to AITakesNewConversations", "- vet (exit 1)", "undefined: IsWithinQuota",
		"Merge main into your branch with git merge origin/main: kamar fetched it before this round", "run your gates again"} {
		if !strings.Contains(task.Reply, want) {
			t.Errorf("the task is not told %q:\n%s", want, task.Reply)
		}
	}
	if replies, _ := m.store.RepliesOf(m.taskID); len(replies) != 1 || replies[0].By != store.ByKamar {
		t.Errorf("replies = %+v", replies)
	}
	if tries, _, _ := m.store.Flag("basefix:" + m.taskID); !strings.HasPrefix(tries, "1 "+m.head7+" "+tip+" ") {
		t.Errorf("the try is not counted: %q", tries)
	}
	if m.watcher.Stale(context.Background(), task) {
		t.Errorf("the round is given back because #7 does not conflict")
	}
	if checked, _, _ := m.store.Flag(BaseChecked("acme/api", 7)); checked == "" {
		t.Errorf("#7 is not kept as checked against #9")
	}

	p, _ := m.store.GetPull("acme/api", 7)
	v := Assess(m.store, m.repo, p)
	if !slices.Contains(v.Missing, Missing{Code: MissChecks, Detail: "stale"}) || v.Marked {
		t.Errorf("automerge does not say #7's checks are stale: %+v", v)
	}
	said := strings.Join(*m.said, "\n")
	for _, want := range []string{
		"acme/api#7's checks are stale: its gates fail on it merged into main as it is now (" + tip[:7] + "), after #9",
		"task " + m.taskID + " goes on to bring it up to date (1 of 2)",
		"acme/api#7 waits to be merged as asked: checks (stale)",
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
	if m.merges != 0 {
		t.Errorf("kamar merged #7 with its checks stale: %d times", m.merges)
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
	for _, flag := range []string{"basefix:" + m.taskID, StaleChecks("acme/api", 7)} {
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
	if task.State != store.NeedsHuman || !strings.Contains(task.Error, "#7 still fails its gates merged into main after kamar had its agent bring it up to date with its base 2 times") {
		t.Fatalf("at the limit the task does not wait for the user with why: %s %q", task.State, task.Error)
	}
	if replies, _ := m.store.RepliesOf(m.taskID); len(replies) != BaseFixes {
		t.Errorf("kamar had the task go on %d times", len(replies))
	}
	t.Logf("kamar said: %q\nthe task waits with: %s", *m.said, task.Error)
}

func TestTheTriesToCatchUpAreTheSameAsForAConflict(t *testing.T) {
	m := newMovedWorld(t)
	// #7's task already went on once to settle a conflict with main.
	m.store.SetFlag("basefix:"+m.taskID, "1 "+m.head7+" 0000000")
	m.rename(t, 9, "IsWithinQuota", "AITakesNewConversations")
	if task := m.follow(t); task.State != store.Queued {
		t.Fatalf("the task does not go on: %s", task.State)
	}
	m.done(t)
	m.rename(t, 10, "AITakesNewConversations", "TakesConversations")
	task := m.follow(t)
	if task.State != store.NeedsHuman {
		t.Fatalf("after %d tries in all the task does not wait for the user: %s %q", BaseFixes, task.State, task.Reply)
	}
	said := strings.Join(*m.said, "\n")
	if !strings.Contains(said, "goes on to bring it up to date (2 of 2)") || !strings.Contains(said, "task "+m.taskID+" waits for you") {
		t.Errorf("kamar said:\n%s", said)
	}
	t.Logf("kamar said:\n%s\nthe task waits with: %s", said, task.Error)
}

func TestARoundForABaseThatBrokeThePullRequestIsGivenBackWhenItIsMergedOrClosedFirst(t *testing.T) {
	for _, how := range []string{"merged", "closed"} {
		t.Run(how, func(t *testing.T) {
			m := newMovedWorld(t)
			m.rename(t, 9, "IsWithinQuota", "AITakesNewConversations")
			before, _ := m.store.Get(m.taskID)
			if task := m.follow(t); task.State != store.Queued || !strings.HasPrefix(task.Reply, BaseBroke) {
				t.Fatalf("the task does not go on: %s %q", task.State, task.Reply)
			}
			m.gone = how
			task := m.follow(t)
			if task.State != store.Done || task.Reply != "" || !task.Finished.Equal(before.Finished) {
				t.Fatalf("the task is not done as it was: %s %q, finished %s (was %s)", task.State, task.Reply, task.Finished, before.Finished)
			}
			if replies, _ := m.store.RepliesOf(m.taskID); len(replies) != 0 {
				t.Errorf("kamar's going on is still kept: %+v", replies)
			}
			if tries, _, _ := m.store.Flag("basefix:" + m.taskID); tries != "0" {
				t.Errorf("the round that did not run spent a try: %q", tries)
			}
			said := strings.Join(*m.said, "\n")
			if !strings.Contains(said, "#7 was "+how+" before task "+m.taskID+" brought it up to date: the task is done again, as it was") {
				t.Errorf("kamar does not say it:\n%s", said)
			}
			t.Logf("kamar said:\n%s", said)
		})
	}
}

func TestACheckThatCouldNotRunIsTriedAgainOnTheNextLook(t *testing.T) {
	m := newMovedWorld(t)
	m.rename(t, 9, "IsWithinQuota", "AITakesNewConversations")
	// The repository cannot be fetched, as when the network fails.
	away := m.src + ".away"
	if err := os.Rename(m.src, away); err != nil {
		t.Fatal(err)
	}
	if task := m.follow(t); task.State != store.Done {
		t.Fatalf("the task goes on without a check: %s", task.State)
	}
	nine, _ := m.store.GetPull("acme/api", 9)
	if checked, _, _ := m.store.Flag(BaseChecked("acme/api", 7)); checked != "" {
		if at, err := time.Parse(time.RFC3339Nano, checked); err != nil || !at.Before(*nine.Pull.Merged) {
			t.Errorf("#7 is kept as checked against #9: %q", checked)
		}
	}
	if err := os.Rename(away, m.src); err != nil {
		t.Fatal(err)
	}
	task := m.follow(t)
	if task.State != store.Queued || !strings.Contains(task.Reply, "- #9 Rename IsWithinQuota to AITakesNewConversations") {
		t.Fatalf("the check is not tried again: %s %q", task.State, task.Reply)
	}
	said := strings.Join(*m.said, "\n")
	if !strings.Contains(said, "checking acme/api#7 on its moved base, to try again:") {
		t.Errorf("kamar does not say the check failed:\n%s", said)
	}
	t.Logf("kamar said:\n%s", said)
}

func TestFollowingDoesNotWaitForTheGates(t *testing.T) {
	m := newMovedWorldWith(t, "sleep 2 && go vet ./...")
	m.rename(t, 9, "IsWithinQuota", "AITakesNewConversations")
	start := time.Now()
	if err := m.watcher.Follow(context.Background()); err != nil {
		t.Fatal(err)
	}
	took := time.Since(start)
	if took >= 2*time.Second {
		t.Errorf("Follow waited for the gates: %s", took)
	}
	m.watcher.Wait()
	if task, _ := m.store.Get(m.taskID); task.State != store.Queued {
		t.Errorf("the check did not end with a round: %s", task.State)
	}
	t.Logf("Follow took %s; the gates went on after it", took)
}

func TestKamarsMarkToMergeComesOffWhenTheChecksAreStale(t *testing.T) {
	m := newMovedWorld(t)
	m.rename(t, 9, "IsWithinQuota", "AITakesNewConversations")
	// Kamar marked #7 to merge by itself after Follow last read it, as it does when #7 meets every condition.
	m.store.SetFlag(ByKamar("acme/api", 7), m.head7)
	m.store.SetFlag(AutoMerge("acme/api", 7), "squash")
	gr, client, _ := m.watcher.GitHub(context.Background(), m.src)
	checks, err := m.watcher.baseMoved(m.repo, client, gr, true)
	if err != nil || len(checks) != 1 {
		t.Fatalf("checks %d, %v", len(checks), err)
	}
	m.watcher.checkBases(context.Background(), checks)
	m.watcher.Wait()
	if method, _, _ := m.store.Flag(AutoMerge("acme/api", 7)); method != "" {
		t.Errorf("#7 is still to merge by itself: %q", method)
	}
	said := strings.Join(*m.said, "\n")
	if !strings.Contains(said, "acme/api#7 no longer merges by itself: checks (stale)") {
		t.Errorf("kamar does not say it:\n%s", said)
	}
	t.Logf("kamar said:\n%s", said)
}

func TestWhileItsCheckRunsAPullRequestTouchedByAMergeWaitsToMerge(t *testing.T) {
	m := newMovedWorldWith(t, "sleep 1 && go vet ./...")
	m.store.SetFlag(AutoMerge("acme/api", 7), "squash")
	handler, _ := os.ReadFile(filepath.Join(m.src, "handler.go"))
	m.merge(t, 10, "Say what Handle answers", map[string]string{
		"handler.go": strings.Replace(string(handler), "// Handle answers a webhook.", "// Handle answers a webhook, once.", 1),
	})
	if err := m.watcher.Follow(context.Background()); err != nil {
		t.Fatal(err)
	}
	// The gates run on their own: #7 is not checked yet.
	p, _ := m.store.GetPull("acme/api", 7)
	v := Assess(m.store, m.repo, p)
	if !slices.Contains(v.Missing, Missing{Code: MissChecks, Detail: "rechecking"}) {
		t.Errorf("automerge does not say #7's checks ran before #10: %+v", v)
	}
	if err := m.watcher.Follow(context.Background()); err != nil {
		t.Fatal(err)
	}
	if m.merges != 0 {
		t.Fatalf("kamar merged #7 before its check ended: %d times", m.merges)
	}
	m.watcher.Wait()
	if pending, _, _ := m.store.Flag(BasePending("acme/api", 7)); pending != "" {
		t.Errorf("#7 still waits for its check: %q", pending)
	}
	p, _ = m.store.GetPull("acme/api", 7)
	if v := Assess(m.store, m.repo, p); slices.ContainsFunc(v.Missing, func(x Missing) bool { return x.Code == MissChecks && x.Detail != "unread" }) {
		t.Errorf("automerge still says something of #7's checks: %+v", v)
	}
	if err := m.watcher.Follow(context.Background()); err != nil {
		t.Fatal(err)
	}
	m.watcher.Wait()
	if m.merges != 1 {
		t.Errorf("#7, checked and passing, is not merged as asked: %d times", m.merges)
	}
	t.Logf("automerge while its check ran: %+v\nkamar said:\n%s\nmerges asked of GitHub after: %d", v, strings.Join(*m.said, "\n"), m.merges)
}

func TestAPullRequestWhoseTaskWaitsForTheUserIsCheckedWithNoRound(t *testing.T) {
	for _, state := range []store.State{store.NeedsHuman, store.Failed} {
		t.Run(string(state), func(t *testing.T) {
			m := newMovedWorld(t)
			if state == store.NeedsHuman {
				if err := m.store.Hold(m.taskID, "its CI still fails"); err != nil {
					t.Fatal(err)
				}
			} else {
				m.store.Start(m.taskID)
				m.store.Finish(m.taskID, store.Failed, []byte(`{"Worktree":{"Dir":"/w"}}`), "the agent stopped")
			}
			m.store.SetFlag(AutoMerge("acme/api", 7), "squash")
			m.rename(t, 9, "IsWithinQuota", "AITakesNewConversations")

			task := m.follow(t)
			if task.State != state || task.Reply != "" {
				t.Fatalf("the task goes on: %s %q", task.State, task.Reply)
			}
			if replies, _ := m.store.RepliesOf(m.taskID); len(replies) != 0 {
				t.Errorf("replies = %+v", replies)
			}
			if pending, _, _ := m.store.Flag(BasePending("acme/api", 7)); pending != "" {
				t.Errorf("#7 still waits for its check: %q", pending)
			}
			p, _ := m.store.GetPull("acme/api", 7)
			if v := Assess(m.store, m.repo, p); !slices.Contains(v.Missing, Missing{Code: MissChecks, Detail: "stale"}) {
				t.Errorf("automerge does not say #7's checks are stale: %+v", v)
			}
			if m.merges != 0 {
				t.Errorf("kamar merged #7: %d times", m.merges)
			}
			said := strings.Join(*m.said, "\n")
			if !strings.Contains(said, "acme/api#7's checks are stale") || !strings.Contains(said, "acme/api#7 waits to be merged as asked: checks (stale)") {
				t.Errorf("kamar said:\n%s", said)
			}
			t.Logf("the task stays %s; kamar said:\n%s", task.State, said)
		})
	}
}

func TestWhatTheGatesFoundIsLeftWhenTheTaskOrItsPullRequestMovedOnMeanwhile(t *testing.T) {
	for _, how := range []string{"new head", "task ran"} {
		t.Run(how, func(t *testing.T) {
			started := filepath.Join(t.TempDir(), "started")
			m := newMovedWorldWith(t, "touch "+started+" && sleep 1 && go vet ./...")
			m.rename(t, 9, "IsWithinQuota", "AITakesNewConversations")
			if err := m.watcher.Follow(context.Background()); err != nil {
				t.Fatal(err)
			}
			for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
				if _, err := os.Stat(started); err == nil {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("the gates did not start")
				}
			}
			// While the gates run, a round of fixCI pushes a new head, or the task runs one and ends done again.
			if how == "new head" {
				p, _ := m.store.GetPull("acme/api", 7)
				p.Pull.HeadSHA = strings.Repeat("e", 40)
				if err := m.store.SavePull(p); err != nil {
					t.Fatal(err)
				}
			} else {
				m.store.GoOnForKamar(m.taskID, "Kamar: the CI of your pull request #7 failed")
				m.done(t)
			}
			m.watcher.Wait()
			task, _ := m.store.Get(m.taskID)
			if task.State != store.Done || task.Reply != "" {
				t.Fatalf("the task goes on for what the gates found on a head that may not be its: %s %q", task.State, task.Reply)
			}
			if tries, _, _ := m.store.Flag("basefix:" + m.taskID); tries != "" {
				t.Errorf("a try is spent: %q", tries)
			}
			if replies, _ := m.store.RepliesOf(m.taskID); len(replies) > map[string]int{"new head": 0, "task ran": 1}[how] {
				t.Errorf("the task went on for the base too: %+v", replies)
			}
			if pending, _, _ := m.store.Flag(BasePending("acme/api", 7)); pending == "" {
				t.Errorf("#7 is no longer to be checked again")
			}
			if stale, _, _ := m.store.Flag(StaleChecks("acme/api", 7)); stale != "" {
				t.Errorf("#7's checks are kept stale: %q", stale)
			}
			t.Logf("kamar said: %q", *m.said)
		})
	}
}

// A check whose gate the kernel killed for going over the memory limit of the tasks' processes did not fit: it says
// nothing of the pull request, which is left unchecked, with no stale checks nor round, and kamar says so.
func TestACheckWhoseGateRanOutOfMemoryLeavesThePullRequestUncheckedWithNoRound(t *testing.T) {
	for _, what := range []string{"gate", "setup"} {
		t.Run(what, func(t *testing.T) {
			m := newMovedWorld(t)
			m.store.SetFlag(AutoMerge("acme/api", 7), "squash")
			// #9 breaks #7, but its check runs out of memory before it can tell.
			m.rename(t, 9, "IsWithinQuota", "AITakesNewConversations")
			tip := git(t, m.src, "rev-parse", "main")
			killed := "vet"
			m.watcher.checkMerge = func(ctx context.Context, c factory.MergeCheck) (factory.MergeChecked, error) {
				res, err := m.watcher.Factory.CheckMerged(ctx, c)
				if what == "setup" {
					killed = "setup"
					res.Setup = &gates.Outcome{Gate: gates.Gate{Name: "setup", Command: "npm ci"}, ExitCode: 137, OutOfMemory: true}
					res.Gates = nil
					return res, err
				}
				for i := range res.Gates {
					res.Gates[i].OK, res.Gates[i].ExitCode, res.Gates[i].OutOfMemory = false, 137, true
				}
				return res, err
			}

			task := m.follow(t)
			if task.State != store.Done || task.Reply != "" {
				t.Errorf("the task goes on for a check that did not fit: %s %q", task.State, task.Reply)
			}
			if replies, _ := m.store.RepliesOf(m.taskID); len(replies) != 0 {
				t.Errorf("replies = %+v", replies)
			}
			for _, flag := range []string{"basefix:" + m.taskID, StaleChecks("acme/api", 7), BasePending("acme/api", 7)} {
				if v, _, _ := m.store.Flag(flag); v != "" {
					t.Errorf("%s = %q", flag, v)
				}
			}
			if checked, _, _ := m.store.Flag(BaseChecked("acme/api", 7)); checked == "" {
				t.Errorf("#7's check does not end: the next look would run it out of memory again")
			}
			if method, _, _ := m.store.Flag(AutoMerge("acme/api", 7)); method != "squash" {
				t.Errorf("#7 no longer merges as asked: %q", method)
			}
			p, _ := m.store.GetPull("acme/api", 7)
			if v := Assess(m.store, m.repo, p); slices.Contains(v.Missing, Missing{Code: MissChecks, Detail: "stale"}) {
				t.Errorf("automerge says #7's checks are stale: %+v", v)
			}
			said := strings.Join(*m.said, "\n")
			want := "acme/api#7 could not be checked merged into main as it is now (" + tip[:7] + "), after #9: " + killed +
				" did not fit in the memory limit of the tasks' processes, and the kernel killed it"
			if !strings.Contains(said, want) {
				t.Errorf("kamar does not say %q:\n%s", want, said)
			}
			if strings.Contains(said, "stale") || strings.Contains(said, "goes on") {
				t.Errorf("kamar says the check found something:\n%s", said)
			}
			t.Logf("kamar said:\n%s", said)

			// The next look, with no new merge, does not run it again.
			m.watcher.checkMerge = func(context.Context, factory.MergeCheck) (factory.MergeChecked, error) {
				t.Errorf("#7 is checked again with no new merge")
				return factory.MergeChecked{}, nil
			}
			m.follow(t)
		})
	}
}

// A gate the kernel killed for memory beside one that fails on its own still says the pull request fails: its checks
// are stale and its task goes on to bring it up to date.
func TestACheckWithAGateOutOfMemoryAndAnotherRedLeavesItsChecksStale(t *testing.T) {
	m := newMovedWorld(t)
	m.rename(t, 9, "IsWithinQuota", "AITakesNewConversations")
	m.watcher.checkMerge = func(ctx context.Context, c factory.MergeCheck) (factory.MergeChecked, error) {
		res, err := m.watcher.Factory.CheckMerged(ctx, c)
		res.Gates = append(res.Gates, gates.Outcome{Gate: gates.Gate{Name: "test", Command: "npm test"}, ExitCode: 137, OutOfMemory: true})
		return res, err
	}
	task := m.follow(t)
	if task.State != store.Queued || !strings.HasPrefix(task.Reply, BaseBroke) {
		t.Errorf("the task does not go on to bring #7 up to date: %s %q", task.State, task.Reply)
	}
	if stale, _, _ := m.store.Flag(StaleChecks("acme/api", 7)); stale != m.head7 {
		t.Errorf("#7's checks are not stale: %q", stale)
	}
	if said := strings.Join(*m.said, "\n"); strings.Contains(said, "did not fit") {
		t.Errorf("kamar says the check did not fit:\n%s", said)
	}
}

func TestTheCheckOnAMovedBasePassesTheGatesTheRepositoryHasNow(t *testing.T) {
	for _, c := range []struct {
		name string
		own  bool
		want []string
	}{
		{"the repository's", false, []string{"ui", "plugin"}},
		{"its own", true, []string{"vet"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newMovedWorld(t)
			if c.own {
				if _, err := m.store.DB().Exec(`UPDATE tasks SET own_gates = 1 WHERE id = ?`, m.taskID); err != nil {
					t.Fatal(err)
				}
			}
			// The repository's gates change once the task was made and opened its pull request.
			m.repo.Gates = []string{"ui= true", "plugin= true"}
			m.watcher.Config = config.Fixed(config.Config{Repos: []config.Repo{m.repo}})
			var ran []string
			m.watcher.checkMerge = func(ctx context.Context, mc factory.MergeCheck) (factory.MergeChecked, error) {
				res, err := m.watcher.Factory.CheckMerged(ctx, mc)
				for _, g := range res.Gates {
					ran = append(ran, g.Gate.Name)
				}
				return res, err
			}
			m.merge(t, 9, "Say more", map[string]string{"handler.go": strings.Replace(handlerGo, "answers a webhook", "answers one webhook", 1)})
			m.follow(t)
			t.Logf("the check ran %v", ran)
			if !slices.Equal(ran, c.want) {
				t.Errorf("the check ran %v, not %v", ran, c.want)
			}
		})
	}
}

// A pull request whose checks are stale does not wait for gates that are no longer there, whether or not another pull
// request that touches it merges after they were removed; one whose task has gates of its own still does.
func TestStaleChecksGoOnceThePullRequestHasNoGatesToPass(t *testing.T) {
	for _, c := range []struct {
		name       string
		own, merge bool
		merges     int
	}{
		{"with no other merge", false, false, 1},
		{"with another merge that touches it", false, true, 1},
		{"with gates of its own", true, false, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newMovedWorld(t)
			if c.own {
				if _, err := m.store.DB().Exec(`UPDATE tasks SET own_gates = 1 WHERE id = ?`, m.taskID); err != nil {
					t.Fatal(err)
				}
			}
			m.store.SetFlag(AutoMerge("acme/api", 7), "squash")
			m.rename(t, 9, "IsWithinQuota", "AITakesNewConversations")
			m.follow(t)
			m.done(t)
			if stale, _, _ := m.store.Flag(StaleChecks("acme/api", 7)); stale != m.head7 || m.merges != 0 {
				t.Fatalf("#7's checks are not stale after #9: %q, merged %d times", stale, m.merges)
			}

			m.repo.Gates = nil
			m.watcher.Config = config.Fixed(config.Config{Repos: []config.Repo{m.repo}})
			if c.merge {
				quota, _ := os.ReadFile(filepath.Join(m.src, "quota.go"))
				m.merge(t, 10, "Say more", map[string]string{"quota.go": string(quota) + "\n// More.\n", "handler.go": handlerGo})
				m.follow(t) // #7 waits until this look has seen to #10.
			}
			task := m.follow(t)

			p, _ := m.store.GetPull("acme/api", 7)
			stale := slices.Contains(Assess(m.store, m.repo, p).Missing, Missing{Code: MissChecks, Detail: "stale"})
			t.Logf("stale: %v, merged %d times", stale, m.merges)
			if stale != c.own || m.merges != c.merges {
				t.Errorf("#7's checks stale: %v, not %v; merged %d times, not %d:\n%s", stale, c.own, m.merges, c.merges, strings.Join(*m.said, "\n"))
			}
			if task.State != store.Done {
				t.Errorf("the task goes on with no gates to pass: %s", task.State)
			}
		})
	}
}
