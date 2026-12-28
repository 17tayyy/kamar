package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/api"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/secretproxy"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
)

// connectedToAServer has this computer connected with kamar worker connect to a kamar server of its own, and returns
// the server's store and this computer's.
func connectedToAServer(t *testing.T) (server, here *store.Store) {
	t.Helper()
	return connectedWith(t, config.Autostart{})
}

// connectedWith is connectedToAServer with a server whose factory works alone as auto says.
func connectedWith(t *testing.T, auto config.Autostart) (server, here *store.Store) {
	t.Helper()
	path := workerHome(t)
	data := t.TempDir()
	t.Setenv("KAMAR_DATA", data)
	conf := config.Fixed(config.Config{Repos: []config.Repo{{Source: "/code/api", Gates: []string{"go test ./..."}}}, Autostart: auto})
	server, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Close() })
	srv := httptest.NewServer((&api.Server{Store: server, Data: t.TempDir(), Config: conf, Tools: &mcp.Server{Store: server, Config: conf},
		Strange: &strange.Strange{Store: server, Config: conf, Data: t.TempDir()}}).Handler())
	t.Cleanup(srv.Close)
	_, token, err := server.AddDevice("desk (worker)")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "kamar.yaml"), []byte("repos:\n  - source: /code/api\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("server: "+srv.URL+"\nmachine: desk\nslots: 1\ntoken: "+token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if here, err = store.Open(filepath.Join(data, "kamar.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { here.Close() })
	return server, here
}

func TestAConnectedComputerListsTheServersTasks(t *testing.T) {
	server, here := connectedToAServer(t)
	there, _ := server.Add(store.Task{Source: "/code/api", Text: "Fix the pager on the server\nIt pages twice.", Gates: []gates.Gate{{Name: "go test", Command: "go test ./..."}}})
	running, _ := server.Add(store.Task{Source: "/code/api", Text: "Bump the logger", Machine: "laptop"})
	if _, ok, err := server.ClaimFor("laptop", "dev"); !ok || err != nil {
		t.Fatalf("claim = %v, %v", ok, err)
	}
	local, _ := here.Add(store.Task{Source: "/code/api", Text: "Only on this computer"})

	out, err := execute(t, "tasks")
	if err != nil || !strings.Contains(out, there.ID+"  queued") || !strings.Contains(out, running.ID+"  running") ||
		!strings.Contains(out, "Fix the pager on the server") || strings.Contains(out, local.ID) {
		t.Errorf("tasks = %v\n%s", err, out)
	}
	if out, err := execute(t, "tasks", "--running"); err != nil || out != running.ID+" on laptop, since now: Bump the logger\n" {
		t.Errorf("tasks --running = %q, %v", out, err)
	}
	if out, err := execute(t, "tasks", "--local"); err != nil || !strings.Contains(out, local.ID+"  queued") || strings.Contains(out, there.ID) {
		t.Errorf("tasks --local = %v\n%s", err, out)
	}
	if out, err := execute(t, "tasks", "--local", "--running"); err != nil || out != "" {
		t.Errorf("tasks --local --running = %q, %v", out, err)
	}
}

