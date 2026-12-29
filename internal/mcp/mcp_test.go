package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

const src = "https://github.com/acme/api"

type answer struct {
	ID     json.RawMessage `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *rpcError       `json:"error"`
}

func serve(t *testing.T, s *Server, lines ...string) []answer {
	t.Helper()
	var out strings.Builder
	if err := s.Serve(context.Background(), strings.NewReader(strings.Join(lines, "\n")+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	var answers []answer
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if line == "" {
			continue
		}
		var a answer
		if err := json.Unmarshal([]byte(line), &a); err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		answers = append(answers, a)
	}
	return answers
}

func TestModernListsSayHowLongTheyCanBeCached(t *testing.T) {
	s, _ := world(t)
	for _, method := range []string{"server/discover", "tools/list"} {
		got := serve(t, s, fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":%q,"params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`, method))
		var r struct {
			TTL   *int   `json:"ttlMs"`
			Scope string `json:"cacheScope"`
		}
		if err := json.Unmarshal(got[0].Result, &r); err != nil {
			t.Fatal(err)
		}
		if r.TTL == nil || *r.TTL != 0 || r.Scope != "private" {
			t.Errorf("%s: ttlMs %v, cacheScope %q", method, r.TTL, r.Scope)
		}
	}
}

// call runs a tool and returns its text and whether it failed.
func call(t *testing.T, s *Server, name, args string) (string, bool) {
	t.Helper()
	got := serve(t, s, fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, name, args))
	if len(got) != 1 || got[0].Error != nil {
		t.Fatalf("%s: %+v", name, got)
	}
	var r struct {
		Content []struct{ Text string }
		IsError bool
	}
	if err := json.Unmarshal(got[0].Result, &r); err != nil || len(r.Content) != 1 {
		t.Fatalf("%s: %s", name, got[0].Result)
	}
	return r.Content[0].Text, r.IsError
}

func callOK(t *testing.T, s *Server, name, args string, into any) {
	t.Helper()
	text, failed := call(t, s, name, args)
	if failed {
		t.Fatalf("%s failed: %s", name, text)
	}
	if err := json.Unmarshal([]byte(text), into); err != nil {
		t.Fatalf("%s: %v\n%s", name, err, text)
	}
}

// world is a kamar with a task of each kind, the pull requests #7 and #8 open and touching one file, and #6 merged
// and released as v1.1.0.
func world(t *testing.T) (*Server, map[string]string) {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ids := map[string]string{}
	for _, name := range []string{"done", "running", "queued"} {
		task, err := s.Add(store.Task{Source: src, Text: "Make it " + name + "\nwith detail", Issue: "ENG-" + name})
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = task.ID
	}
	s.Start(ids["done"])
	roundAt := time.Date(2026, 11, 25, 10, 2, 0, 0, time.UTC)
	r, _ := json.Marshal(factory.Report{Commits: []string{"feat: retry"}, Worktree: repo.Worktree{Dir: "/w/it's", Branch: "kamar/retry"}, Rounds: []factory.Round{{Number: 1,
		Agent:   agent.Result{Text: "Retried the webhooks.", Turns: 4, SessionID: "s-42"},
		Proofs:  []factory.Proof{{Point: "It retries", Files: []string{"go-test.txt"}}, {Point: "CI passes", NotDone: "it runs on the PR"}},
		Review:  &factory.Review{Summary: "Fine.", Findings: []factory.Finding{{File: "a.go", Severity: "minor", Problem: "a name"}}, At: roundAt.Add(3 * time.Minute)},
		Started: roundAt, Worked: roundAt.Add(2 * time.Minute), Ended: roundAt.Add(3 * time.Minute)}}})
	s.Finish(ids["done"], store.Done, r, "")
	s.SetPR(ids["done"], 7, "https://github.com/acme/api/pull/7")
	s.Start(ids["running"])
	s.SetUsage(agent.Usage{Status: "allowed", FiveHour: agent.Window{Utilization: 0.31}, SevenDay: agent.Window{Utilization: 0.6}})

	now := time.Now().UTC().Truncate(time.Second)
	merged := now.Add(-time.Hour)
	brief, _ := json.Marshal(factory.Brief{Summary: "Retries the webhooks.", Why: "They got lost.", SHA: "h7",
		Risks: []factory.BriefRisk{{Level: "high", What: "double delivery"}, {Level: "low", What: "logs"}}})
	for _, p := range []store.Pull{
		{Repo: "acme/api", TaskID: ids["done"], Pull: github.Pull{Number: 7, Title: "Retry webhooks", Author: "kamar", State: "open", HeadSHA: "h7", Head: "kamar/" + ids["done"], Created: now},
			Files: []github.File{{Path: "webhooks.go"}}},
		{Repo: "acme/api", Pull: github.Pull{Number: 8, Title: "Pager", Author: "bob", State: "open", Draft: true, HeadSHA: "h8", Created: now},
			Files: []github.File{{Path: "webhooks.go"}, {Path: "pager.go"}}},
		{Repo: "acme/api", Pull: github.Pull{Number: 6, Title: "Six", Author: "ann", State: "closed", Merged: &merged, MergeCommit: "m6", Created: now}},
	} {
		if err := s.SavePull(p); err != nil {
			t.Fatal(err)
		}
	}
	s.SetBrief("acme/api", 7, "h7", brief)
	six, _ := json.Marshal(factory.Brief{Summary: "Adds six.", Why: "Asked in ENG-6.", SHA: "h6"})
	s.SetBrief("acme/api", 6, "h6", six)
	s.SaveRelease(store.Release{Repo: "acme/api", Name: "v1.1.0", SHA: "m6", At: now, Pulls: []int{6}})
	s.SetSynced("acme/api", now)

	cfg := config.Config{Repos: []config.Repo{{Source: src, Base: "main", Gates: []string{"test=go test ./..."}}}}
	return &Server{Store: s, Config: config.Fixed(cfg), Version: "test"}, ids
}

