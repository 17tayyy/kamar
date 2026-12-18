package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/store"
)

// as runs a tool for a Claude Code session, and returns its text and whether it failed.
func as(t *testing.T, s *Server, session, name, args string) (string, bool) {
	t.Helper()
	out, err := s.Call(WithSession(context.Background(), session), name, json.RawMessage(args))
	if err != nil {
		return err.Error(), true
	}
	data, _ := json.Marshal(out)
	return string(data), false
}

func asOK(t *testing.T, s *Server, session, name, args string, into any) {
	t.Helper()
	text, failed := as(t, s, session, name, args)
	if failed {
		t.Fatalf("%s failed: %s", name, text)
	}
	if into != nil {
		if err := json.Unmarshal([]byte(text), into); err != nil {
			t.Fatalf("%s: %v\n%s", name, err, text)
		}
	}
}

func ids(lines []taskLine) []string {
	var out []string
	for _, l := range lines {
		out = append(out, l.ID)
	}
	slices.Sort(out)
	return out
}

func sorted(s ...string) []string {
	slices.Sort(s)
	return s
}

func TestATaskIsFollowedByTheSessionThatQueuesIt(t *testing.T) {
	s, _ := world(t)
	var added struct{ ID string }
	asOK(t, s, "session-a", "add_task", `{"repo":"api","task":"Add a pager"}`, &added)
	if got, _ := s.Store.Followers(added.ID); !slices.Equal(got, []string{"session-a"}) {
		t.Errorf("the sessions that follow it = %v", got)
	}
	s.Session = "session-b"
	callOK(t, s, "add_task", `{"repo":"api","task":"Add a logger"}`, &added)
	if got, _ := s.Store.Followers(added.ID); !slices.Equal(got, []string{"session-b"}) {
		t.Errorf("a server for one session: %v", got)
	}
	s.Session = ""
	asOK(t, s, "", "add_task", `{"repo":"api","task":"Add a metric"}`, &added)
	if got, _ := s.Store.Followers(added.ID); len(got) != 0 {
		t.Errorf("a task queued outside any session is followed by %v", got)
	}
	if text, failed := as(t, s, "", "follow", `{"all":true}`); !failed || !strings.Contains(text, "names no session") {
		t.Errorf("following outside a session = %q", text)
	}
}

func TestFollowingAndUnfollowing(t *testing.T) {
	s, ids0 := world(t)
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{
		{Source: src, Base: "main", Project: "shop"},
		{Source: "https://github.com/acme/web", Base: "main", Project: "site"},
	}})
	web, _ := s.Store.Add(store.Task{Source: "https://github.com/acme/web", Text: "Fix the page", Issue: "ENG-9"})
	var lines []taskLine
	asOK(t, s, "c", "list_tasks", `{"followed":true}`, &lines)
	if len(lines) != 0 {
		t.Errorf("a session that follows nothing sees %v", ids(lines))
	}
	var v FollowingView
	asOK(t, s, "c", "follow", fmt.Sprintf(`{"task":%q}`, ids0["done"][:5]), &v)
	if !slices.Equal(v.Tasks, []string{ids0["done"]}) || v.Endless() {
		t.Errorf("following a task = %+v", v)
	}
	asOK(t, s, "c", "list_tasks", `{"followed":true}`, &lines)
	if !slices.Equal(ids(lines), []string{ids0["done"]}) {
		t.Errorf("list_tasks followed = %v", ids(lines))
	}
	asOK(t, s, "c", "follow", `{"issue":"ENG-9"}`, &v)
	if !v.Endless() {
		t.Errorf("an issue may get new tasks: %+v", v)
	}
	asOK(t, s, "c", "list_tasks", `{"followed":true}`, &lines)
	if want := sorted([]string{ids0["done"], web.ID}...); !slices.Equal(ids(lines), want) {
		t.Errorf("following an issue = %v", ids(lines))
	}
	asOK(t, s, "c", "unfollow", `{"issue":"ENG-9"}`, nil)
	asOK(t, s, "c", "follow", `{"project":"shop"}`, &v)
	if !v.Endless() {
		t.Errorf("a project's tasks may grow: %+v", v)
	}
	asOK(t, s, "c", "list_tasks", `{"followed":true}`, &lines)
	if want := sorted([]string{ids0["done"], ids0["running"], ids0["queued"]}...); !slices.Equal(ids(lines), want) {
		t.Errorf("following a project = %v", ids(lines))
	}
	asOK(t, s, "c", "unfollow", fmt.Sprintf(`{"task":%q}`, ids0["running"]), &v)
	if !slices.Equal(v.Skipped, []string{ids0["running"]}) {
		t.Errorf("a task unfollowed within a project it follows = %+v", v)
	}
	var st statusView
	asOK(t, s, "c", "status", `{"followed":true}`, &st)
	if len(st.Running) != 0 || len(st.Queued) != 1 || st.Queued[0].ID != ids0["queued"] {
		t.Errorf("status followed: running %v, queued %v", ids(st.Running), ids(st.Queued))
	}
	asOK(t, s, "c", "status", `{}`, &st)
	if len(st.Running) != 1 || len(st.Queued) != 2 {
		t.Errorf("status of everything: running %v, queued %v", ids(st.Running), ids(st.Queued))
	}
	v = FollowingView{}
	asOK(t, s, "c", "follow", fmt.Sprintf(`{"task":%q}`, ids0["running"]), &v)
	if len(v.Skipped) != 0 {
		t.Errorf("following it again = %+v", v)
	}
	asOK(t, s, "c", "unfollow", `{"project":"shop"}`, nil)
	asOK(t, s, "c", "follow", `{"repo":"acme/web"}`, nil)
	asOK(t, s, "c", "list_tasks", `{"followed":true}`, &lines)
	if want := sorted([]string{ids0["done"], ids0["running"], web.ID}...); !slices.Equal(ids(lines), want) {
		t.Errorf("following a repository = %v", ids(lines))
	}
	asOK(t, s, "c", "follow", `{"all":true}`, nil)
	asOK(t, s, "c", "list_tasks", `{"followed":true}`, &lines)
	if len(lines) != 4 {
		t.Errorf("following all = %v", ids(lines))
	}
	asOK(t, s, "other", "list_tasks", `{"followed":true}`, &lines)
	if len(lines) != 0 {
		t.Errorf("another session sees what this one follows: %v", ids(lines))
	}
	for _, args := range []string{`{}`, `{"task":"x","all":true}`, `{"project":"nope"}`, `{"repo":"acme/other"}`, `{"issue":"not one"}`, `{"task":"zzzz"}`} {
		if text, failed := as(t, s, "c", "follow", args); !failed {
			t.Errorf("follow %s = %s", args, text)
		}
	}
}