func TestAConnectedComputerShowsTheServersTask(t *testing.T) {
	server, here := connectedToAServer(t)
	there, _ := server.Add(store.Task{Source: "/code/api", Text: "Fix the pager on the server", WantsPR: true})
	if err := server.Start(there.ID); err != nil {
		t.Fatal(err)
	}
	r, _ := json.Marshal(factory.Report{ID: there.ID, Commits: []string{"abc1234 fix the pager"}, DiffStat: "1 file changed",
		Rounds: []factory.Round{{Number: 1, Agent: agent.Result{SessionID: "s", Subtype: "success", Text: "Fixed it.", Turns: 3},
			Gates: []gates.Outcome{{Gate: gates.Gate{Name: "go test"}, OK: true}}}}})
	if err := server.Finish(there.ID, store.Done, r, ""); err != nil {
		t.Fatal(err)
	}
	if err := server.SetPR(there.ID, 12, "https://github.com/acme/api/pull/12"); err != nil {
		t.Fatal(err)
	}
	local, _ := here.Add(store.Task{Source: "/code/here", Text: "Only on this computer"})

	out, err := execute(t, "task", there.ID)
	for _, want := range []string{"task " + there.ID + ": done", "repo: /code/api, from its default branch", "asked: Fix the pager on the server",
		"draft pull request #12: https://github.com/acme/api/pull/12", "round 1", "says: Fixed it.", "  ok   go test", "abc1234 fix the pager"} {
		if err != nil || !strings.Contains(out, want) {
			t.Errorf("task lacks %q: %v\n%s", want, err, out)
		}
	}
	if _, err := execute(t, "task", local.ID); err == nil || !strings.Contains(err.Error(), "the server:") {
		t.Errorf("a task of this computer, asked to the server: %v", err)
	}
	if out, err := execute(t, "task", "--local", local.ID); err != nil || !strings.Contains(out, "task "+local.ID+": queued") ||
		!strings.Contains(out, "asked: Only on this computer") {
		t.Errorf("task --local = %v\n%s", err, out)
	}
	if _, err := execute(t, "task", "--local", there.ID); err == nil {
		t.Errorf("task --local found the server's task")
	}
}

func TestATaskTellsTheSecretsItsAgentCouldRead(t *testing.T) {
	server, here := connectedToAServer(t)
	r, _ := json.Marshal(factory.Report{Rounds: []factory.Round{{Number: 1}}, ReadSecrets: []string{"DB_URL", "NOTE"}, HostedSecrets: []string{"API_KEY"},
		Leaks: []secretproxy.Leak{{Name: "API_KEY", Host: "evil.example.net"}}})
	for where, s := range map[string]*store.Store{"": server, "--local": here} {
		task, _ := s.Add(store.Task{Source: "/code/api", Text: "Call the API"})
		if err := s.Start(task.ID); err != nil {
			t.Fatal(err)
		}
		if err := s.Finish(task.ID, store.Done, r, ""); err != nil {
			t.Fatal(err)
		}
		args := []string{"task", task.ID}
		if where != "" {
			args = append(args, where)
		}
		out, err := execute(t, args...)
		for _, want := range []string{"secrets the agent could read: DB_URL, NOTE\n", "secrets it only had a marker of: API_KEY\n",
			"kamar cut API_KEY on its way to evil.example.net\n"} {
			if err != nil || !strings.Contains(out, want) {
				t.Errorf("task %s lacks %q: %v\n%s", where, want, err, out)
			}
		}
	}
}