func TestTheHandshakeAndTheTools(t *testing.T) {
	s, _ := world(t)
	got := serve(t, s,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"c","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":4,"method":"resources/list"}`,
		`not json`,
	)
	if len(got) != 5 {
		t.Fatalf("answers = %+v", got)
	}
	var init struct {
		ProtocolVersion string
		Instructions    string
		ServerInfo      struct{ Name string }
	}
	json.Unmarshal(got[0].Result, &init)
	if init.ProtocolVersion != "2025-06-18" || init.ServerInfo.Name != "kamar" || !strings.Contains(init.Instructions, "status") {
		t.Errorf("initialize = %s", got[0].Result)
	}
	var list struct {
		Tools []struct {
			Name        string
			InputSchema map[string]any
		}
	}
	json.Unmarshal(got[1].Result, &list)
	if len(list.Tools) != len(s.tools()) || list.Tools[0].Name != "status" || list.Tools[0].InputSchema["type"] != "object" {
		t.Errorf("tools/list = %s", got[1].Result)
	}
	if string(got[2].ID) != "3" || string(got[2].Result) != "{}" {
		t.Errorf("ping = %+v", got[2])
	}
	if got[3].Error == nil || got[3].Error.Code != codeNoMethod {
		t.Errorf("an unknown method = %+v", got[3])
	}
	if got[4].Error == nil || got[4].Error.Code != codeParse {
		t.Errorf("a line that is not JSON = %+v", got[4])
	}
}

func TestAModernClientCarriesItsVersion(t *testing.T) {
	s, _ := world(t)
	got := serve(t, s,
		`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"1999-01-01"}}}`,
	)
	var list struct {
		Tools      []any
		ResultType string
	}
	json.Unmarshal(got[0].Result, &list)
	if len(list.Tools) != len(s.tools()) || list.ResultType != "complete" {
		t.Errorf("a modern tools/list = %s", got[0].Result)
	}
	if got[1].Error == nil || got[1].Error.Code != codeUnsupported {
		t.Errorf("an unknown version = %+v", got[1])
	}
}

func TestStatusSaysWhatIsGoingOn(t *testing.T) {
	s, ids := world(t)
	var v statusView
	callOK(t, s, "status", `{}`, &v)
	if len(v.Running) != 1 || v.Running[0].ID != ids["running"] || v.Running[0].Repo != "acme/api" || v.Running[0].Task != "Make it running" {
		t.Errorf("running = %+v", v.Running)
	}
	if len(v.Queued) != 1 || len(v.Ended) != 1 || v.Ended[0].PR != "https://github.com/acme/api/pull/7" {
		t.Errorf("queued = %+v, ended = %+v", v.Queued, v.Ended)
	}
	if v.Pending.Open != 2 || v.Pending.WithoutFreshBrief != 1 || v.Pending.Overlapping != 2 || len(v.Pending.Newest) != 2 {
		t.Errorf("pending = %+v", v.Pending)
	}
	if len(v.Releases) != 1 || v.Releases[0].Name != "v1.1.0" || v.Plan == nil || v.Plan.FiveHour != 31 || v.Plan.Week != 60 {
		t.Errorf("releases = %+v, plan = %+v", v.Releases, v.Plan)
	}
	if len(v.Repos) != 1 || v.Repos[0].Repo != "acme/api" || v.Repos[0].Synced == nil {
		t.Errorf("repos = %+v", v.Repos)
	}
	if v.Plan.WeekPause != 0 || v.Plan.FiveHourPause != 0 {
		t.Errorf("without a pause, the plan = %+v", v.Plan)
	}
	s.Pause = func() plan.Limits { return plan.Limits{FiveHour: 0.9, SevenDay: 0.9} }
	callOK(t, s, "status", `{}`, &v)
	if v.Plan.WeekPause != 90 || v.Plan.FiveHourPause != 90 {
		t.Errorf("kamar stops at %d %% of the week and %d %% of the five hours", v.Plan.WeekPause, v.Plan.FiveHourPause)
	}
}

func TestTasksAndWhatCameOfThem(t *testing.T) {
	s, ids := world(t)
	var lines []taskLine
	callOK(t, s, "list_tasks", `{"state":"done","repo":"api"}`, &lines)
	if len(lines) != 1 || lines[0].ID != ids["done"] || lines[0].Issue != "ENG-done" {
		t.Errorf("list_tasks = %+v", lines)
	}
	callOK(t, s, "list_tasks", `{"repo":"other/repo"}`, &lines)
	if len(lines) != 0 {
		t.Errorf("tasks of another repository: %+v", lines)
	}
	var v taskView
	callOK(t, s, "get_task", fmt.Sprintf(`{"id":%q}`, ids["done"][:5]), &v)
	if v.Asked != "Make it done\nwith detail" || len(v.Rounds) != 1 || v.Rounds[0].AgentSaid != "Retried the webhooks." ||
		v.Rounds[0].Review == nil || !v.Rounds[0].Review.Approved || len(v.Rounds[0].Review.Findings) != 1 || v.Commits[0] != "feat: retry" {
		t.Errorf("get_task = %+v", v)
	}
	if p := v.Rounds[0].Proofs; len(p) != 2 || p[0].Files[0] != "go-test.txt" || p[1].NotDone != "it runs on the PR" {
		t.Errorf("the evidence map = %+v", p)
	}
	if rd := v.Rounds[0]; rd.Started == nil || !rd.Started.Equal(time.Date(2026, 11, 25, 10, 2, 0, 0, time.UTC)) || rd.Worked == nil ||
		!rd.Worked.Equal(rd.Started.Add(2*time.Minute)) || rd.TriedAt != nil || rd.Review.At == nil || rd.Ended == nil || !rd.Review.At.Equal(*rd.Ended) {
		t.Errorf("the round's times = %+v, its review's %v", rd, rd.Review.At)
	}
	if v.Branch != "kamar/retry" {
		t.Errorf("branch = %q", v.Branch)
	}
	if v.Resume != `cd '/w/it'\''s' && claude --resume s-42` || v.ResumeOn != "server" {
		t.Errorf("going on in Claude Code: %q on %q", v.Resume, v.ResumeOn)
	}
	if text, failed := call(t, s, "get_task", `{"id":"zzzz"}`); !failed || !strings.Contains(text, "no such task") {
		t.Errorf("a missing task: %q", text)
	}
	if text, failed := call(t, s, "get_task", `{"task":"x"}`); !failed || !strings.Contains(text, "unknown field") {
		t.Errorf("a wrong argument: %q", text)
	}
}

func TestQueueingWorkOnlyForKamarsRepositories(t *testing.T) {
	s, _ := world(t)
	if text, failed := call(t, s, "add_task", `{"repo":"acme/other","task":"Do it"}`); !failed || !strings.Contains(text, "acme/api") {
		t.Errorf("a repository kamar.yaml does not list: %q", text)
	}
	var added struct {
		ID          string
		State       string
		QueuedAhead int `json:"queued_ahead"`
	}
	callOK(t, s, "add_task", `{"repo":"api","task":"  Add a pager  ","start":true}`, &added)
	task, err := s.Store.Get(added.ID)
	if err != nil || task.Source != src || task.Base != "main" || task.Text != "Add a pager" || !task.WantsPR ||
		len(task.Gates) != 1 || task.Gates[0].Command != "go test ./..." || added.QueuedAhead != 1 {
		t.Errorf("the task queued = %+v, %+v", task, added)
	}
	callOK(t, s, "add_task", `{"repo":"https://github.com/acme/api","task":"No PR","base":"dev","pr":false}`, &added)
	if task, _ := s.Store.Get(added.ID); task.WantsPR || task.Base != "dev" {
		t.Errorf("a task without a pull request = %+v", task)
	}
}