func TestAShortTaskSaysOnlyWhereItStands(t *testing.T) {
	s, ids0 := world(t)
	task, _ := s.Store.Add(store.Task{Source: src, Text: "Fix the pager"})
	s.Store.Start(task.ID)
	r, _ := json.Marshal(factory.Report{Question: "Which pager?", Rounds: []factory.Round{
		{Number: 1, Gates: []gates.Outcome{{Gate: gates.Gate{Name: "test"}, OK: false, Output: "FAIL"}}},
		{Number: 2, Gates: []gates.Outcome{{Gate: gates.Gate{Name: "test"}, OK: true}},
			Review: &factory.Review{Summary: "Almost.", Findings: []factory.Finding{{File: "p.go", Severity: "major", Problem: "a leak"}}}},
	}})
	s.Store.Finish(task.ID, store.Waiting, r, "")
	var v map[string]any
	callOK(t, s, "get_task", fmt.Sprintf(`{"id":%q,"short":true}`, task.ID), &v)
	if v["state"] != "waiting" || v["question"] != "Which pager?" || v["rounds"] != nil || v["asked"] != nil {
		t.Errorf("get_task short = %v", v)
	}
	g, _ := v["gates"].([]any)
	verdict, _ := v["verdict"].(map[string]any)
	if len(g) != 1 || g[0].(map[string]any)["passed"] != true || verdict == nil || verdict["approved"] != false || len(verdict["findings"].([]any)) != 1 {
		t.Errorf("the last round's gates and verdict: %v, %v", g, verdict)
	}
	var line taskLine
	callOK(t, s, "get_task", fmt.Sprintf(`{"id":%q,"short":true}`, ids0["done"]), &line)
	if line.PR == "" || line.Review == nil || !line.Review.Approved {
		t.Errorf("a done task in short = %+v", line)
	}
}

func TestATaskIsOfTheConversationWhoseAgentMakesIt(t *testing.T) {
	s, _ := world(t)
	c, err := s.Store.AddChat(store.ClaudeChat{Title: "the pager"})
	if err == nil {
		err = s.Store.SetChatSession(c.ID, "session-a", "")
	}
	if err != nil {
		t.Fatal(err)
	}
	for session, want := range map[string]string{"session-a": c.ID, "session-b": "", "": ""} {
		var added struct{ ID string }
		asOK(t, s, session, "add_task", `{"repo":"api","task":"Add a pager"}`, &added)
		if got, err := s.Store.Get(added.ID); err != nil || got.Chat != want {
			t.Errorf("the task of the session %q is of the conversation %q, %v; want %q", session, got.Chat, err, want)
		}
	}
	var lines []taskLine
	asOK(t, s, "", "list_tasks", `{"chat":"`+c.ID+`"}`, &lines)
	if len(lines) != 1 || lines[0].Chat != c.ID {
		t.Errorf("its tasks = %+v", lines)
	}
}
