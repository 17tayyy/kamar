package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
)

func TestAClaudeCodeSessionHandsWorkToKamarThroughItsServer(t *testing.T) {
	k := setup(t)
	if code, _ := k.do("POST", "/api/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); code != http.StatusUnauthorized {
		t.Errorf("an unpaired session reaches kamar's tools: %d", code)
	}
	k.pair()
	_, body := k.do("POST", "/api/mcp", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}`)
	if !strings.Contains(body, `"instructions"`) {
		t.Errorf("initialize = %s", body)
	}
	if code, _ := k.do("POST", "/api/mcp", `{"jsonrpc":"2.0","method":"notifications/initialized"}`); code != http.StatusAccepted {
		t.Errorf("a notification gets %d, not 202", code)
	}
	_, body = k.do("POST", "/api/mcp", `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{"protocolVersion":"2025-11-25"}}`)
	if !strings.Contains(body, `"add_task"`) || strings.Contains(body, `"propose"`) {
		t.Errorf("the user's own tools, not Strange's: %s", body)
	}
	_, body = k.do("POST", "/api/mcp", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"protocolVersion":"2025-11-25","name":"add_task","arguments":{"repo":"api","task":"Fix the flaky test","issue":"ENG-12"}}}`)
	if !strings.Contains(body, `\"state\":\"backlog\"`) {
		t.Fatalf("add_task = %s", body)
	}
	tasks, _ := k.s.Store.List(10)
	if len(tasks) != 1 || tasks[0].Issue != "ENG-12" || tasks[0].Source != "/code/api" {
		t.Errorf("the task kamar keeps: %+v", tasks)
	}
}

func TestTheServerKnowsTheClaudeCodeSessionThatQueuesATask(t *testing.T) {
	k := setup(t)
	k.pair()
	_, body := k.do("POST", "/api/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"add_task","arguments":{"repo":"api","task":"Fix it"}}}`,
		"Kamar-Session", "session-a")
	if !strings.Contains(body, `\"state\":\"backlog\"`) {
		t.Fatalf("add_task = %s", body)
	}
	tasks, _ := k.s.Store.List(10)
	if len(tasks) != 1 {
		t.Fatalf("tasks = %+v", tasks)
	}
	if got, _ := k.s.Store.Followers(tasks[0].ID); len(got) != 1 || got[0] != "session-a" {
		t.Errorf("the sessions that follow it = %v", got)
	}
	_, body = k.do("POST", "/api/mcp", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"following","arguments":{}}}`)
	if !strings.Contains(body, "not a Claude Code session") {
		t.Errorf("following without a session = %s", body)
	}
}

func TestOnlyTheToolsThatWriteTellTheAppsSomethingChanged(t *testing.T) {
	k := setup(t)
	k.pair()
	_, body := k.do("POST", "/api/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	var list struct {
		Result struct {
			Tools []struct {
				Name        string
				Annotations map[string]any
			}
		}
	}
	if err := json.Unmarshal([]byte(body), &list); err != nil {
		t.Fatal(err)
	}
	var reads []string
	for _, tool := range list.Result.Tools {
		if tool.Annotations["readOnlyHint"] == true {
			reads = append(reads, tool.Name)
		}
	}
	if !slices.Contains(reads, "status") || !slices.Contains(reads, "get_task") || slices.Contains(reads, "add_task") {
		t.Fatalf("the tools that only read = %v", reads)
	}
	events, stop := k.s.Hub.Subscribe()
	defer stop()
	changed := func(within time.Duration) int {
		n := 0
		for {
			select {
			case e := <-events:
				if e.Type == "changed" {
					n++
				}
			case <-time.After(within):
				return n
			}
		}
	}
	for _, name := range reads {
		k.do("POST", "/api/mcp", fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":%q,"arguments":{}}}`, name))
		if n := changed(20 * time.Millisecond); n != 0 {
			t.Errorf("%s only reads, and told the apps something changed %d times", name, n)
		}
	}
	k.do("POST", "/api/mcp", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"add_task","arguments":{"repo":"api","task":"Fix it"}}}`)
	if n := changed(500 * time.Millisecond); n != 1 {
		t.Errorf("add_task told the apps something changed %d times, not once", n)
	}
	k.do("POST", "/api/mcp", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"set_setting","arguments":{"key":"learn_notes","value":4}}}`)
	if n := changed(500 * time.Millisecond); n != 1 || k.s.Config.Get().LearnNotes != 4 {
		t.Errorf("set_setting told the apps something changed %d times, not once, and learn_notes is %d", n, k.s.Config.Get().LearnNotes)
	}
}