func TestAddTaskOfReportMakesATaskWithNoGatesNorPullRequest(t *testing.T) {
	s, _ := world(t)
	for _, c := range []struct{ more, note string }{
		{`"start":true`, "serve runs it"},
		{`"start_mode":"auto"`, "starts on its own"},
		{`"pr":false`, "waits in the backlog"},
	} {
		var added struct {
			ID, Note   string
			ReportOnly bool `json:"report_only"`
		}
		callOK(t, s, "add_task", `{"repo":"api","task":"Compare the two pagers","report":true,`+c.more+`}`, &added)
		task, err := s.Store.Get(added.ID)
		if err != nil || !task.ReportOnly || task.WantsPR || len(task.Gates) != 0 || task.Text != "Compare the two pagers" {
			t.Errorf("with %s the task is %+v, %v", c.more, task, err)
		}
		if !added.ReportOnly || !strings.Contains(added.Note, "ends with its agent's report") || !strings.Contains(added.Note, c.note) {
			t.Errorf("with %s add_task says %+v", c.more, added)
		}
	}
	before, _ := s.Store.List(100)
	for more, want := range map[string]string{
		`"pr":true`:            "a report opens no pull request",
		`"issue":"ENG-1"`:      "name ENG-1 in the task's text",
		`"issue":"acme/api#7"`: "a report does not carry out an issue",
	} {
		if text, failed := call(t, s, "add_task", `{"repo":"api","task":"Compare them","report":true,`+more+`}`); !failed || !strings.Contains(text, want) {
			t.Errorf("a report with %s: %q, want %q", more, text, want)
		}
	}
	if after, _ := s.Store.List(100); len(after) != len(before) {
		t.Errorf("a report that was refused left a task: %d, then %d", len(before), len(after))
	}
	var plain struct {
		ID, Note   string
		ReportOnly bool `json:"report_only"`
	}
	callOK(t, s, "add_task", `{"repo":"api","task":"Review this and tell me"}`, &plain)
	if task, _ := s.Store.Get(plain.ID); task.ReportOnly || !task.WantsPR || len(task.Gates) != 1 || plain.ReportOnly || strings.Contains(plain.Note, "report") {
		t.Errorf("a task that says nothing of a report = %+v, %+v", task, plain)
	}
}

// Without GitHub there is nowhere to open a pull request: a task that does not say wants none, and one that asks for
// it keeps what it asked.
func TestATaskWantsNoPullRequestWithoutGitHub(t *testing.T) {
	s, _ := world(t)
	s.GitHub = func() bool { return false }
	var added struct{ ID string }
	callOK(t, s, "add_task", `{"repo":"api","task":"Add a pager"}`, &added)
	if task, _ := s.Store.Get(added.ID); task.WantsPR {
		t.Errorf("a task without GitHub = %+v", task)
	}
	callOK(t, s, "add_task", `{"repo":"api","task":"Add a pager","pr":true}`, &added)
	if task, _ := s.Store.Get(added.ID); !task.WantsPR {
		t.Errorf("a task that asks for a pull request = %+v", task)
	}
	s.GitHub = func() bool { return true }
	callOK(t, s, "add_task", `{"repo":"api","task":"Add a pager"}`, &added)
	if task, _ := s.Store.Get(added.ID); !task.WantsPR {
		t.Errorf("a task with GitHub = %+v", task)
	}
}

func TestCancellingAndPublishing(t *testing.T) {
	s, ids := world(t)
	var got struct{ State string }
	callOK(t, s, "cancel_task", fmt.Sprintf(`{"id":%q}`, ids["queued"]), &got)
	if got.State != "cancelled" {
		t.Errorf("cancelling a queued task = %+v", got)
	}
	callOK(t, s, "cancel_task", fmt.Sprintf(`{"id":%q}`, ids["running"]), &got)
	if got.State != "stopping" {
		t.Errorf("cancelling a running task = %+v", got)
	}
	var lines []taskLine
	callOK(t, s, "list_tasks", `{"state":"running"}`, &lines)
	if len(lines) != 1 || lines[0].State != "stopping" {
		t.Errorf("a task asked to stop = %+v", lines)
	}
	if text, failed := call(t, s, "publish_task", fmt.Sprintf(`{"id":%q}`, ids["done"])); !failed || !strings.Contains(text, "cannot publish") {
		t.Errorf("publishing without GitHub: %q", text)
	}
	s.Publish = func(_ context.Context, task store.Task) (github.Opened, error) {
		if task.ID != ids["done"] {
			return github.Opened{}, errors.New("wrong task")
		}
		return github.Opened{Number: 7, URL: task.PRURL}, nil
	}
	var pr struct {
		PR  int
		URL string
	}
	callOK(t, s, "publish_task", fmt.Sprintf(`{"id":%q}`, ids["done"]), &pr)
	if pr.PR != 7 || pr.URL != "https://github.com/acme/api/pull/7" {
		t.Errorf("publish_task = %+v", pr)
	}
}

// cancel_task drops a task that waits for a person or for the user's answer, as the decision's option to cancel it does,
// and still refuses one that has ended.
func TestCancellingATaskThatWaitsForAPerson(t *testing.T) {
	s, ids := world(t)
	ctx := AsUser(context.Background(), "phone")
	for _, state := range []store.State{store.NeedsHuman, store.Waiting} {
		task, _ := s.Store.Add(store.Task{Source: src, Text: "Make it " + string(state)})
		s.Store.Start(task.ID)
		d, _ := json.Marshal(factory.ReviewerStop(4, "A reviewer found these problems:\n- [major] a.go:1: x\n", false))
		report := `{"Worktree":{"Dir":"/w/x","Branch":"kamar/x"},"NeedsHuman":true,"Why":"the reviewer still finds problems after 4 rounds","Decision":` + string(d) + `}`
		if err := s.Store.Finish(task.ID, state, json.RawMessage(report), ""); err != nil {
			t.Fatal(err)
		}
		out, err := s.Call(ctx, "cancel_task", json.RawMessage(fmt.Sprintf(`{"id":%q,"reason":"not worth another round"}`, task.ID)))
		if err != nil {
			t.Fatalf("cancelling a task %s: %v", state, err)
		}
		if text := fmt.Sprint(out); !strings.Contains(text, "cancelled") {
			t.Errorf("cancelling a task %s = %s", state, text)
		}
		got, _ := s.Store.Get(task.ID)
		if got.State != store.Cancelled || got.Stopped == nil || got.Stopped.By != store.StopByUser || got.Stopped.Name != "phone" ||
			got.Stopped.Reason != "not worth another round" || got.Stopped.At.IsZero() || !strings.Contains(string(got.Report), `"Branch":"kamar/x"`) {
			t.Errorf("a task %s cancelled = %+v, stopped by %+v", state, got, got.Stopped)
		}
	}
	text, failed := call(t, s, "cancel_task", fmt.Sprintf(`{"id":%q}`, ids["done"]))
	if !failed || !strings.Contains(text, "is done: it has ended") {
		t.Errorf("cancelling a done task: %q", text)
	}
	if got, _ := s.Store.Get(ids["done"]); got.State != store.Done {
		t.Errorf("a done task asked to cancel is %s", got.State)
	}
}

