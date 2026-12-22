package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/remote"
	"github.com/17tayyy/kamar/internal/store"
)

// watchWorld is a kamar on this computer with the repositories api, of the project shop, and web, of the project
// site, and its store.
func watchWorld(t *testing.T) *store.Store {
	t.Helper()
	data, conf := t.TempDir(), t.TempDir()
	t.Setenv("KAMAR_DATA", data)
	t.Setenv("XDG_CONFIG_HOME", conf)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	if err := os.MkdirAll(filepath.Join(conf, "kamar"), 0o700); err != nil {
		t.Fatal(err)
	}
	yaml := "repos:\n  - source: /code/api\n    project: shop\n    gates: [\"go test ./...\"]\n  - source: /code/web\n    project: site\n"
	if err := os.WriteFile(filepath.Join(conf, "kamar", "kamar.yaml"), []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(data, "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// tool runs one of kamar mcp's tools as the Claude Code session that CLAUDE_CODE_SESSION_ID names, and returns its
// text.
func tool(t *testing.T, session, name, args string) string {
	t.Helper()
	texts := toolTexts(t, session, name, args)
	if len(texts) > 1 && (len(texts) > 2 || texts[1] != mcp.WatchReminder) {
		t.Fatalf("%s: %q", name, texts)
	}
	return texts[0]
}

// toolTexts runs one of kamar mcp's tools as tool does, and returns each text of its result.
func toolTexts(t *testing.T, session, name, args string) []string {
	t.Helper()
	t.Setenv("CLAUDE_CODE_SESSION_ID", session)
	defer os.Setenv("CLAUDE_CODE_SESSION_ID", "")
	cmd := newRootCmd()
	cmd.SetIn(strings.NewReader(fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, name, args) + "\n"))
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"mcp", "--local"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	var a struct {
		Result struct {
			Content []struct{ Text string }
			IsError bool
		}
	}
	if err := json.Unmarshal(out.Bytes(), &a); err != nil || len(a.Result.Content) == 0 {
		t.Fatalf("%s: %s", name, out.String())
	}
	if a.Result.IsError {
		t.Fatalf("%s failed: %s", name, a.Result.Content[0].Text)
	}
	var texts []string
	for _, c := range a.Result.Content {
		texts = append(texts, c.Text)
	}
	return texts
}

// addAs queues a task that wants no pull request, so that once done it is told at once.
func addAs(t *testing.T, session, repo, task string) string {
	t.Helper()
	var added struct{ ID string }
	if err := json.Unmarshal([]byte(tool(t, session, "add_task", fmt.Sprintf(`{"repo":%q,"task":%q,"start":true,"pr":false}`, repo, task))), &added); err != nil {
		t.Fatal(err)
	}
	return added.ID
}

// watchAs runs kamar watch as a session until its first look at the tasks, and returns what it printed and whether it
// ended on its own.
func watchAs(t *testing.T, session string, args ...string) (string, bool) {
	t.Helper()
	t.Setenv("CLAUDE_CODE_SESSION_ID", session)
	defer os.Setenv("CLAUDE_CODE_SESSION_ID", "")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	ended := false
	ctx = context.WithValue(ctx, watchChecked{}, func(over bool) { ended = over; cancel() })
	cmd := newRootCmd()
	cmd.SetContext(ctx)
	var out, errs bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errs)
	cmd.SetArgs(append([]string{"watch", "--local"}, args...))
	if err := cmd.Execute(); err != nil {
		t.Fatalf("watch %v: %v\n%s", args, err, errs.String())
	}
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("watch %v never looked at its tasks", args)
	}
	return out.String(), ended
}

func finish(t *testing.T, st *store.Store, id string, state store.State, r factory.Report, why string) {
	t.Helper()
	_ = st.Start(id)
	data, _ := json.Marshal(r)
	if err := st.Finish(id, state, data, why); err != nil {
		t.Fatal(err)
	}
}

func lines(out string) []string {
	if strings.TrimSpace(out) == "" {
		return nil
	}
	return strings.Split(strings.TrimSpace(out), "\n")
}

var approved = factory.Report{Rounds: []factory.Round{{Number: 1, Gates: []gates.Outcome{{Gate: gates.Gate{Name: "test"}, OK: true}},
	Review: &factory.Review{Summary: "Looks right."}}}}

func TestEachSessionHearsOnlyOfItsOwnTasks(t *testing.T) {
	st := watchWorld(t)
	a := addAs(t, "session-a", "api", "Fix the pager")
	b := addAs(t, "session-b", "web", "Fix the page")
	if got, _ := st.Followers(a); len(got) != 1 || got[0] != "session-a" {
		t.Errorf("add_task keeps the session of CLAUDE_CODE_SESSION_ID: %v", got)
	}
	outside := addAs(t, "", "api", "Fix the logger")
	if got, _ := st.Followers(outside); len(got) != 1 || !strings.HasPrefix(got[0], "mcp-") {
		t.Errorf("a task queued outside Claude Code is followed by %v, not by its connection's own session", got)
	}
	if out, ended := watchAs(t, "session-a"); out != "" || ended {
		t.Errorf("while its task runs: %q, ended %v", out, ended)
	}
	finish(t, st, a, store.Done, approved, "")
	st.SetPR(a, 7, "https://github.com/acme/api/pull/7")
	finish(t, st, b, store.Waiting, factory.Report{Question: "Which page?\nThe old or the new one?"}, "")
	finish(t, st, outside, store.Failed, factory.Report{}, "it broke")

	out, ended := watchAs(t, "session-a")
	if got := lines(out); len(got) != 1 || got[0] != "kamar task "+a+" done (api): Fix the pager. pull request https://github.com/acme/api/pull/7; gates passed; reviewer approved: Looks right." {
		t.Errorf("session a hears %q", out)
	}
	if !ended {
		t.Errorf("session a's watch goes on once all it follows has ended")
	}
	out, _ = watchAs(t, "session-b")
	if got := lines(out); len(got) != 1 || got[0] != "kamar task "+b+" asks the user (web): Which page? The old or the new one?" {
		t.Errorf("session b hears %q", out)
	}
	if _, err := execute(t, "watch", "--local"); err == nil || !strings.Contains(err.Error(), "CLAUDE_CODE_SESSION_ID") {
		t.Errorf("watch outside a session = %v", err)
	}
}