func TestAClaudeCodeSessionAddsAndSetsUpARepositoryAsSettingsDo(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	k := setup(t)
	k.pair()
	k.s.Tools.Reach, k.s.Tools.Detect = k.s.ReachRepo, k.s.DetectLater
	k.s.Detector = func(ctx context.Context, source, base string) (factory.RepoSetup, error) {
		return factory.RepoSetup{Setup: "uv sync", Gates: []factory.SetupGate{{Name: "py", Command: "uv run pytest -q", Why: "the CI runs it"}}}, nil
	}
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("Authorization") != "Bearer ghp_test":
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == "/user":
			w.Write([]byte(`{"login":"me"}`))
		case r.URL.Path == "/repos/acme-org/crm":
			w.Write([]byte(`{"permissions":{"push":true}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer gh.Close()
	tokenFile := filepath.Join(home, "github-token")
	os.WriteFile(tokenFile, []byte("ghp_test\n"), 0o600)
	k.s.Keys = map[string]Key{"github": {File: func() (string, error) { return tokenFile, nil },
		Who: func(context.Context, string) (string, error) { return "me", nil }}}
	k.s.GitHubAPI = gh.URL
	k.s.Config.Update(func(c *config.Config) error {
		c.Repos[0].AutoMerge, c.Repos[0].Setup = config.AutoMergeSafe, "make"
		return nil
	})
	events, stop := k.s.Hub.Subscribe()
	defer stop()
	changed := func() bool {
		for {
			select {
			case e := <-events:
				if e.Type == "changed" {
					return true
				}
			case <-time.After(500 * time.Millisecond):
				return false
			}
		}
	}

	// Errors: a folder that is not a checkout, a repository not on GitHub, one kamar's token does not reach.
	for in, want := range map[string]string{
		t.TempDir():                   "is not a git checkout",
		"https://gitlab.com/acme/api": "is not a GitHub repository",
		"secret/plans":                "does not let it work on secret/plans",
	} {
		if text, failed := k.mcpCall("add_repo", `{"repo":"`+in+`"}`); !failed || !strings.Contains(text, want) {
			t.Errorf("add_repo %s = %q, not %q", in, text, want)
		}
	}
	if text, failed := k.mcpCall("edit_repo", `{"repo":"acme/web","gates":["test= make test"]}`); !failed || !strings.Contains(text, "not one of kamar's repositories") {
		t.Errorf("edit_repo on a repository kamar does not have = %q", text)
	}
	if n := len(k.s.Config.Get().Repos); n != 1 {
		t.Fatalf("kamar has %d repositories after the errors", n)
	}

	// Adding one on GitHub puts it in its owner's project, has the agent propose for it, and tells the apps.
	if text, failed := k.mcpCall("add_repo", `{"repo":"https://github.com/acme-org/crm"}`); failed || !strings.Contains(text, `"project":"acme-org"`) {
		t.Fatalf("add_repo = %q", text)
	}
	if !changed() {
		t.Error("add_repo did not tell the apps")
	}
	crm := "https://github.com/acme-org/crm.git"
	waitFor(t, "the proposal", func() bool { sg, ok := k.s.suggestionOf(crm); return ok && sg.State == "ready" })
	text, _ := k.mcpCall("list_repos", `{}`)
	if !strings.Contains(text, `"source":"/code/api"`) || !strings.Contains(text, `"source":"`+crm+`"`) || !strings.Contains(text, `"setup":"uv sync"`) {
		t.Errorf("list_repos = %s", text)
	}
	_, settings := k.do("GET", "/api/settings", "")
	if !strings.Contains(settings, `"source":"`+crm+`"`) || !strings.Contains(settings, `"project":"acme-org"`) {
		t.Errorf("Settings do not show the repository added: %s", settings)
	}

	// Changing one field leaves the rest as they were.
	if text, failed := k.mcpCall("edit_repo", `{"repo":"/code/api","gates":["test= go test ./...","web[web/**]= cd web && pnpm check"]}`); failed {
		t.Fatalf("edit_repo = %q", text)
	}
	if !changed() {
		t.Error("edit_repo did not tell the apps")
	}
	api := k.s.Config.Get().Repos[0]
	if !slices.Equal(api.Gates, []string{"test= go test ./...", "web[web/**]= cd web && pnpm check"}) || api.Setup != "make" || api.AutoMerge != config.AutoMergeSafe {
		t.Errorf("after changing its gates: %+v", api)
	}
	_, settings = k.do("GET", "/api/settings", "")
	if !strings.Contains(settings, `"gates":["test= go test ./...","web[web/**]= cd web \u0026\u0026 pnpm check"]`) {
		t.Errorf("Settings do not show the gates set: %s", settings)
	}

	// Accepting the proposal sets its setup and gates.
	if text, failed := k.mcpCall("edit_repo", `{"repo":"acme-org/crm","proposal":"accept"}`); failed {
		t.Fatalf("accepting = %q", text)
	}
	got := k.s.Config.Get().Repos[1]
	if got.Setup != "uv sync" || !slices.Equal(got.Gates, []string{"py= uv run pytest -q"}) {
		t.Errorf("after accepting the proposal: %+v", got)
	}
	if sg, _ := k.s.suggestionOf(crm); sg.State != "applied" {
		t.Errorf("the proposal is %s", sg.State)
	}
}

func TestAddingACheckoutByMCPProposesForIt(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Tools.Reach, k.s.Tools.Detect = k.s.ReachRepo, k.s.DetectLater
	asked := make(chan string, 1)
	k.s.Detector = func(ctx context.Context, source, base string) (factory.RepoSetup, error) {
		asked <- source
		return factory.RepoSetup{}, nil
	}
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if text, failed := k.mcpCall("add_repo", `{"repo":"`+dir+`"}`); failed {
		t.Fatalf("add_repo = %q", text)
	}
	select {
	case got := <-asked:
		if got != dir {
			t.Errorf("the agent read %s", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a repository added by MCP got no proposal")
	}
}