func TestPullRequestsTheirBriefsAndReleases(t *testing.T) {
	s, ids := world(t)
	var pulls []pullLine
	callOK(t, s, "list_pulls", `{}`, &pulls)
	for _, p := range pulls {
		if p.Pull == "acme/api#8" && p.BriefStatus != "ask" {
			t.Errorf("a pull request of a repository kamar does not know to be private: %+v", p)
		}
	}
	s.Store.SetVisibility("acme/api", false)
	callOK(t, s, "list_pulls", `{}`, &pulls)
	if len(pulls) != 2 {
		t.Fatalf("open pulls = %+v", pulls)
	}
	byNumber := map[string]pullLine{}
	for _, p := range pulls {
		byNumber[p.Pull] = p
	}
	seven, eight := byNumber["acme/api#7"], byNumber["acme/api#8"]
	if seven.Task != ids["done"] || seven.HeadSHA != "h7" || seven.BriefStatus != "fresh" || seven.Brief == nil || seven.Brief.Why != "They got lost." ||
		len(seven.Brief.HighRisks) != 1 || len(seven.Overlaps) != 1 || seven.Overlaps[0] != 8 {
		t.Errorf("#7 = %+v", seven)
	}
	if eight.State != "draft" || eight.BriefStatus != "none" || eight.Brief != nil {
		t.Errorf("#8 = %+v", eight)
	}
	callOK(t, s, "list_pulls", `{"state":"merged","repo":"acme/api"}`, &pulls)
	if len(pulls) != 1 || pulls[0].Pull != "acme/api#6" || pulls[0].Merged == nil {
		t.Errorf("merged pulls = %+v", pulls)
	}
	if pulls[0].MergedAlone {
		t.Errorf("#6, merged by a person, merged alone: %+v", pulls[0])
	}
	if err := s.Store.SetFlag(watch.MergedAlone+ids["done"], "acme/api#6"); err != nil {
		t.Fatal(err)
	}
	callOK(t, s, "list_pulls", `{"state":"merged","repo":"acme/api"}`, &pulls)
	if len(pulls) != 1 || !pulls[0].MergedAlone {
		t.Errorf("#6, merged by kamar by itself = %+v", pulls)
	}
	s.Store.SetFlag(watch.RevertedBy("acme/api", 6), "8")
	s.Store.SetFlag(watch.RevertOf("acme/api", 8), "6")
	var undone, undoing []pullLine
	callOK(t, s, "list_pulls", `{"state":"merged","repo":"acme/api"}`, &undone)
	if len(undone) != 1 || undone[0].RevertedBy != 8 || undone[0].Reverts != 0 {
		t.Errorf("#6, undone by #8 = %+v", undone)
	}
	callOK(t, s, "list_pulls", `{"state":"open","q":"pager"}`, &undoing)
	if len(undoing) != 1 || undoing[0].Reverts != 6 || undoing[0].RevertedBy != 0 {
		t.Errorf("#8, undoing #6 = %+v", undoing)
	}
	var six pullView
	callOK(t, s, "get_pull", `{"repo":"acme/api","number":6}`, &six)
	if six.RevertedBy != 8 {
		t.Errorf("get_pull #6 = %+v", six.pullLine)
	}
	eight8, err := s.Store.GetPull("acme/api", 8)
	if err != nil {
		t.Fatal(err)
	}
	closed := eight8
	closed.Pull.State, closed.Pull.Merged = "closed", nil
	s.Store.SavePull(closed)
	var reopened []pullLine
	callOK(t, s, "list_pulls", `{"state":"merged","repo":"acme/api"}`, &reopened)
	var six2 pullView
	callOK(t, s, "get_pull", `{"repo":"acme/api","number":6}`, &six2)
	if len(reopened) != 1 || reopened[0].RevertedBy != 0 || six2.RevertedBy != 0 {
		t.Errorf("#6, once #8 closed without merging, still undone: %+v, %+v", reopened, six2.pullLine)
	}
	s.Store.SavePull(eight8)
	s.Store.SetFlag(watch.RevertedBy("acme/api", 6), "")
	s.Store.SetFlag(watch.RevertOf("acme/api", 8), "")
	var st statusView
	callOK(t, s, "status", `{}`, &st)
	seen := 0
	for _, p := range st.Pending.Newest {
		switch p.Pull {
		case "acme/api#7":
			seen++
			if p.AutoMerge == nil || p.AutoMerge.Mode != "off" || len(p.AutoMerge.Missing) == 0 {
				t.Errorf("#7, of a task, waiting in the status = %+v", p.AutoMerge)
			}
		case "acme/api#8":
			seen++
			if p.AutoMerge != nil {
				t.Errorf("#8, of no task, says how it merges by itself: %+v", p.AutoMerge)
			}
		}
	}
	if seen != 2 {
		t.Errorf("the status waits for %d of #7 and #8: %+v", seen, st.Pending.Newest)
	}
	var v pullView
	callOK(t, s, "get_pull", `{"number":6}`, &v)
	if v.Brief == nil || v.Brief.Summary != "Adds six." || v.ReleasedIn != "v1.1.0" || v.ReleasedAt == nil {
		t.Errorf("get_pull #6 = %+v", v)
	}
	var v7 pullView
	callOK(t, s, "get_pull", `{"repo":"api","number":7}`, &v7)
	if v7.Brief == nil || len(v7.Brief.Risks) != 2 || v7.Brief.Read != "h7" || len(v7.Touched) != 1 || v7.ReleasedIn != "" || v7.Merged != nil {
		t.Errorf("get_pull #7 = %+v", v7)
	}
	if text, failed := call(t, s, "get_pull", `{"number":99}`); !failed || !strings.Contains(text, "#99") {
		t.Errorf("a pull request kamar does not follow: %q", text)
	}
	var rels []releaseView
	callOK(t, s, "list_releases", `{"repo":"api"}`, &rels)
	if len(rels) != 1 || len(rels[0].Pulls) != 1 || rels[0].Pulls[0].Title != "Six" || rels[0].Pulls[0].Why != "Asked in ENG-6." {
		t.Errorf("list_releases = %+v", rels)
	}
}