func TestFollowingAndUnfollowingChangesWhatArrives(t *testing.T) {
	st := watchWorld(t)
	one := addAs(t, "a", "api", "One")
	two := addAs(t, "a", "web", "Two")
	three := addAs(t, "a", "api", "Three")
	tool(t, "c", "follow", `{"repo":"api"}`)
	tool(t, "c", "unfollow", fmt.Sprintf(`{"task":%q}`, three))
	if out, ended := watchAs(t, "c"); out != "" || ended {
		t.Errorf("before anything ended: %q, ended %v", out, ended)
	}
	finish(t, st, one, store.Done, approved, "")
	finish(t, st, two, store.NotDone, factory.Report{}, "the gates kept failing")
	finish(t, st, three, store.Cancelled, factory.Report{}, "")
	if out, ended := watchAs(t, "c"); len(lines(out)) != 1 || !strings.HasPrefix(out, "kamar task "+one+" done (api)") || ended {
		t.Errorf("following api but for three: %q, ended %v", out, ended)
	}
	tool(t, "c", "follow", fmt.Sprintf(`{"task":%q}`, two))
	if out, _ := watchAs(t, "c"); out != "kamar task "+two+" not done (web): the gates kept failing\n" {
		t.Errorf("following two: %q", out)
	}
	tool(t, "c", "follow", fmt.Sprintf(`{"task":%q}`, three))
	if out, _ := watchAs(t, "c"); out != "kamar task "+three+" cancelled (api): Three\n" {
		t.Errorf("following three again: %q", out)
	}
	tool(t, "c", "unfollow", `{"repo":"api"}`)
	tool(t, "c", "unfollow", fmt.Sprintf(`{"task":%q}`, two))
	four := addAs(t, "a", "api", "Four")
	tool(t, "c", "follow", fmt.Sprintf(`{"task":%q}`, four))
	tool(t, "c", "unfollow", fmt.Sprintf(`{"task":%q}`, four))
	finish(t, st, four, store.Done, approved, "")
	if out, ended := watchAs(t, "c"); out != "" || !ended {
		t.Errorf("after unfollowing: %q, ended %v", out, ended)
	}
}

func TestWhatEachFilterWatches(t *testing.T) {
	st := watchWorld(t)
	one := addAs(t, "a", "api", "One")
	two := addAs(t, "a", "web", "Two")
	three := addAs(t, "a", "api", "Three")
	filters := [][]string{{"--task", one}, {"--repo", "web"}, {"--project", "shop"}, {"--all"}, {"--all", "--on", "waiting"}, {"--all", "--on", "stopped,done"}}
	for _, f := range filters {
		if out, _ := watchAs(t, "", f...); out != "" {
			t.Errorf("%v before anything ended: %q", f, out)
		}
	}
	finish(t, st, one, store.Done, approved, "")
	finish(t, st, two, store.Waiting, factory.Report{Question: "Red or blue?", Secret: ""}, "")
	finish(t, st, three, store.Failed, factory.Report{}, "the computer stopped answering")
	want := map[string][]string{
		"--task":                  {one},
		"--repo":                  {two},
		"--project":               {one, three},
		"--all":                   {one, two, three},
		"--all --on waiting":      {two},
		"--all --on stopped,done": {one, three},
	}
	for _, f := range filters {
		out, ended := watchAs(t, "", f...)
		key := strings.Join(f, " ")
		if f[0] != "--all" {
			key = f[0]
		}
		got := lines(out)
		if len(got) != len(want[key]) {
			t.Errorf("%v printed %q", f, out)
			continue
		}
		for _, id := range want[key] {
			if !slices.ContainsFunc(got, func(l string) bool { return strings.HasPrefix(l, "kamar task "+id+" ") }) {
				t.Errorf("%v printed %q, without %s", f, out, id)
			}
		}
		if ended != (f[0] == "--task") {
			t.Errorf("%v ended on its own: %v", f, ended)
		}
	}
	finish(t, st, addAs(t, "a", "web", "Five"), store.Waiting, factory.Report{Question: "Which key?", Secret: "STRIPE_KEY"}, "")
	if out, _ := watchAs(t, "", "--repo", "web"); !strings.Contains(out, "waits for the secret STRIPE_KEY (web)") {
		t.Errorf("a task waiting for a secret: %q", out)
	}
	if _, err := execute(t, "watch", "--local", "--all", "--on", "merged"); err == nil {
		t.Errorf("--on takes what it does not know")
	}
}