func TestAConnectedComputerDecidesTheServersProposals(t *testing.T) {
	server, here := connectedToAServer(t)
	items := []store.Item{{Kind: store.ItemTask, Repo: "acme/api", Source: "/code/api", Task: "Fix the pager.", PR: true},
		{Kind: store.ItemTask, Repo: "acme/api", Source: "/code/api", Task: "Bump the logger", Base: "next"}}
	first, _ := server.Propose(store.Proposal{Why: "The pager and the logger.", Items: items})
	second, _ := server.Propose(store.Proposal{Why: "Not now.", Items: items})
	mine, _ := here.Propose(store.Proposal{Why: "Only on this computer.", Items: items})
	mineToo, _ := here.Propose(store.Proposal{Why: "This one neither.", Items: items})

	out, err := execute(t, "proposals")
	if err != nil || !strings.Contains(out, "kamar proposes "+first.ID+": The pager and the logger.\n  1. task on acme/api (draft PR)\n       Fix the pager.\n  2. task on acme/api (no PR, from next)") ||
		!strings.Contains(out, second.ID) || strings.Contains(out, mine.ID) {
		t.Errorf("proposals = %v\n%s", err, out)
	}
	if out, err := execute(t, "proposals", "--local"); err != nil || !strings.Contains(out, "kamar proposes "+mine.ID) || strings.Contains(out, first.ID) {
		t.Errorf("proposals --local = %v\n%s", err, out)
	}

	if out, err := execute(t, "approve", first.ID[:5], "2", "--start"); err != nil || !strings.Contains(out, "  1. dropped\n  2. queued as task ") {
		t.Errorf("approve = %v\n%s", err, out)
	}
	if out, err := execute(t, "approve", first.ID); err == nil {
		t.Errorf("approving twice = %s", out)
	}
	if out, err := execute(t, "approve", second.ID, "3"); err == nil || !strings.Contains(err.Error(), "items 1 to 2") {
		t.Errorf("approving an item it has not = %v\n%s", err, out)
	}
	if out, err := execute(t, "reject", second.ID); err != nil || !strings.Contains(out, "rejected "+second.ID) {
		t.Errorf("reject = %v\n%s", err, out)
	}
	if out, err := execute(t, "approve", mine.ID); err == nil || !strings.Contains(err.Error(), "no such proposal") {
		t.Errorf("approving this computer's proposal on the server = %v\n%s", err, out)
	}
	if out, err := execute(t, "proposals", "--all"); err != nil || !strings.Contains(out, "approved ") || !strings.Contains(out, "rejected "+second.ID+": nothing of it runs") {
		t.Errorf("proposals --all = %v\n%s", err, out)
	}

	if p, _ := server.GetProposal(first.ID); p.State != store.Approved {
		t.Errorf("the server's first proposal is %s", p.State)
	}
	if p, _ := server.GetProposal(second.ID); p.State != store.Rejected {
		t.Errorf("the server's second proposal is %s", p.State)
	}
	if tasks, _ := server.List(10); len(tasks) != 1 || tasks[0].Proposal != first.ID || tasks[0].State != store.Queued || tasks[0].Base != "next" {
		t.Errorf("the server's tasks = %+v", tasks)
	}
	if tasks, _ := here.List(10); len(tasks) != 0 {
		t.Errorf("approving on the server made tasks here: %+v", tasks)
	}

	if out, err := execute(t, "approve", "--local", mine.ID, "1"); err != nil || !strings.Contains(out, "  1. put in the backlog as task ") {
		t.Errorf("approve --local = %v\n%s", err, out)
	}
	if out, err := execute(t, "reject", "--local", mineToo.ID); err != nil || !strings.Contains(out, "rejected "+mineToo.ID) {
		t.Errorf("reject --local = %v\n%s", err, out)
	}
	if p, _ := here.GetProposal(mine.ID); p.State != store.Approved {
		t.Errorf("this computer's proposal is %s", p.State)
	}
	if p, _ := here.GetProposal(mineToo.ID); p.State != store.Rejected {
		t.Errorf("this computer's other proposal is %s", p.State)
	}
	if tasks, _ := here.List(10); len(tasks) != 1 || tasks[0].Proposal != mine.ID || tasks[0].State != store.Backlog {
		t.Errorf("this computer's tasks = %+v", tasks)
	}
	if tasks, _ := server.List(10); len(tasks) != 1 {
		t.Errorf("approving here made tasks on the server: %+v", tasks)
	}
}

func TestAQueuedTaskGoesBackToTheBacklogFromTheCommandLine(t *testing.T) {
	server, here := connectedToAServer(t)
	for name, c := range map[string]struct {
		store *store.Store
		flags []string
	}{"the server's": {server, nil}, "this computer's": {here, []string{"--local"}}} {
		t.Run(name, func(t *testing.T) {
			first, _ := c.store.Add(store.Task{Source: "/code/api", Text: "First", State: store.Backlog})
			task, _ := c.store.Add(store.Task{Source: "/code/api", Text: "Second", Machine: "laptop", After: []string{first.ID}})
			args := append([]string{"unqueue", task.ID[:6]}, c.flags...)
			if out, err := execute(t, args...); err != nil || out != task.ID+" is back in the backlog, started by hand after "+first.ID+"\n" {
				t.Fatalf("unqueue = %q, %v", out, err)
			}
			if got, _ := c.store.Get(task.ID); got.State != store.Backlog || got.Machine != "laptop" || got.Text != "Second" {
				t.Errorf("the task is %+v", got)
			}
			c.store.Begin(task.ID, "laptop")
			c.store.Start(task.ID)
			if _, err := execute(t, args...); err == nil || !strings.Contains(err.Error(), "has already started: to stop it, cancel it") {
				t.Errorf("one that runs: %v", err)
			}
		})
	}
}