func TestWhatHappenedSinceATime(t *testing.T) {
	s, ids := world(t)
	var v happenedShort
	callOK(t, s, "what_happened", `{"since":"2h"}`, &v)
	if len(v.Ended) != 1 || v.Ended[0].ID != ids["done"] || len(v.Running) != 1 || v.Queued != 1 {
		t.Errorf("tasks: ended %+v, running %+v, queued %d", v.Ended, v.Running, v.Queued)
	}
	if e := v.Ended[0]; e.Review != "approved" || e.GatesFailed || e.Pull != "acme/api#7" {
		t.Errorf("the task ended in a line: %+v", e)
	}
	states := map[string]string{}
	for _, p := range v.Pulls {
		if _, twice := states[p.Pull]; twice {
			t.Errorf("%s comes twice: %+v", p.Pull, v.Pulls)
		}
		states[p.Pull] = p.State
	}
	if len(v.Pulls) != 3 || states["acme/api#6"] != "merged" || states["acme/api#7"] != "open" || states["acme/api#8"] != "draft" {
		t.Errorf("pulls: %+v", v.Pulls)
	}
	for _, p := range v.Pulls {
		if p.Pull == "acme/api#6" && (p.At == nil || p.Author != "ann") || p.Pull == "acme/api#7" && (p.HighRisks != 1 || p.Author != "") {
			t.Errorf("a pull request in a line: %+v", p)
		}
	}
	if !strings.Contains(v.More, "get_pull") {
		t.Errorf("pulls in short: %+v, more %q", v.Pulls, v.More)
	}
	var whole happenedView
	callOK(t, s, "what_happened", `{"since":"2h","whole":true}`, &whole)
	if len(whole.Ended) != 1 || whole.Ended[0].Created == nil || len(whole.Pulls) != 3 || whole.Pulls[0].Brief == nil && whole.Pulls[1].Brief == nil {
		t.Errorf("what happened whole: ended %+v, pulls %+v", whole.Ended, whole.Pulls)
	}
	if len(v.Releases) != 1 || v.Releases[0].Name != "v1.1.0" || v.Releases[0].Pulls[0].Why != "Asked in ENG-6." {
		t.Errorf("releases = %+v", v.Releases)
	}
	if v.Waiting.Open != 2 || v.Waiting.Overlapping != 2 || v.Waiting.WithoutFreshBrief != 1 || len(v.Waiting.Longest) != 2 || v.Plan == nil {
		t.Errorf("waiting = %+v, plan = %+v", v.Waiting, v.Plan)
	}
	var later happenedShort
	callOK(t, s, "what_happened", `{"since":"`+time.Now().Add(time.Hour).Format(time.RFC3339)+`"}`, &later)
	if len(later.Ended) != 0 || len(later.Pulls) != 0 || len(later.Releases) != 0 || later.Waiting.Open != 2 {
		t.Errorf("from an hour ahead: %+v", later)
	}
	var other happenedShort
	callOK(t, s, "what_happened", `{"since":"7d","repo":"web"}`, &other)
	if len(other.Ended) != 0 || len(other.Pulls) != 0 || other.Waiting.Open != 0 || len(other.Running) != 0 {
		t.Errorf("another repository: %+v", other)
	}
	// A repository taken out of kamar's configuration keeps what happened in it, but nothing of it waits.
	gone := time.Now().UTC().Truncate(time.Second)
	for _, p := range []github.Pull{{Number: 35, Title: "Left open", Author: "ann", State: "open", Created: gone},
		{Number: 34, Title: "Merged before it left", Author: "ann", State: "closed", Merged: &gone, Created: gone}} {
		if err := s.Store.SavePull(store.Pull{Repo: "acme/gone", Pull: p, Files: []github.File{{Path: "webhooks.go"}}}); err != nil {
			t.Fatal(err)
		}
	}
	var without happenedView
	callOK(t, s, "what_happened", `{"since":"2h","whole":true}`, &without)
	var listed []string
	for _, p := range slices.Concat(without.Pulls, without.Waiting.Longest) {
		if strings.HasPrefix(p.Pull, "acme/gone#") {
			listed = append(listed, p.Pull)
		}
	}
	if !slices.Equal(listed, []string{"acme/gone#34"}) || without.Waiting.Open != 2 || without.Waiting.Overlapping != 2 {
		t.Errorf("with a repository out of the configuration: listed %v, waiting %+v", listed, without.Waiting)
	}
	if text, failed := call(t, s, "what_happened", `{"since":"yesterday"}`); !failed || !strings.Contains(text, "24h or 7d") {
		t.Errorf("a time it cannot read: %s", text)
	}
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	for in, want := range map[string]time.Time{"7d": now.AddDate(0, 0, -7), "90m": now.Add(-90 * time.Minute), "2026-11-13T09:00:00Z": time.Date(2026, 11, 13, 9, 0, 0, 0, time.UTC)} {
		if got, err := Since(in, now); err != nil || !got.Equal(want) {
			t.Errorf("Since(%q) = %v, %v", in, got, err)
		}
	}
	for _, bad := range []string{"0d", "-3h", "1.5d", ""} {
		if _, err := Since(bad, now); err == nil {
			t.Errorf("Since(%q) read a time", bad)
		}
	}
}

func TestAProjectKeepsToItsRepositories(t *testing.T) {
	s, _ := world(t)
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{
		{Source: src, Base: "main", Project: "Acme"},
		{Source: "/code/web", Project: "Web"},
	}})
	var all statusView
	callOK(t, s, "status", `{}`, &all)
	if len(all.Running) != 1 || len(all.Repos) != 2 || all.Repos[0].Project != "Acme" {
		t.Fatalf("without a project: %+v", all)
	}
	var asked statusView
	callOK(t, s, "status", `{"project":"Web"}`, &asked)
	if len(asked.Running) != 0 || len(asked.Repos) != 1 {
		t.Errorf("status of the Web project: %+v", asked)
	}
	if text, failed := call(t, s, "list_tasks", `{"project":"Nope"}`); !failed || !strings.Contains(text, "Acme, Web") {
		t.Errorf("a project kamar does not have: %s", text)
	}
	s.Project = "Web"
	var web statusView
	callOK(t, s, "status", `{}`, &web)
	if len(web.Running)+len(web.Queued)+len(web.Ended) != 0 || web.Pending.Open != 0 || len(web.Releases) != 0 || len(web.Repos) != 1 {
		t.Errorf("the Web project sees: %+v", web)
	}
	var tasks []taskLine
	callOK(t, s, "list_tasks", `{}`, &tasks)
	var pulls []pullLine
	callOK(t, s, "list_pulls", `{"state":"all"}`, &pulls)
	if len(tasks) != 0 || len(pulls) != 0 {
		t.Errorf("the Web project lists tasks %+v and pulls %+v", tasks, pulls)
	}
	if text, failed := call(t, s, "add_task", `{"repo":"acme/api","task":"x"}`); !failed || !strings.Contains(text, "not one of") {
		t.Errorf("queueing on another project's repository: %s", text)
	}
	s.Project = "Acme"
	var acme statusView
	callOK(t, s, "status", `{}`, &acme)
	if len(acme.Running) != 1 || acme.Pending.Open != 2 || len(acme.Repos) != 1 {
		t.Errorf("the Acme project sees: %+v", acme)
	}
}