func TestWatchStartedAgainSaysWhatHappenedMeanwhileOnce(t *testing.T) {
	st := watchWorld(t)
	one := addAs(t, "a", "api", "One")
	two := addAs(t, "a", "api", "Two")
	if out, _ := watchAs(t, "a"); out != "" {
		t.Errorf("before anything ended: %q", out)
	}
	_ = st.Start(one)
	if out, _ := watchAs(t, "a"); out != "" {
		t.Errorf("a task that started: %q", out)
	}
	finish(t, st, one, store.NeedsHuman, factory.Report{}, "the reviewer and the agent disagree")
	if out, ended := watchAs(t, "a"); out != "kamar task "+one+" needs a person (api): the reviewer and the agent disagree\n" || ended {
		t.Errorf("what happened meanwhile: %q, ended %v", out, ended)
	}
	if out, _ := watchAs(t, "a"); out != "" {
		t.Errorf("started again with nothing new: %q", out)
	}
	finish(t, st, two, store.Done, approved, "")
	if err := st.Answer(one, "Do as the reviewer says."); err != nil {
		t.Fatal(err)
	}
	out, ended := watchAs(t, "a")
	if got := lines(out); len(got) != 1 || !strings.HasPrefix(got[0], "kamar task "+two+" done (api): Two. no pull request; gates passed") || ended {
		t.Errorf("after one was answered and two ended: %q, ended %v", out, ended)
	}
	finish(t, st, one, store.Waiting, factory.Report{Question: "Which reviewer?"}, "")
	out, ended = watchAs(t, "a")
	if out != "kamar task "+one+" asks the user (api): Which reviewer?\n" || ended {
		t.Errorf("the same task waiting after it went on: %q, ended %v", out, ended)
	}
	if out, _ := watchAs(t, "a"); out != "" {
		t.Errorf("never twice: %q", out)
	}
	// Answered elsewhere, as in the app, the task goes on and the watch that kept going hears how it ends.
	if err := st.Answer(one, "The usual one."); err != nil {
		t.Fatal(err)
	}
	finish(t, st, one, store.Done, approved, "")
	if out, ended := watchAs(t, "a"); !strings.HasPrefix(out, "kamar task "+one+" done (api)") || !ended {
		t.Errorf("once it was answered elsewhere: %q, ended %v", out, ended)
	}
}

// backlogAs adds a task to the backlog as a session, which follows it from then on.
func backlogAs(t *testing.T, session, repo, task string) string {
	t.Helper()
	var added struct{ ID string }
	if err := json.Unmarshal([]byte(tool(t, session, "add_task", fmt.Sprintf(`{"repo":%q,"task":%q,"start":false,"pr":false}`, repo, task))), &added); err != nil {
		t.Fatal(err)
	}
	return added.ID
}

func TestWatchEndsWhileTheRestWaitsInTheBacklog(t *testing.T) {
	st := watchWorld(t)
	one := addAs(t, "a", "api", "One")
	two := addAs(t, "a", "web", "Two")
	later := backlogAs(t, "a", "api", "Later")
	someday := backlogAs(t, "a", "web", "Someday")
	if got, _ := st.Get(later); got.State != store.Backlog {
		t.Fatalf("a task added without start is %s", got.State)
	}
	if out, ended := watchAs(t, "a"); out != "" || ended {
		t.Errorf("while two tasks are queued: %q, ended %v", out, ended)
	}
	finish(t, st, one, store.Done, approved, "")
	finish(t, st, two, store.NotDone, factory.Report{}, "the gates kept failing")
	out, ended := watchAs(t, "a")
	if len(lines(out)) != 2 || !ended {
		t.Errorf("with every task ended or in the backlog: %q, ended %v", out, ended)
	}
	if strings.Contains(out, later) || strings.Contains(out, someday) {
		t.Errorf("a task of the backlog is told: %q", out)
	}
}

func TestATaskOfTheBacklogThatStartsCountsAgain(t *testing.T) {
	st := watchWorld(t)
	one := addAs(t, "a", "api", "One")
	later := backlogAs(t, "a", "api", "Later")
	finish(t, st, one, store.Done, approved, "")
	if out, ended := watchAs(t, "a"); !strings.HasPrefix(out, "kamar task "+one+" done") || !ended {
		t.Fatalf("with one done and later in the backlog: %q, ended %v", out, ended)
	}
	// The watch ended, so starting the task of the backlog reminds the session to start one again.
	if got := toolTexts(t, "a", "start_task", fmt.Sprintf(`{"id":%q,"machine":"server"}`, later)); len(got) != 2 || got[1] != mcp.WatchReminder {
		t.Errorf("start_task without a watch: %q", got)
	}
	if got, _ := st.Get(later); got.State != store.Queued {
		t.Fatalf("a task started from the backlog is %s", got.State)
	}
	if out, ended := watchAs(t, "a"); out != "" || ended {
		t.Errorf("once later started: %q, ended %v", out, ended)
	}
	finish(t, st, later, store.Done, approved, "")
	if out, ended := watchAs(t, "a"); !strings.HasPrefix(out, "kamar task "+later+" done (api)") || !ended {
		t.Errorf("once later was done: %q, ended %v", out, ended)
	}
}

