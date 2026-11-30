package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/store"
)

// hookWorld is watchWorld with a home of its own, so that the hooks touch no brain but the test's.
func hookWorld(t *testing.T) *store.Store {
	t.Helper()
	st := watchWorld(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("WONG_BRAIN", filepath.Join(home, ".wong"))
	t.Setenv("LINEAR_API_KEY", "")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	return st
}

// prompt runs the hook of a message of the user in a session, and gives the lines it adds to the session's context.
func prompt(t *testing.T, session string) []string {
	t.Helper()
	out, err := executeIn(t, `{"session_id": "`+session+`", "cwd": "`+t.TempDir()+`", "prompt": "hi"}`, "hook", "user-prompt-submit")
	if err != nil {
		t.Fatalf("user-prompt-submit: %v\n%s", err, out)
	}
	if out == "" {
		return nil
	}
	var a struct {
		HookSpecificOutput struct {
			HookEventName     string `json:"hookEventName"`
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(out), &a); err != nil || a.HookSpecificOutput.HookEventName != "UserPromptSubmit" {
		t.Fatalf("user-prompt-submit answered %q: %v", out, err)
	}
	return lines(a.HookSpecificOutput.AdditionalContext)
}

func TestEachMessageTellsWhatChangedInTheSessionsTasksOnce(t *testing.T) {
	st := hookWorld(t)
	one := addAs(t, "s", "api", "Fix the pager")
	two := addAs(t, "s", "web", "Fix the page")
	if got := prompt(t, "s"); got != nil {
		t.Errorf("while its tasks are queued: %q", got)
	}
	_ = st.Start(one)
	if got := prompt(t, "s"); got != nil {
		t.Errorf("once a task started, which asks nothing: %q", got)
	}
	finish(t, st, one, store.Done, approved, "")
	got := prompt(t, "s")
	if len(got) != 1 || got[0] != "kamar task "+one+" done (api): Fix the pager. no pull request; gates passed; reviewer approved: Looks right." {
		t.Errorf("once one was done: %q", got)
	}
	if got := prompt(t, "s"); got != nil {
		t.Errorf("the next message: %q", got)
	}
	finish(t, st, two, store.Waiting, factory.Report{Question: "Red or blue?"}, "")
	three := addAs(t, "s", "api", "Fix the logger")
	finish(t, st, three, store.Failed, factory.Report{}, "the computer stopped answering")
	got = prompt(t, "s")
	if len(got) != 2 || !slices.Contains(got, "kamar task "+two+" asks the user (web): Red or blue?") ||
		!slices.Contains(got, "kamar task "+three+" failed (api): the computer stopped answering") {
		t.Errorf("once two asked and three failed: %q", got)
	}
	if got := prompt(t, "s"); got != nil {
		t.Errorf("never twice: %q", got)
	}
	if got := prompt(t, "other"); got != nil {
		t.Errorf("a session that follows nothing hears %q", got)
	}
	if out, err := executeIn(t, `{"cwd": "/"}`, "hook", "user-prompt-submit"); err != nil || out != "" {
		t.Errorf("outside a session: %q, %v", out, err)
	}
	if path, _ := watchStatePath((&taskWatch{session: "other"}).scope()); fileExists(path) {
		t.Errorf("a session that follows nothing left %s", path)
	}
}

func TestTheHookAndKamarWatchDoNotRepeatEachOther(t *testing.T) {
	st := hookWorld(t)
	one := addAs(t, "s", "api", "One")
	two := addAs(t, "s", "api", "Two")
	three := addAs(t, "s", "web", "Three")
	finish(t, st, one, store.NotDone, factory.Report{}, "the gates kept failing")
	if out, _ := watchAs(t, "s"); out != "kamar task "+one+" not done (api): the gates kept failing\n" {
		t.Fatalf("the watch printed %q", out)
	}
	if got := prompt(t, "s"); got != nil {
		t.Errorf("after the watch told it: %q", got)
	}
	finish(t, st, two, store.Cancelled, factory.Report{}, "")
	if got := prompt(t, "s"); len(got) != 1 || got[0] != "kamar task "+two+" cancelled (api): Two" {
		t.Errorf("the hook told %q", got)
	}
	if out, _ := watchAs(t, "s"); out != "" {
		t.Errorf("after the hook told it, the watch printed %q", out)
	}
	// A watch of only some lines leaves the rest for the hook.
	finish(t, st, three, store.NeedsHuman, factory.Report{}, "the reviewer and the agent disagree")
	if out, _ := watchAs(t, "s", "--on", "done"); out != "" {
		t.Errorf("a watch of what is done printed %q", out)
	}
	if got := prompt(t, "s"); len(got) != 1 || got[0] != "kamar task "+three+" needs a person (web): the reviewer and the agent disagree" {
		t.Errorf("after a watch of what is done: %q", got)
	}
	if out, _ := watchAs(t, "s"); out != "" {
		t.Errorf("never twice: %q", out)
	}
}

func TestAResumedSessionHearsHowItsTasksStand(t *testing.T) {
	st := hookWorld(t)
	told := addAs(t, "s", "api", "Told")
	running := addAs(t, "s", "api", "Running")
	queued := addAs(t, "s", "web", "Queued")
	untold := addAs(t, "s", "web", "Untold")
	finish(t, st, told, store.Done, approved, "")
	if got := prompt(t, "s"); len(got) != 1 {
		t.Fatalf("the first message: %q", got)
	}
	_ = st.Start(running)
	finish(t, st, untold, store.Failed, factory.Report{}, "it broke")
	out, err := executeIn(t, `{"session_id": "s", "cwd": "`+t.TempDir()+`", "source": "resume"}`, "hook", "session-start")
	if err != nil {
		t.Fatal(err)
	}
	_, block, ok := strings.Cut(out, "kamar: the tasks this session follows:\n")
	if got := lines(block); !ok || len(got) != 3 || got[0] != "kamar task "+untold+" failed (web): it broke" ||
		!slices.Contains(got, "kamar task "+running+" is running (api): Running") ||
		!slices.Contains(got, "kamar task "+queued+" is queued (web): Queued") {
		t.Errorf("the session start says:\n%s", out)
	}
	if strings.Contains(out, told) {
		t.Errorf("the session start tells again what it was told:\n%s", out)
	}
	if got := prompt(t, "s"); got != nil {
		t.Errorf("the next message: %q", got)
	}
	if out, _ := executeIn(t, `{"session_id": "other", "cwd": "`+t.TempDir()+`"}`, "hook", "session-start"); strings.Contains(out, "kamar task") {
		t.Errorf("a session that follows nothing starts with:\n%s", out)
	}
}

func TestTheHookTellsNothingAtOnceWhenTheServerDoesNotAnswer(t *testing.T) {
	hookWorld(t)
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(slow.Close)
	t.Cleanup(func() { close(release) })
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	for name, url := range map[string]string{"slow": slow.URL, "down": down.URL} {
		worker := "server: " + url + "\nmachine: desk\nslots: 1\ntoken: t\n"
		if err := os.WriteFile(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "kamar", "worker.yaml"), []byte(worker), 0o600); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		got := prompt(t, "s")
		if took := time.Since(start); got != nil || took > hookTaskWait+time.Second {
			t.Errorf("with the server %s: %q after %s", name, got, took)
		}
	}
}

// Two looks at once at the same session, as a watch and a hook: the one that read the task earlier never records its
// older state over what the other told, so the line is told once.
func TestLooksAtOnceNeverRecordAnOlderStateOverWhatWasTold(t *testing.T) {
	state := filepath.Join(t.TempDir(), "w.json")
	task := map[string]any{"id": "t1", "state": "running", "repo": "api", "task": "Fix the pager"}
	var mu sync.Mutex
	reading, release := make(chan struct{}, 1), make(chan struct{})
	look := func(block bool) func(context.Context, string, map[string]any) (json.RawMessage, error) {
		return func(ctx context.Context, tool string, _ map[string]any) (json.RawMessage, error) {
			if tool == "following" {
				return json.RawMessage(`{"tasks":["t1"]}`), nil
			}
			mu.Lock()
			list, _ := json.Marshal([]map[string]any{task})
			mu.Unlock()
			if block {
				reading <- struct{}{}
				<-release
			}
			return list, nil
		}
	}
	watch := &taskWatch{session: "s", statePath: state, out: io.Discard, errs: io.Discard, call: look(true)}
	hook := &taskWatch{session: "s", statePath: state, out: io.Discard, errs: io.Discard, call: look(false)}
	byWatch := make(chan []watched, 1)
	go func() { news, _, _, _, _ := watch.look(context.Background()); byWatch <- news }()
	within(t, "the watch to read the task running", reading)
	mu.Lock()
	task["state"], task["ended"] = "cancelled", time.Now().UTC().Format(time.RFC3339Nano)
	mu.Unlock()
	told := make(chan []watched, 1)
	go func() { news, _, _, _, _ := hook.look(context.Background()); told <- news }()
	// The hook either waits for the watch's look to end or would have told the task meanwhile, before the watch
	// records what it read.
	var hookNews []watched
	select {
	case hookNews = <-told:
		told <- hookNews
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	if news := within(t, "the watch's look", byWatch); len(news) != 0 {
		t.Errorf("the watch told %v", news)
	}
	if news := within(t, "the hook's look", told); len(news) != 1 || news[0].State != "cancelled" {
		t.Errorf("the hook told %v", news)
	}
	for _, w := range []*taskWatch{watch, hook} {
		w.call = look(false)
		if news, _, _, _, err := w.look(context.Background()); err != nil || len(news) != 0 {
			t.Errorf("told again: %v, %v", news, err)
		}
	}
}