func TestTheOpenIssuesToChooseFrom(t *testing.T) {
	s, _ := world(t)
	long := strings.Repeat("x", 5000)
	s.Issues = func(_ context.Context, project, _ string) (any, error) {
		return map[string]any{
			"issues": []map[string]any{
				{"ref": "ENG-1", "title": "Retry webhooks", "body": long, "labels": []string{"backend"}},
				{"ref": "ENG-2", "title": "Fix the pager", "task": map[string]string{"id": "t1", "state": "done"}},
				{"ref": "acme/api#3", "title": "Webhook docs", "body": "about webhooks"},
			},
			"linear": map[string]string{"state": "ok"}, "github": map[string]string{"state": "ok"},
		}, nil
	}
	var got struct {
		Issues []map[string]any `json:"issues"`
	}
	callOK(t, s, "list_issues", `{}`, &got)
	if len(got.Issues) != 3 || len(got.Issues[0]["body"].(string)) > 3100 {
		t.Errorf("all the issues = %d, the first body %d long", len(got.Issues), len(got.Issues[0]["body"].(string)))
	}
	callOK(t, s, "list_issues", `{"without_task":true,"query":"webhook"}`, &got)
	if len(got.Issues) != 2 || got.Issues[0]["ref"] != "ENG-1" || got.Issues[1]["ref"] != "acme/api#3" {
		t.Errorf("the issues about webhooks with no task = %+v", got.Issues)
	}
	callOK(t, s, "list_issues", `{"limit":1}`, &got)
	if len(got.Issues) != 1 {
		t.Errorf("limit 1 = %d issues", len(got.Issues))
	}
}

func TestManyIssuesWithLongBodiesFitWhatASessionReads(t *testing.T) {
	s, _ := world(t)
	long := strings.Repeat("The webhook gives up after the third retry and nobody hears of it.\n\n", 120)
	var issues []map[string]any
	for n := range 60 {
		issues = append(issues, map[string]any{"kind": "linear", "ref": fmt.Sprintf("ENG-%d", 100+n), "title": "Retry the webhooks that fail on the first try",
			"body": long, "state": "Todo", "state_type": "unstarted", "url": fmt.Sprintf("https://linear.app/acme/issue/ENG-%d/retry-the-webhooks", 100+n),
			"where": "ENG", "project": "Platform", "creator": "Ann Example", "labels": []string{"backend", "bug"}, "priority": 2,
			"priority_label": "High", "updated": "2026-12-01T10:00:00Z", "repo": "acme/api"})
	}
	// As kamar's server does, the list gives the first 6000 characters of each body, and all of the one asked whole.
	var asked []string
	s.Issues = func(_ context.Context, _, whole string) (any, error) {
		asked = append(asked, whole)
		var list []map[string]any
		for _, i := range issues {
			c := maps.Clone(i)
			if !strings.EqualFold(c["ref"].(string), whole) {
				c["body"] = c["body"].(string)[:6000]
			}
			list = append(list, c)
		}
		return map[string]any{"issues": list, "linear": map[string]string{"state": "ok"}, "github": map[string]string{"state": "ok"}}, nil
	}
	reply := func(args string) (int, []map[string]any) {
		t.Helper()
		var got struct {
			Issues []map[string]any `json:"issues"`
		}
		text, failed := call(t, s, "list_issues", args)
		if failed {
			t.Fatalf("list_issues failed: %s", text)
		}
		if err := json.Unmarshal([]byte(text), &got); err != nil {
			t.Fatal(err)
		}
		return len(text), got.Issues
	}
	size, got := reply(`{"limit":200}`)
	t.Logf("60 issues with bodies of %d characters: %d characters", len(long), size)
	if len(got) != 60 || size >= 30000 {
		t.Errorf("60 issues with long bodies = %d issues in %d characters", len(got), size)
	}
	if b := got[0]["body"].(string); !strings.HasPrefix(b, "The webhook gives up after the third retry and nobody hears of it. The webhook") || len([]rune(b)) > 160 {
		t.Errorf("the excerpt = %q", b)
	}
	if got[0]["creator"] != "Ann Example" {
		t.Errorf("the issue lost its creator: %+v", got[0])
	}
	_, got = reply(`{"query":"ENG-107","full_body":true}`)
	if len(got) != 1 || got[0]["body"] != long || got[0]["url"] == nil || asked[len(asked)-1] != "ENG-107" || asked[0] != "" {
		t.Errorf("the issue to read whole = %d issues, its body %d long", len(got), len(got[0]["body"].(string)))
	}
	// full_body with words that are no reference, or that other bodies mention, gives no body whole.
	issues[3]["body"] = "See ENG-107. " + long
	size, got = reply(`{"query":"webhook","full_body":true}`)
	if len(got) != 25 || size >= 30000 || got[0]["url"] != nil {
		t.Errorf("full_body with no reference = %d issues in %d characters", len(got), size)
	}
	_, got = reply(`{"query":"eng-107","full_body":true}`)
	for _, i := range got {
		if b := i["body"].(string); (i["ref"] == "ENG-107") != (b == long) {
			t.Errorf("full_body of ENG-107 gave %s a body %d long", i["ref"], len(b))
		}
	}
	if len(got) != 2 {
		t.Errorf("ENG-107 and the issue that mentions it = %d issues", len(got))
	}
}