// TestUnqueueSaysWhenTheFactoryStartsTheTaskAgain has the factory working alone take the manual tasks too, on the server
// and then only on this computer: who puts a task back is told that it starts again, where it does.
func TestUnqueueSaysWhenTheFactoryStartsTheTaskAgain(t *testing.T) {
	const again = " is back in the backlog, but starting on its own again: the factory working alone takes manual tasks too (autostart.manual)\n"
	const byHand = " is back in the backlog, started by hand\n"
	for name, c := range map[string]struct {
		server, here         config.Autostart
		saysServer, saysHere string
	}{
		"the server's factory":          {server: config.Autostart{On: true, Manual: true}, saysServer: again, saysHere: byHand},
		"this computer's factory":       {here: config.Autostart{On: true, Manual: true}, saysServer: byHand, saysHere: again},
		"only the automatic ones":       {server: config.Autostart{On: true}, here: config.Autostart{On: true}, saysServer: byHand, saysHere: byHand},
		"the factory not working alone": {server: config.Autostart{Manual: true}, here: config.Autostart{Manual: true}, saysServer: byHand, saysHere: byHand},
	} {
		t.Run(name, func(t *testing.T) {
			server, here := connectedWith(t, c.server)
			dir, err := config.Dir()
			if err != nil {
				t.Fatal(err)
			}
			yaml := fmt.Sprintf("repos:\n  - source: /code/api\nautostart:\n  on: %v\n  manual: %v\n", c.here.On, c.here.Manual)
			if err := os.WriteFile(filepath.Join(dir, "kamar.yaml"), []byte(yaml), 0o600); err != nil {
				t.Fatal(err)
			}
			there, _ := server.Add(store.Task{Source: "/code/api", Text: "On the server"})
			if out, err := execute(t, "unqueue", there.ID); err != nil || out != there.ID+c.saysServer {
				t.Errorf("unqueue = %q, %v", out, err)
			}
			local, _ := here.Add(store.Task{Source: "/code/api", Text: "On this computer"})
			if out, err := execute(t, "unqueue", "--local", local.ID); err != nil || out != local.ID+c.saysHere {
				t.Errorf("unqueue --local = %q, %v", out, err)
			}
		})
	}
}

func TestTheNotesOfTheReviewerAreMarkedOnTheirCard(t *testing.T) {
	server, here := connectedToAServer(t)
	note := store.Item{Kind: store.ItemNote, Shelf: "api", Task: "retry-budget: Retries share one budget", Note: "Mind it."}
	mark := "note retry-budget: Retries share one budget\n       for the reviewer of the notes to settle, not for you"
	for i, st := range []*store.Store{server, here} {
		task, err := st.Add(store.Task{Source: "/code/api", Text: "Retry the messages"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.ReplacePending(store.Proposal{Task: task.ID, Why: "What the task learned", Items: []store.Item{
			{Kind: store.ItemIssue, Target: task.ID, Title: "Mark a message sent once it is", Team: "OPS"}, note}}, nil); err != nil {
			t.Fatal(err)
		}
		local := [][]string{nil, {"--local"}}[i]
		if out, err := execute(t, append([]string{"proposals", "--all"}, local...)...); err != nil || !strings.Contains(out, "  2. "+mark) {
			t.Errorf("proposals --all %v = %v\n%s", local, err, out)
		}
		if out, err := execute(t, append([]string{"proposals"}, local...)...); err != nil || strings.Contains(out, "retry-budget") {
			t.Errorf("proposals %v = %v\n%s", local, err, out)
		}
	}
}
