package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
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
	r, _ := json.Marshal(factory.Report{Commits: []string{"feat: retry"}, Rounds: []factory.Round{{Number: 1,
		Agent:  agent.Result{Text: "Retried the webhooks.", Turns: 4},
		Review: &factory.Review{Summary: "Fine.", Findings: []factory.Finding{{File: "a.go", Severity: "minor", Problem: "a name"}}}}}})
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
	if seven.Task != ids["done"] || seven.BriefStatus != "fresh" || seven.Brief == nil || seven.Brief.Why != "They got lost." ||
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

func TestStrangeProposesInsteadOfQueueing(t *testing.T) {
	s, ids := world(t)
	conv, _ := s.Store.AddConversation(store.Conversation{})
	s.Strange, s.Conversation = true, conv.ID
	names := map[string]bool{}
	for _, tl := range s.tools() {
		names[tl.Name] = true
	}
	if !names["propose"] || !names["status"] || !names["what_happened"] || names["add_task"] || names["cancel_task"] || names["publish_task"] {
		t.Errorf("Strange's tools = %v", names)
	}
	if text, failed := call(t, s, "add_task", `{"repo":"api","task":"x"}`); !failed || !strings.Contains(text, "Unknown tool") {
		t.Errorf("Strange queued a task: %s", text)
	}
	for args, want := range map[string]string{
		`{"why":"","items":[{"kind":"task","repo":"api","task":"x"}]}`: "why",
		`{"why":"w","items":[]}`: "at least one",
		`{"why":"w","items":[{"kind":"task","repo":"web","task":"x"}]}`:                    "not one of kamar's",
		`{"why":"w","items":[{"kind":"task","repo":"api","task":" "}]}`:                    "needs repo and task",
		`{"why":"w","items":[{"kind":"stop","id":"` + ids["done"] + `"}]}`:                 "only a queued or running",
		`{"why":"w","items":[{"kind":"publish","id":"` + ids["done"] + `"}]}`:              "pull/7",
		`{"why":"w","items":[{"kind":"stop","id":"` + ids["running"] + `","task":"x"}]}`:   "only the id",
		`{"why":"w","items":[{"kind":"merge","id":"x"}]}`:                                  "task, stop, publish or note",
		`{"why":"w","items":[{"kind":"task","repo":"api","task":"x","issue":"rm -rf /"}]}`: "Linear identifier",
	} {
		if text, failed := call(t, s, "propose", args); !failed || !strings.Contains(text, want) {
			t.Errorf("propose %s = %s, want %q", args, text, want)
		}
	}
	var out struct {
		Proposal string `json:"proposal"`
		Items    int    `json:"items"`
	}
	callOK(t, s, "propose", `{"why":"The user wants the pager fixed and the old run stopped.","items":[`+
		`{"kind":"task","repo":"acme/api","task":"Fix the pager.\nIt pages twice.","assumed":"Que basta con una página por evento."},`+
		`{"kind":"task","repo":"api","task":"Bump the logger","pr":false,"base":"next","issue":"ENG-12"},`+
		`{"kind":"stop","id":"`+ids["running"][:5]+`"}]}`, &out)
	p, err := s.Store.GetProposal(out.Proposal)
	if err != nil || out.Items != 3 || p.Conversation != conv.ID || p.State != store.Pending {
		t.Fatalf("proposal = %+v, %v", p, err)
	}
	if i := p.Items[0]; i.Repo != "acme/api" || i.Source != src || !i.PR || i.Task != "Fix the pager.\nIt pages twice." || i.Assumed != "Que basta con una página por evento." {
		t.Errorf("item 1 = %+v", i)
	}
	if i := p.Items[1]; i.PR || i.Base != "next" || i.Issue != "ENG-12" {
		t.Errorf("item 2 = %+v", i)
	}
	if i := p.Items[2]; i.Target != ids["running"] || i.Task != "Make it running" {
		t.Errorf("item 3 = %+v", i)
	}
	if tasks, _ := s.Store.List(10); len(tasks) != 3 {
		t.Errorf("proposing queued tasks: %d", len(tasks))
	}
	s.Strange = false
	var v statusView
	callOK(t, s, "status", `{}`, &v)
	if len(v.Proposals) != 1 || v.Proposals[0].ID != p.ID || len(v.Proposals[0].Items) != 3 || v.Proposals[0].Items[0].Source != "" ||
		v.Proposals[0].Items[0].Task != "Fix the pager." {
		t.Errorf("proposals waiting = %+v", v.Proposals)
	}
	if text, failed := call(t, s, "propose", `{"why":"w","items":[{"kind":"stop","id":"x"}]}`); !failed || !strings.Contains(text, "Unknown tool") {
		t.Errorf("a session proposed: %s", text)
	}
}

func TestWhatHappenedSinceATime(t *testing.T) {
	s, ids := world(t)
	var v happenedView
	callOK(t, s, "what_happened", `{"since":"2h"}`, &v)
	if len(v.Ended) != 1 || v.Ended[0].ID != ids["done"] || len(v.Running) != 1 || v.Queued != 1 {
		t.Errorf("tasks: ended %+v, running %+v, queued %d", v.Ended, v.Running, v.Queued)
	}
	if len(v.Opened) != 3 || len(v.Merged) != 1 || v.Merged[0].Pull != "acme/api#6" || len(v.Closed) != 0 {
		t.Errorf("pulls: opened %d, merged %+v, closed %+v", len(v.Opened), v.Merged, v.Closed)
	}
	if len(v.Releases) != 1 || v.Releases[0].Name != "v1.1.0" || v.Releases[0].Pulls[0].Why != "Asked in ENG-6." {
		t.Errorf("releases = %+v", v.Releases)
	}
	if v.Waiting.Open != 2 || v.Waiting.Overlapping != 2 || v.Waiting.WithoutFreshBrief != 1 || len(v.Waiting.Longest) != 2 || v.Plan == nil {
		t.Errorf("waiting = %+v, plan = %+v", v.Waiting, v.Plan)
	}
	var later happenedView
	callOK(t, s, "what_happened", `{"since":"`+time.Now().Add(time.Hour).Format(time.RFC3339)+`"}`, &later)
	if len(later.Ended) != 0 || len(later.Opened) != 0 || len(later.Merged) != 0 || len(later.Releases) != 0 || later.Waiting.Open != 2 {
		t.Errorf("from an hour ahead: %+v", later)
	}
	var other happenedView
	callOK(t, s, "what_happened", `{"since":"7d","repo":"web"}`, &other)
	if len(other.Ended) != 0 || len(other.Opened) != 0 || other.Waiting.Open != 0 || len(other.Running) != 0 {
		t.Errorf("another repository: %+v", other)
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