func TestStatusSaysTheUsageThatHoldsTheQueueAndWhenItIsReadAgain(t *testing.T) {
	s, _ := world(t)
	s.Pause = func() plan.Limits { return plan.Limits{FiveHour: 0.9, SevenDay: 0.9} }
	var v struct {
		Plan map[string]any `json:"plan"`
	}
	callOK(t, s, "status", `{}`, &v)
	if _, held := v.Plan["held_until"]; held {
		t.Errorf("the plan holds the queue at 60%%: %v", v.Plan)
	}
	resets := time.Now().Add(48 * time.Hour)
	s.Store.SetUsage(agent.Usage{Status: "allowed", SevenDay: agent.Window{Utilization: 0.92, ResetsAt: resets}})
	_, read, _ := s.Store.Usage()
	next := read.Add(15 * time.Minute)
	s.Store.SetFlag(plan.NextRead, next.UTC().Format(time.RFC3339))
	callOK(t, s, "status", `{}`, &v)
	if v.Plan["held_why"] != "the plan is at 92% of the week" {
		t.Errorf("held_why = %v", v.Plan["held_why"])
	}
	for field, want := range map[string]time.Time{"held_until": resets, "as_of": read, "next_read": next} {
		got, _ := time.Parse(time.RFC3339, fmt.Sprint(v.Plan[field]))
		if !got.Equal(want.Truncate(time.Second)) {
			t.Errorf("%s = %v, not %s", field, v.Plan[field], want)
		}
	}
}

func TestStatusShowsNoUsageOfAWindowThatStartedOver(t *testing.T) {
	s, _ := world(t)
	s.Pause = func() plan.Limits { return plan.Limits{FiveHour: 0.9, SevenDay: 0.9} }
	// The usage of 2 December at 10:22, as kamar had it: read the day before, of a five-hour window that reset since.
	read := time.Date(2030, 12, 1, 11, 46, 0, 0, time.UTC)
	week := read.Add(5 * 24 * time.Hour)
	if err := s.Store.SetUsageAt(agent.Usage{Status: "allowed", FiveHour: agent.Window{Utilization: 0.95, ResetsAt: read.Add(150 * time.Minute)},
		SevenDay: agent.Window{Utilization: 0.40, ResetsAt: week}}, read); err != nil {
		t.Fatal(err)
	}
	now := read.Add(22*time.Hour + 36*time.Minute)
	s.now = func() time.Time { return now }
	var v struct {
		Plan map[string]any `json:"plan"`
	}
	callOK(t, s, "status", `{}`, &v)
	if v.Plan["five_hour_used_percent"] != float64(0) || v.Plan["five_hour_started_over"] != true || v.Plan["five_hour_resets"] != nil {
		t.Errorf("a five-hour window that started over shows %v", v.Plan)
	}
	if v.Plan["week_used_percent"] != float64(40) || v.Plan["week_started_over"] != nil || v.Plan["week_resets"] == nil {
		t.Errorf("the week, still on, shows %v", v.Plan)
	}
	if _, held := v.Plan["held_until"]; held {
		t.Errorf("a window that started over holds the queue: %v", v.Plan)
	}
	if v.Plan["stale"] != true {
		t.Errorf("a usage of 23 hours ago is not said to be old: %v", v.Plan)
	}
	now = read.Add(30 * time.Minute)
	v.Plan = nil
	callOK(t, s, "status", `{}`, &v)
	if v.Plan["five_hour_used_percent"] != float64(95) || v.Plan["five_hour_started_over"] != nil || v.Plan["stale"] != nil || v.Plan["held_until"] == nil {
		t.Errorf("a usage of half an hour ago, at 95%%, shows %v", v.Plan)
	}
}

func TestStatusSaysNoNextReadingNoWorkerWillMake(t *testing.T) {
	s, _ := world(t)
	s.Pause = func() plan.Limits { return plan.Limits{SevenDay: 0.9} }
	s.Store.SetUsage(agent.Usage{Status: "allowed", SevenDay: agent.Window{Utilization: 0.92, ResetsAt: time.Now().Add(48 * time.Hour)}})
	_, read, _ := s.Store.Usage()
	var v struct {
		Plan map[string]any `json:"plan"`
	}
	s.Store.SetFlag(plan.NextRead, read.Add(-10*time.Minute).UTC().Format(time.RFC3339))
	callOK(t, s, "status", `{}`, &v)
	if _, ok := v.Plan["next_read"]; ok {
		t.Errorf("a reading long past is still said: %v", v.Plan["next_read"])
	}
	s.Store.SetFlag(plan.NextRead, read.Add(15*time.Minute).UTC().Format(time.RFC3339))
	s.Store.SetPaused(true)
	callOK(t, s, "status", `{}`, &v)
	if _, ok := v.Plan["next_read"]; ok || v.Plan["held_until"] == nil {
		t.Errorf("paused by hand, the plan says %v", v.Plan)
	}
}

func TestStatusLeavesOutRepositoriesNoLongerConfigured(t *testing.T) {
	s, _ := world(t)
	now := time.Now().UTC().Truncate(time.Second)
	for _, n := range []int{35, 36, 37} {
		if err := s.Store.SavePull(store.Pull{Repo: "acme/archived", Pull: github.Pull{Number: n, Title: "Old", Author: "ann", State: "open", Created: now},
			Files: []github.File{{Path: "webhooks.go"}}}); err != nil {
			t.Fatal(err)
		}
	}
	s.Store.SaveRelease(store.Release{Repo: "acme/archived", Name: "v9.0.0", SHA: "a9", At: now.Add(time.Minute)})
	s.Store.SetBranchCI("acme/api", &store.BranchCI{Branch: "main", State: "failing", Since: now, Read: now})
	var v statusView
	callOK(t, s, "status", `{}`, &v)
	if v.Pending.Open != 2 || len(v.Pending.Newest) != 2 || v.Pending.Overlapping != 2 {
		t.Errorf("pending = %+v; want only acme/api's", v.Pending)
	}
	for _, p := range v.Pending.Newest {
		if !strings.HasPrefix(p.Pull, "acme/api#") || len(p.Overlaps) != 1 {
			t.Errorf("a pull request waits: %+v", p)
		}
	}
	if len(v.Releases) != 1 || v.Releases[0].Repo != "acme/api" {
		t.Errorf("releases = %+v", v.Releases)
	}
	if len(v.Repos) != 1 || v.Repos[0].CI == nil || v.Repos[0].CI.State != "failing" {
		t.Errorf("repos = %+v; want the CI of acme/api's main branch", v.Repos)
	}
}