// worksAlone turns the factory that works alone on in watchWorld's settings, taking manual tasks too when manual.
func worksAlone(t *testing.T, manual bool) {
	t.Helper()
	path := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "kamar", "kamar.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, fmt.Sprintf("autostart:\n  on: true\n  manual: %v\n", manual)...)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestATaskTheFactoryStartsOnItsOwnKeepsTheWatchGoing(t *testing.T) {
	st := watchWorld(t)
	first := addAs(t, "a", "api", "First")
	var next struct{ ID string }
	if err := json.Unmarshal([]byte(tool(t, "a", "add_task", fmt.Sprintf(`{"repo":"api","task":"Next","start":false,"pr":false,"start_mode":"auto","after":[%q]}`, first))), &next); err != nil {
		t.Fatal(err)
	}
	later := backlogAs(t, "a", "web", "Later")
	if got, _ := st.Get(next.ID); got.State != store.Backlog || got.Start != store.Auto {
		t.Fatalf("the task that goes after: %s, %s", got.State, got.Start)
	}
	finish(t, st, first, store.Done, approved, "")
	// While the factory does not work alone, an automatic task waits for the user as a manual one does.
	if out, ended := watchAs(t, "a"); !strings.HasPrefix(out, "kamar task "+first+" done") || !ended {
		t.Errorf("with the factory off, first done and an automatic task after it: %q, ended %v", out, ended)
	}
	// Working alone, the factory starts it with no start_task to remind the session: the watch stays to hear how it
	// ends, while the manual task does not keep it going.
	worksAlone(t, false)
	if out, ended := watchAs(t, "a"); out != "" || ended {
		t.Errorf("with the factory working alone and an automatic task in the backlog: %q, ended %v", out, ended)
	}
	_ = st.Start(next.ID)
	finish(t, st, next.ID, store.Done, approved, "")
	if out, ended := watchAs(t, "a"); !strings.HasPrefix(out, "kamar task "+next.ID+" done") || !ended {
		t.Errorf("once the automatic task was done, with %s manual in the backlog: %q, ended %v", later, out, ended)
	}
}

func TestAnAutomaticTaskAfterAManualOneOfTheBacklogDoesNotKeepTheWatchGoing(t *testing.T) {
	st := watchWorld(t)
	one := addAs(t, "a", "api", "One")
	first := backlogAs(t, "a", "api", "First")
	var next struct{ ID string }
	if err := json.Unmarshal([]byte(tool(t, "a", "add_task", fmt.Sprintf(`{"repo":"api","task":"Next","start":false,"pr":false,"start_mode":"auto","after":[%q]}`, first))), &next); err != nil {
		t.Fatal(err)
	}
	finish(t, st, one, store.Done, approved, "")
	worksAlone(t, false)
	// The factory never starts it while the manual one it goes after waits for the user.
	if out, ended := watchAs(t, "a"); !strings.HasPrefix(out, "kamar task "+one+" done") || !ended {
		t.Errorf("with %s automatic after %s manual in the backlog: %q, ended %v", next.ID, first, out, ended)
	}
	// Once the user starts the manual one, the automatic one is on its way and counts again.
	tool(t, "a", "start_task", fmt.Sprintf(`{"id":%q,"machine":"server"}`, first))
	finish(t, st, first, store.Done, approved, "")
	if out, ended := watchAs(t, "a"); !strings.HasPrefix(out, "kamar task "+first+" done") || ended {
		t.Errorf("with %s done and %s automatic after it: %q, ended %v", first, next.ID, out, ended)
	}
}

func TestAnAutomaticTaskAfterOneThatNeedsAPersonDoesNotKeepTheWatchGoing(t *testing.T) {
	st := watchWorld(t)
	first := addAs(t, "a", "api", "First")
	var next struct{ ID string }
	if err := json.Unmarshal([]byte(tool(t, "a", "add_task", fmt.Sprintf(`{"repo":"api","task":"Next","start":false,"pr":false,"start_mode":"auto","after":[%q]}`, first))), &next); err != nil {
		t.Fatal(err)
	}
	worksAlone(t, false)
	finish(t, st, first, store.NeedsHuman, factory.Report{}, "the reviewer and the agent disagree")
	// Nothing kamar does moves a task that needs a person, nor the automatic one after it.
	if out, ended := watchAs(t, "a"); !strings.HasPrefix(out, "kamar task "+first+" needs a person") || !ended {
		t.Errorf("with %s automatic after %s, which needs a person: %q, ended %v", next.ID, first, out, ended)
	}
}

func TestAManualTaskCountsWhileTheFactoryTakesManualTasks(t *testing.T) {
	st := watchWorld(t)
	one := addAs(t, "a", "api", "One")
	later := backlogAs(t, "a", "api", "Later")
	finish(t, st, one, store.Done, approved, "")
	worksAlone(t, true)
	if out, ended := watchAs(t, "a"); !strings.HasPrefix(out, "kamar task "+one+" done") || ended {
		t.Errorf("with the factory taking manual tasks and %s in the backlog: %q, ended %v", later, out, ended)
	}
}

