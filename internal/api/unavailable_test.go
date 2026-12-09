package api

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// Claude Code missing or signed out stops a task and a proposal alike, and both wait for the user in the inbox, with
// kamar's own words on how to fix it.
func TestWhatClaudeCodeCannotRunWaitsInTheInbox(t *testing.T) {
	k := setup(t)
	k.pair()
	ctx := context.Background()
	src := t.TempDir()
	for _, args := range [][]string{{"init", "--quiet", "--initial-branch=main"}, {"commit", "--quiet", "--allow-empty", "-m", "init"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = src
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	k.s.Config.Update(func(c *config.Config) error {
		c.Repos = append(c.Repos, config.Repo{Source: src})
		return nil
	})
	if n := k.s.waitingCount(ctx); n != 0 {
		t.Fatalf("%d wait before anything ran", n)
	}

	// The proposal for a repository, which Claude Code could not read signed out.
	k.s.Detector = func(context.Context, string, string) (factory.RepoSetup, error) {
		return factory.RepoSetup{}, fmt.Errorf("the agent did not finish: %w", agent.ErrSignedOut)
	}
	k.s.detect(ctx, config.Repo{Source: "/code/api"})
	code, body := k.do("GET", "/api/suggestions", "")
	if code != 200 || !strings.Contains(body, `"state":"failed"`) || !strings.Contains(body, `"blocked":true`) ||
		!strings.Contains(body, `"error":"Claude Code is not signed in: run claude and sign in with /login`) {
		t.Errorf("the proposals = %d %s", code, body)
	}
	if n := k.s.waitingCount(ctx); n != 1 {
		t.Errorf("%d wait, not the proposal Claude Code could not make", n)
	}
	call := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"protocolVersion":"2025-11-25","name":"list_repos","arguments":{"repo":"api"}}}`
	if _, body := k.do("POST", "/api/mcp", call); !strings.Contains(body, `\"blocked\":true`) || !strings.Contains(body, "Claude Code is not signed in") {
		t.Errorf("list_repos does not say the proposal is blocked: %s", body)
	}

	// A task, which Claude Code could not run as it is not installed.
	e := queue.Exec{Store: k.s.Store, Factory: factory.Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: filepath.Join(t.TempDir(), "claude")},
		Identity: repo.Identity{Name: "Ada", Email: "ada@example.com"}}}
	task, err := k.s.Store.Add(store.Task{Source: src, Text: "Add done.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if err := k.s.Store.Start(task.ID); err != nil {
		t.Fatal(err)
	}
	if r, err := e.Run(ctx, task, nil); err != nil || r.Done() {
		t.Fatalf("the task ran: done %v, %v", r.Done(), err)
	}
	if n := k.s.waitingCount(ctx); n != 2 {
		t.Errorf("%d wait, not the task and the proposal", n)
	}
	_, body = k.do("GET", "/api/tasks?state=needs_human", "")
	var tasks []struct {
		ID  string `json:"id"`
		Why string `json:"why"`
	}
	json.Unmarshal([]byte(body), &tasks)
	if len(tasks) != 1 || tasks[0].ID != task.ID || tasks[0].Why != agent.ErrNotInstalled.Error() {
		t.Errorf("the tasks that need the user: %s", body)
	}

	// The task can go on, for the user to have it start again once Claude Code is fixed, though its agent never ran.
	if _, body := k.do("GET", "/api/tasks/"+task.ID, ""); !strings.Contains(body, `"can_go_on":true`) {
		t.Errorf("the task cannot go on: %s", body)
	}
	if code, body := k.do("POST", "/api/tasks/"+task.ID+"/answer", `{"answer":"Claude Code is installed now"}`); code != 200 {
		t.Errorf("going on = %d %s", code, body)
	}
	if got, _ := k.s.Store.Get(task.ID); got.State != store.Queued {
		t.Errorf("the task went on to %s", got.State)
	}

	// Once the user dismisses the proposal it no longer waits; asked again, Claude Code reads the repository.
	if code, body := k.do("POST", "/api/settings/repos/suggestion", `{"source":"/code/api","action":"dismiss"}`); code != 200 {
		t.Errorf("dismissing = %d %s", code, body)
	}
	if n := k.s.waitingCount(ctx); n != 0 {
		t.Errorf("%d wait once the task went on and the proposal was dismissed", n)
	}
}

// A proposal Claude Code could not make is made again when kamar starts, as the user may have fixed it since.
func TestAProposalClaudeCodeCouldNotMakeIsMadeAgain(t *testing.T) {
	k := setup(t)
	asked := 0
	k.s.Detector = func(context.Context, string, string) (factory.RepoSetup, error) {
		asked++
		if asked == 1 {
			return factory.RepoSetup{}, agent.ErrNotInstalled
		}
		return factory.RepoSetup{Setup: "make"}, nil
	}
	k.s.detect(context.Background(), config.Repo{Source: "/code/api"})
	k.s.setSuggestion("/code/web", suggestion{State: "failed", Error: "the agent ended without a proposal"})
	k.s.Config.Update(func(c *config.Config) error {
		c.Repos = append(c.Repos, config.Repo{Source: "/code/web"})
		return nil
	})
	k.s.DetectMissing(context.Background())
	if sg, _ := k.s.suggestionOf("/code/api"); asked != 2 || sg.State != "ready" {
		t.Errorf("asked %d times; the proposal: %+v", asked, sg)
	}
}