func TestListPullsLeavesOutTheOpenOnesOfRepositoriesNoLongerConfigured(t *testing.T) {
	s, _ := world(t)
	now := time.Now().UTC().Truncate(time.Second)
	for _, p := range []github.Pull{
		{Number: 33, State: "closed"},
		{Number: 34, State: "closed", Merged: &now},
		{Number: 35, State: "open"},
		{Number: 36, State: "open", Draft: true},
	} {
		p.Title, p.Author, p.Created = "Old", "ann", now
		if err := s.Store.SavePull(store.Pull{Repo: "acme/archived", Pull: p}); err != nil {
			t.Fatal(err)
		}
	}
	for args, want := range map[string][]string{
		`{}`:                 {"acme/api#7", "acme/api#8"},
		`{"state":"open"}`:   {"acme/api#7", "acme/api#8"},
		`{"state":"merged"}`: {"acme/api#6", "acme/archived#34"},
		`{"state":"closed"}`: {"acme/archived#33"},
		`{"state":"all"}`:    {"acme/api#6", "acme/api#7", "acme/api#8", "acme/archived#33", "acme/archived#34"},
		`{"state":"open","repo":"acme/archived"}`:   {},
		`{"state":"merged","repo":"acme/archived"}`: {"acme/archived#34"},
	} {
		var pulls []pullLine
		callOK(t, s, "list_pulls", args, &pulls)
		got := []string{}
		for _, p := range pulls {
			got = append(got, p.Pull)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("list_pulls %s = %v; want %v", args, got, want)
		}
	}
	var open []pullLine
	callOK(t, s, "list_pulls", `{"state":"open"}`, &open)
	var v statusView
	callOK(t, s, "status", `{}`, &v)
	if v.Pending.Open != len(open) {
		t.Errorf("status counts %d open pull requests and list_pulls lists %d", v.Pending.Open, len(open))
	}
}

func TestCancellingKeepsWhoAskedAndWhy(t *testing.T) {
	s, ids := world(t)
	ctx := WithSession(WithMachine(context.Background(), "desk"), "session-1")
	if _, err := s.Call(ctx, "cancel_task", json.RawMessage(fmt.Sprintf(`{"id":%q,"reason":"it is the wrong repository"}`, ids["running"]))); err != nil {
		t.Fatal(err)
	}
	var lines []taskLine
	callOK(t, s, "list_tasks", `{"state":"running"}`, &lines)
	if len(lines) != 1 || lines[0].Stopped == nil || lines[0].Stopped.By != store.StopBySession || lines[0].Stopped.Name != "session-1" ||
		lines[0].Stopped.Machine != "desk" || lines[0].Stopped.Reason != "it is the wrong repository" || lines[0].Stopped.At.IsZero() {
		t.Errorf("a task a session stopped = %+v", lines)
	}

	if _, err := s.Call(AsUser(context.Background(), "phone"), "cancel_task", json.RawMessage(fmt.Sprintf(`{"id":%q}`, ids["queued"]))); err != nil {
		t.Fatal(err)
	}
	if task, _ := s.Store.Get(ids["queued"]); task.Stopped == nil || task.Stopped.By != store.StopByUser || task.Stopped.Name != "phone" || task.Stopped.Reason != "" {
		t.Errorf("a task the user stopped from the phone without a reason keeps %+v", task.Stopped)
	}

	more, _ := s.Store.Add(store.Task{Source: src, Text: "Another"})
	long := strings.Repeat("x", store.MaxStopReason+1)
	if text, failed := call(t, s, "cancel_task", fmt.Sprintf(`{"id":%q,"reason":%q}`, more.ID, long)); !failed || !strings.Contains(text, "too long") {
		t.Errorf("a reason too long: %q", text)
	}
	if task, _ := s.Store.Get(more.ID); task.State != store.Queued {
		t.Errorf("a task stopped with a reason too long is %s", task.State)
	}
}

func TestAnsweringARunningTaskTellsItsAgentWithoutStoppingIt(t *testing.T) {
	s, ids := world(t)
	var out struct {
		ID      string
		State   string
		Message int64
	}
	callOK(t, s, "answer_task", `{"id":"`+ids["running"]+`","answer":"Leave the old endpoint as it is."}`, &out)
	if out.ID != ids["running"] || out.State != string(store.Running) || out.Message == 0 {
		t.Errorf("answer_task = %+v", out)
	}
	if task, _ := s.Store.Get(ids["running"]); task.State != store.Running {
		t.Errorf("the task is %s", task.State)
	}
	ms, err := s.Store.TaskMessages(ids["running"])
	if err != nil || len(ms) != 1 || ms[0].Text != "Leave the old endpoint as it is." || ms[0].Sender != "" {
		t.Errorf("the task's messages = %+v %v", ms, err)
	}
	if text, failed := call(t, s, "answer_task", `{"id":"`+ids["running"]+`","option":1}`); !failed || !strings.Contains(text, "waits on no decision") {
		t.Errorf("an option to a running task = %s", text)
	}
	if text, failed := call(t, s, "answer_task", `{"id":"`+ids["queued"]+`","answer":"Hurry."}`); !failed || !strings.Contains(text, "queued") {
		t.Errorf("answering a queued task = %s", text)
	}
}

func TestAPullRequestThatWaitsForItsTurnSaysBehindWhichOne(t *testing.T) {
	s, ids := world(t)
	want := watch.Waiting{Base: "main", Behind: 6, Turn: 5, Computer: "desk"}
	seven, err := s.Store.GetPull("acme/api", 7)
	if err != nil {
		t.Fatal(err)
	}
	seven.Pull.Base = "main"
	s.Store.SavePull(seven)
	said := func() (task, pull, listed, newest *watch.Waiting, all []turnLine) {
		var tv taskView
		var pv pullView
		var pulls []pullLine
		var st statusView
		callOK(t, s, "get_task", `{"id":"`+ids["done"]+`"}`, &tv)
		callOK(t, s, "get_pull", `{"repo":"acme/api","number":7}`, &pv)
		callOK(t, s, "list_pulls", `{"repo":"acme/api"}`, &pulls)
		callOK(t, s, "status", `{}`, &st)
		for _, p := range pulls {
			if p.Pull == "acme/api#7" {
				listed = p.WaitsTurn
			}
		}
		for _, p := range st.Pending.Newest {
			if p.Pull == "acme/api#7" {
				newest = p.WaitsTurn
			}
		}
		if len(st.Waiting) != 0 {
			t.Errorf("the task waits for the user: %+v", st.Waiting)
		}
		return tv.WaitsTurn, pv.WaitsTurn, listed, newest, st.Pending.WaitingTurn
	}
	if task, pull, listed, newest, all := said(); task != nil || pull != nil || listed != nil || newest != nil || len(all) != 0 {
		t.Errorf("one that waits for no turn: %v %v %v %v %v", task, pull, listed, newest, all)
	}
	s.Store.SetFlag(watch.BaseWait("acme/api", 7), `{"base":"main","behind":6,"turn":5,"computer":"desk","head":"h7","tip":"b"}`)
	task, pull, listed, newest, all := said()
	for where, got := range map[string]*watch.Waiting{"get_task": task, "get_pull": pull, "list_pulls": listed, "status": newest} {
		if got == nil || *got != want {
			t.Errorf("%s says %+v", where, got)
		}
	}
	if len(all) != 1 || all[0] != (turnLine{Pull: "acme/api#7", Task: ids["done"], Waiting: want}) {
		t.Errorf("status says of all of them %+v", all)
	}
}