func TestWatchPrintsAsTasksChange(t *testing.T) {
	st := watchWorld(t)
	one := addAs(t, "a", "api", "One")
	var out bytes.Buffer
	w := &taskWatch{session: "a", out: &out, errs: &out, statePath: filepath.Join(t.TempDir(), "w.json")}
	k, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	cfgServer := mcpServer(t, k)
	// The task ends only once the watch has read it after the first change: had it read the task done then, it would
	// end and nothing would take the second change.
	call, listed := localCall(cfgServer, "a"), make(chan struct{}, 3)
	w.call = func(ctx context.Context, tool string, args map[string]any) (json.RawMessage, error) {
		raw, err := call(ctx, tool, args)
		if tool == "list_tasks" {
			listed <- struct{}{}
		}
		return raw, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	changes := make(chan struct{})
	done := make(chan error, 1)
	go func() { done <- w.run(ctx, changes) }()
	within(t, "the watch's first look at its tasks", listed)
	send(t, "the watch to take the first change", changes, done)
	within(t, "the watch's look at its tasks after the first change", listed)
	finish(t, st, one, store.Done, approved, "")
	send(t, "the watch to take the change of the task that was done", changes, done)
	err = within(t, "the watch to end once its task was done", done)
	if err != nil || !strings.HasPrefix(out.String(), "kamar task "+one+" done") {
		t.Errorf("run = %v, %q", err, out.String())
	}
}

// within waits for what c brings, and fails at once, saying what it waited for, if it does not come in 5 seconds.
func within[T any](t *testing.T, what string, c <-chan T) T {
	t.Helper()
	select {
	case v := <-c:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting for " + what)
	}
	var zero T
	return zero
}

// send hands the watch a change, and fails at once if the watch ended instead or does not take it in 5 seconds.
func send(t *testing.T, what string, changes chan<- struct{}, done <-chan error) {
	t.Helper()
	select {
	case changes <- struct{}{}:
	case err := <-done:
		t.Fatalf("the watch ended (%v) while waiting for %s", err, what)
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting for " + what)
	}
}

func mcpServer(t *testing.T, k *kamar) *mcp.Server {
	t.Helper()
	cfg, err := config.Open("")
	if err != nil {
		t.Fatal(err)
	}
	return &mcp.Server{Store: k.store, Config: cfg}
}

func TestWatchReachesTheServerAsTheSessionAndConnectsAgain(t *testing.T) {
	var mu sync.Mutex
	sessions, connects := []string{}, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/api/mcp":
			sessions = append(sessions, r.Header.Get("Kamar-Session"))
			fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"[{\"id\":\"t1\",\"state\":\"done\"}]"}],"isError":false}}`)
		case "/api/events":
			connects++
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "retry: 3000\n\ndata: {\"type\":\"hello\"}\n\ndata: {\"type\":\"agent\"}\n\n")
		}
	}))
	defer srv.Close()
	c := remote.Client{Server: srv.URL, Token: "t", Session: "session-a"}
	raw, err := remoteCall(c)(context.Background(), "list_tasks", map[string]any{"followed": true})
	if err != nil || string(raw) != `[{"id":"t1","state":"done"}]` {
		t.Errorf("remoteCall = %s, %v", raw, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	changes := remoteChanges(ctx, c, io.Discard)
	for range 2 {
		select {
		case <-changes:
		case <-time.After(10 * time.Second):
			t.Fatal("no change signalled on connecting")
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if connects < 2 || len(sessions) != 1 || sessions[0] != "session-a" {
		t.Errorf("connects %d, sessions %v", connects, sessions)
	}
}

func TestWatchSaysOnceThatItCannotListenToTheServer(t *testing.T) {
	var mu sync.Mutex
	tries := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		tries++
		mu.Unlock()
		http.Error(w, "no", http.StatusForbidden)
	}))
	defer srv.Close()
	var errs syncBuffer
	ctx, cancel := context.WithCancel(context.Background())
	remoteChanges(ctx, remote.Client{Server: srv.URL, Token: "t"}, &errs)
	deadline := time.Now().Add(10 * time.Second)
	for {
		mu.Lock()
		n := tries
		mu.Unlock()
		if n >= 2 || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	if got := errs.String(); strings.Count(got, "cannot listen to the server's events") != 1 || !strings.Contains(got, "403") {
		t.Errorf("stderr = %q", got)
	}
}

// prServer is a kamar server whose one task, t1, is done; set changes what get_task says of it.
type prServer struct {
	mu   sync.Mutex
	task map[string]any
	srv  *httptest.Server
}

func newPRServer(t *testing.T, task map[string]any) *prServer {
	t.Helper()
	p := &prServer{task: task}
	p.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		text, _ := json.Marshal(p.task)
		res, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1,
			"result": map[string]any{"content": []map[string]any{{"type": "text", "text": string(text)}}, "isError": false}})
		w.Write(res)
	}))
	t.Cleanup(p.srv.Close)
	return p
}

func (p *prServer) set(k string, v any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.task[k] = v
}

func doneTask(wantsPR bool, ended time.Time) map[string]any {
	return map[string]any{"id": "t1", "state": "done", "repo": "api", "task": "Fix the pager", "wants_pr": wantsPR,
		"ended": ended.UTC().Format(time.RFC3339Nano), "gates_passed": true}
}

func (p *prServer) watch(statePath string, wait time.Duration, clock *watchClock) (*taskWatch, *syncBuffer) {
	out := &syncBuffer{}
	return &taskWatch{tasks: []string{"t1"}, out: out, errs: out, statePath: statePath, prWait: wait,
		now: clock.now, after: clock.after, call: remoteCall(remote.Client{Server: p.srv.URL, Token: "t"})}, out
}

// watchClock is a watch's clock that moves only when the test says; it tells timers each time the watch sets one,
// with how long the watch waits.
type watchClock struct {
	mu     sync.Mutex
	at     time.Time
	timers []watchTimer
	set    chan time.Duration
}

type watchTimer struct {
	at time.Time
	c  chan time.Time
}

func newWatchClock(at time.Time) *watchClock {
	return &watchClock{at: at, set: make(chan time.Duration, 16)}
}

func (c *watchClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *watchClock) after(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	ch := make(chan time.Time, 1)
	c.timers = append(c.timers, watchTimer{at: c.at.Add(d), c: ch})
	c.fire()
	c.mu.Unlock()
	c.set <- d
	return ch
}

func (c *watchClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
	c.fire()
}

func (c *watchClock) fire() {
	c.timers = slices.DeleteFunc(c.timers, func(t watchTimer) bool {
		if t.at.After(c.at) {
			return false
		}
		t.c <- c.at
		return true
	})
}

// runFor runs a watch until it ends on its own, or for at most d, and says whether it ended.
func runFor(t *testing.T, w *taskWatch, changes chan struct{}, d time.Duration) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	if err := w.run(ctx, changes); err != nil {
		t.Fatal(err)
	}
	return ctx.Err() == nil
}

// startWatch runs a watch until it ends or cancel is called, and gives what run returns.
func startWatch(w *taskWatch, changes chan struct{}) (done <-chan error, cancel func()) {
	ctx, cancel := context.WithCancel(context.Background())
	c := make(chan error, 1)
	go func() { c <- w.run(ctx, changes) }()
	return c, cancel
}

var taskEnded = time.Date(2030, 1, 7, 9, 0, 0, 0, time.UTC)

func TestWatchTellsADoneTaskWithThePullRequestThatOpensAfter(t *testing.T) {
	p := newPRServer(t, doneTask(true, taskEnded))
	clock := newWatchClock(taskEnded)
	w, out := p.watch(filepath.Join(t.TempDir(), "w.json"), time.Minute, clock)
	changes := make(chan struct{}, 1)
	done, cancel := startWatch(w, changes)
	defer cancel()
	if d := within(t, "the watch to wait for the pull request", clock.set); d != time.Minute {
		t.Errorf("the watch waits %s for the pull request, not the minute from when the task ended", d)
	}
	clock.advance(30 * time.Second)
	if got := out.String(); got != "" {
		t.Errorf("before its pull request opened: %q", got)
	}
	p.set("pr", "https://github.com/acme/api/pull/7")
	changes <- struct{}{}
	if err := within(t, "the watch to end once the pull request opened", done); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "kamar task t1 done (api): Fix the pager. pull request https://github.com/acme/api/pull/7; gates passed\n" {
		t.Errorf("printed %q", got)
	}
}

func TestWatchTellsADoneTaskWithoutThePullRequestThatNeverOpens(t *testing.T) {
	p := newPRServer(t, doneTask(true, taskEnded))
	// The watch starts a moment after the task ended, and waits from when it ended.
	clock := newWatchClock(taskEnded.Add(500 * time.Millisecond))
	w, out := p.watch(filepath.Join(t.TempDir(), "w.json"), 2*time.Second, clock)
	done, cancel := startWatch(w, make(chan struct{}))
	defer cancel()
	d := within(t, "the watch to wait for the pull request", clock.set)
	if d != 1500*time.Millisecond {
		t.Errorf("the watch waits %s for the pull request, not what is left of 2s since the task ended", d)
	}
	if got := out.String(); got != "" {
		t.Errorf("while it waits for the pull request: %q", got)
	}
	clock.advance(d)
	if err := within(t, "the watch to end once it stopped waiting for the pull request", done); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "kamar task t1 done (api): Fix the pager. pull request not opened; gates passed\n" {
		t.Errorf("printed %q", got)
	}

	p = newPRServer(t, doneTask(true, taskEnded))
	p.set("why", "publishing: github is down")
	w, out = p.watch(filepath.Join(t.TempDir(), "w.json"), time.Minute, newWatchClock(taskEnded))
	if !runFor(t, w, make(chan struct{}), 5*time.Second) {
		t.Fatal("the watch waited for a pull request that failed to open")
	}
	if got := out.String(); got != "kamar task t1 done (api): Fix the pager. pull request not opened: publishing: github is down; gates passed\n" {
		t.Errorf("printed %q", got)
	}
}

func TestWatchTellsADoneTaskThatWantsNoPullRequestAtOnce(t *testing.T) {
	p := newPRServer(t, doneTask(false, taskEnded))
	w, out := p.watch(filepath.Join(t.TempDir(), "w.json"), time.Minute, newWatchClock(taskEnded))
	if !runFor(t, w, make(chan struct{}), 5*time.Second) {
		t.Fatal("the watch did not end")
	}
	if got := out.String(); got != "kamar task t1 done (api): Fix the pager. no pull request; gates passed\n" {
		t.Errorf("printed %q", got)
	}
}

func TestWatchStartedAgainWhileWaitingForAPullRequestTellsItOnce(t *testing.T) {
	p := newPRServer(t, doneTask(true, taskEnded))
	state := filepath.Join(t.TempDir(), "w.json")
	clock := newWatchClock(taskEnded)
	w, out := p.watch(state, 3*time.Second, clock)
	done, cancel := startWatch(w, make(chan struct{}))
	within(t, "the watch to wait for the pull request", clock.set)
	cancel()
	if err := within(t, "the watch to stop", done); err != nil || out.String() != "" {
		t.Fatalf("while waiting for the pull request: %v, %q", err, out.String())
	}
	clock.advance(time.Second)
	w, out = p.watch(state, 3*time.Second, clock)
	done, cancel = startWatch(w, make(chan struct{}))
	defer cancel()
	d := within(t, "started again, the watch to wait for the pull request", clock.set)
	if d != 2*time.Second {
		t.Errorf("started again a second later, the watch waits %s, not what was left of 3s", d)
	}
	clock.advance(d)
	if err := within(t, "started again, the watch to end", done); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "kamar task t1 done (api): Fix the pager. pull request not opened; gates passed\n" {
		t.Errorf("started again: %q", got)
	}
	p.set("pr", "https://github.com/acme/api/pull/7")
	w, out = p.watch(state, 3*time.Second, clock)
	if !runFor(t, w, make(chan struct{}), 5*time.Second) || out.String() != "" {
		t.Errorf("never twice: %q", out.String())
	}
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

func TestAddTaskRemindsToStartAWatchOnlyWhileTheSessionHasNone(t *testing.T) {
	watchWorld(t)
	add := func() []string {
		return toolTexts(t, "session-a", "add_task", `{"repo":"api","task":"Add a pager"}`)
	}
	if got := add(); len(got) != 2 || got[1] != mcp.WatchReminder {
		t.Fatalf("add_task without a watch: %q", got)
	}
	var during []string
	var running bool
	t.Setenv("CLAUDE_CODE_SESSION_ID", "session-a")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	ctx = context.WithValue(ctx, watchChecked{}, func(bool) {
		running = watchRunning("session-a", time.Now())
		during = add()
		cancel()
	})
	cmd := newRootCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"watch", "--local"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !running || len(during) != 1 {
		t.Errorf("add_task while kamar watch runs (its sign seen: %v): %q", running, during)
	}
	if watchRunning("session-a", time.Now()) {
		t.Error("kamar watch ended and left its sign of life")
	}
	if got := add(); len(got) != 2 {
		t.Errorf("add_task once the watch ended: %q", got)
	}
}

func TestAStaleSignOfLifeIsNoWatch(t *testing.T) {
	watchWorld(t)
	stop := keepWatchAlive("session-a")
	defer stop()
	now := time.Now()
	if !watchRunning("session-a", now) || watchRunning("session-b", now) {
		t.Fatal("the sign of life of a running watch is not read for its session alone")
	}
	if got := toolTexts(t, "session-a", "add_task", `{"repo":"api","task":"Add a pager"}`); len(got) != 1 {
		t.Errorf("add_task with a fresh sign: %q", got)
	}
	dir, _ := watchAliveDir("session-a")
	old := now.Add(-watchAliveFor - time.Second)
	if err := os.Chtimes(filepath.Join(dir, strconv.Itoa(os.Getpid())), old, old); err != nil {
		t.Fatal(err)
	}
	if watchRunning("session-a", now) {
		t.Error("a stale sign counts as a watch running")
	}
	if got := toolTexts(t, "session-a", "add_task", `{"repo":"api","task":"Add a logger"}`); len(got) != 2 || got[1] != mcp.WatchReminder {
		t.Errorf("add_task with a stale sign: %q", got)
	}
}

func TestStaleSignsOfLifeAreTakenAway(t *testing.T) {
	watchWorld(t)
	old := time.Now().Add(-watchAliveFor - time.Second)
	leave := func(session, name string, at time.Time) string {
		dir, _ := watchAliveDir(session)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	a := leave("session-a", "1", old)
	if watchRunning("session-a", time.Now()) {
		t.Fatal("a stale sign counts as a watch running")
	}
	if _, err := os.Stat(a); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the folder of a session with only a stale sign is left: %v", err)
	}

	b := leave("session-b", "1", old)
	c := leave("session-c", "1", old)
	leave("session-c", "2", time.Now())
	stop := keepWatchAlive("session-d")
	if _, err := os.Stat(b); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a new watch leaves the stale sign of another session: %v", err)
	}
	if entries, _ := os.ReadDir(c); len(entries) != 1 || entries[0].Name() != "2" {
		t.Errorf("a session with a fresh and a stale sign keeps %v", entries)
	}
	d, _ := watchAliveDir("session-d")
	stop()
	if _, err := os.Stat(d); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a watch that ended leaves its folder: %v", err)
	}
}

func TestWatchTellsATaskBackInTheQueueAfterItsComputerStoppedAnsweringAndThatItNeedsAPersonCutAgain(t *testing.T) {
	st := watchWorld(t)
	task, err := st.Add(store.Task{Source: "/code/api", Text: "Make two files", Machine: "desk"})
	if err != nil {
		t.Fatal(err)
	}
	k, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	var out bytes.Buffer
	w := &taskWatch{tasks: []string{task.ID}, out: &out, errs: &out, statePath: filepath.Join(t.TempDir(), "w.json"),
		call: localCall(mcpServer(t, k), "")}
	cut := func() {
		t.Helper()
		if _, ok, err := st.ClaimFor("desk", "dev-desk"); !ok || err != nil {
			t.Fatalf("the desk claimed nothing: %v", err)
		}
		if err := st.Progress(task.ID, json.RawMessage(`{"Worktree":{"Dir":"/w/x"},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"},"Cut":true}]}`)); err != nil {
			t.Fatal(err)
		}
		if _, _, err := w.check(context.Background()); err != nil {
			t.Fatal(err)
		}
		if n, err := st.Lapse(-time.Second); n != 1 || err != nil {
			t.Fatalf("Lapse = %d, %v", n, err)
		}
		if _, _, err := w.check(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	cut()
	if want := "kamar task " + task.ID + " queued again (api): the computer running it, desk, stopped answering: it goes on in its session once that computer answers again\n"; out.String() != want {
		t.Errorf("after the first cut the watch said %q, not %q", out.String(), want)
	}
	out.Reset()
	cut()
	if !strings.HasPrefix(out.String(), "kamar task "+task.ID+" needs a person (api): the computer running it, desk, stopped answering at 20") {
		t.Errorf("after the second cut the watch said %q", out.String())
	}
	// A person has the task go on: queued again, it is no news, whatever why its report keeps.
	out.Reset()
	if err := st.Answer(task.ID, "Go on"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.check(context.Background()); err != nil || out.String() != "" {
		t.Errorf("a task a person had go on = %q, %v", out.String(), err)
	}
}

// TestWatchWaitsForATaskThatMayGoOnByItself has a task need a person while kamar does not know yet whether it goes back
// to the queue: the watch says nothing and does not end, and then tells how it stays or, once it ran again, how it ends.
func TestWatchWaitsForATaskThatMayGoOnByItself(t *testing.T) {
	for name, c := range map[string]struct {
		goesOn bool
		says   string
	}{
		"it waits for the user":     {false, "kamar task t1 needs a person (api): "},
		"it goes back to the queue": {true, "kamar task t1 done (api)"},
	} {
		t.Run(name, func(t *testing.T) {
			task := doneTask(false, taskEnded)
			task["state"], task["unsettled"], task["why"] = "needs_human", true, agent.ErrSignedOut.Error()
			p := newPRServer(t, task)
			w, out := p.watch(filepath.Join(t.TempDir(), "w.json"), time.Minute, newWatchClock(taskEnded))
			look := func(over bool) {
				t.Helper()
				if got, _, err := w.check(t.Context()); err != nil || got != over {
					t.Errorf("the watch ends = %v, not %v; %v", got, over, err)
				}
			}
			look(false)
			p.set("unsettled", false)
			if c.goesOn {
				p.set("state", "queued")
				look(false)
				if out.String() != "" {
					t.Errorf("the watch said %q of a task that goes on by itself", out.String())
				}
				p.set("state", "done")
				p.set("why", "")
				p.set("ended", taskEnded.Add(time.Minute).Format(time.RFC3339Nano))
			}
			if out.String() != "" {
				t.Errorf("the watch said %q before kamar knew", out.String())
			}
			look(true)
			if got := out.String(); !strings.HasPrefix(got, c.says) || strings.Count(got, "\n") != 1 {
				t.Errorf("the watch said %q", got)
			}
		})
	}
	if l := statusLine(watched{ID: "t1", State: "needs_human", Unsettled: true}, false); !strings.Contains(l, "may go on by itself") {
		t.Errorf("a session that starts is told %q", l)
	}
}

// TestTheWatchOnKamarServesComputerWaitsForATaskThatMayGoOnByItself has kamar watch and kamar mcp, which read the store
// in a process of their own, meet a task that ended as Claude Code said that nobody is signed in: they go by what kamar
// serve keeps there, and the watch looks again though nothing else in the store changes.
func TestTheWatchOnKamarServesComputerWaitsForATaskThatMayGoOnByItself(t *testing.T) {
	mine := account.Known{Folder: "~/.claude", Identity: account.Identity{SignedIn: true, Email: "me@example.com", Plan: "max"}}
	unread, out := mine, account.Known{Folder: "~/.claude"}
	unread.Unread = true
	for name, c := range map[string]struct {
		read account.Known
		says string
	}{
		"nobody is signed in":           {out, " needs a person (api): "},
		"the subscription was not read": {unread, " done (api)"},
	} {
		t.Run(name, func(t *testing.T) {
			st := watchWorld(t)
			id := addAs(t, "a", "api", "One")
			task, err := st.Get(id)
			if err != nil {
				t.Fatal(err)
			}
			tells := func(k account.Known, at time.Time) {
				t.Helper()
				if err := st.SetMachineAccounts(task.Machine, account.Accounts{Tasks: "~/.claude", Known: []account.Known{k}}, at); err != nil {
					t.Fatal(err)
				}
			}
			tells(mine, time.Now().Add(-5*time.Minute))
			finish(t, st, id, store.NeedsHuman, factory.Report{NeedsHuman: true}, agent.ErrSignedOut.Error())
			unsettled := func() bool { return strings.Contains(tool(t, "a", "get_task", `{"id":"`+id+`"}`), `"unsettled":true`) }
			if !unsettled() {
				t.Error("kamar mcp says that the task needs a person before kamar knows")
			}

			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			lines, looks := make(chan string, 8), make(chan bool, 64)
			w := &taskWatch{session: "a", out: io.Discard, errs: io.Discard, statePath: filepath.Join(t.TempDir(), "w.json"),
				tell: func(t watched) { lines <- newsLine(t) }, checked: func(over bool) { looks <- over }}
			changes, closes, err := w.connect(ctx, true)
			if err != nil {
				t.Fatal(err)
			}
			defer closes()
			ended := make(chan error, 1)
			go func() { ended <- w.run(ctx, changes) }()
			if over := within(t, "the watch to look at the tasks", looks); over || len(lines) != 0 {
				t.Errorf("before kamar knows, the watch ends = %v, and told %d changes", over, len(lines))
			}

			before, _ := st.Version()
			tells(c.read, time.Now().Add(time.Second))
			if after, _ := st.Version(); after != before {
				t.Error("the store says that a task changed, which this test is not to need")
			}
			if c.read.Unread {
				// Until kamar serve puts it back in the queue, which comes right after, it is no news either.
				if !unsettled() {
					t.Error("kamar mcp says that the task needs a person as it goes back to the queue")
				}
				if err := st.GoOnFrom(id, store.SubscriptionBack, nil); err != nil {
					t.Fatal(err)
				}
				finish(t, st, id, store.Done, factory.Report{}, "")
			}
			if err := <-ended; err != nil || ctx.Err() != nil {
				t.Fatalf("the watch ended with %v, %v", err, ctx.Err())
			}
			close(lines)
			var told []string
			for l := range lines {
				told = append(told, l)
			}
			if len(told) != 1 || !strings.Contains(told[0], c.says) {
				t.Errorf("the watch told %q", told)
			}
			if unsettled() {
				t.Error("kamar mcp says that the task may still go on by itself")
			}
		})
	}
}
