package factory

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/proc"
	"github.com/17tayyy/kamar/internal/reason"
)

// alwaysDenied is what no agent of a task may do, whatever kamar.yaml says, as Claude Code gets it: push, leave its
// branch, and what takes something out of the computer or leaves work for when nobody is there.
const alwaysDenied = "Bash(git push *),EnterWorktree,PublishPlugin,SavePlugin,ShareOnboardingGuide,RemoteTrigger,Agent(isolation:remote),PushNotification,CronCreate,ScheduleWakeup"

func TestATasksAgentWorksWithClaudeCodesDefaultToolsButPush(t *testing.T) {
	fk := newFake(t)
	f := fk.factory(t, false)
	r, err := f.Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
	if err != nil || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	args := argsOf(t, fk, "1")
	for flagName, want := range map[string]string{
		"--tools": "default", "--setting-sources": "user,project", "--disallowedTools": alwaysDenied,
		"--permission-mode": "default", "--permission-prompt-tool": "stdio",
	} {
		if got := flag(args, flagName); got != want {
			t.Errorf("%s = %q, want %q", flagName, got, want)
		}
	}
	allowed := strings.Split(flag(args, "--allowedTools"), ",")
	for _, tool := range []string{"Agent", "Task", "Skill", "WebSearch", "WebFetch", "ToolSearch", "Bash"} {
		if !slices.Contains(allowed, tool) {
			t.Errorf("--allowedTools lacks %s: %v", tool, allowed)
		}
	}
	// Edit and Write are allowed only in the run's folders; .claude/ but its skills stays closed, as Claude Code
	// asks for it and kamar answers yes only for the Writable folders.
	if slices.Contains(allowed, "Edit") || slices.Contains(allowed, "Write") || slices.Contains(allowed, "Read") {
		t.Errorf("a file tool is allowed bare: %v", allowed)
	}
	if !slices.Contains(args, "--strict-mcp-config") || slices.Contains(args, "--mcp-config") {
		t.Errorf("the agent gets MCP servers it was not given: %q", args)
	}
}

func TestTheHarnessOfATasksAgentsIsWhatKamarYamlSays(t *testing.T) {
	cfgDir := t.TempDir()
	servers := map[string]any{"mcpServers": map[string]any{
		"docs":  map[string]any{"type": "http", "url": "https://docs.example.com/mcp"},
		"inbox": map[string]any{"type": "stdio", "command": "inbox-mcp"},
	}}
	data, _ := json.Marshal(servers)
	if err := os.WriteFile(filepath.Join(cfgDir, ".claude.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", cfgDir)
	fk := newFake(t)
	keepsMCP(t, fk)
	f := fk.factory(t, false)
	off := false
	f.Agents = func() config.Agents {
		return config.Agents{Harness: config.Harness{Denied: []string{"WebFetch"}, UserSettings: &off,
			UserMCP: []string{"docs", "missing"}}}
	}
	r, err := f.Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
	if err != nil || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	args := argsOf(t, fk, "1")
	if got := flag(args, "--setting-sources"); got != "project" {
		t.Errorf("--setting-sources = %q with the user's settings off", got)
	}
	if got := flag(args, "--append-system-prompt"); got != "" {
		t.Errorf("without the user's settings, it is told of their rules: %q", got)
	}
	if got := flag(args, "--disallowedTools"); got != alwaysDenied+",WebFetch" {
		t.Errorf("--disallowedTools = %q", got)
	}
	if got := flag(args, "--allowedTools"); !strings.HasSuffix(got, workRules+",mcp__docs") {
		t.Errorf("--allowedTools = %q, want the chosen server's tools last", got)
	}
	var cfg struct {
		Servers map[string]json.RawMessage `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(fk.get(t, "mcp-1")), &cfg); err != nil {
		t.Fatal(err)
	}
	if _, ok := cfg.Servers["docs"]; !ok || len(cfg.Servers) != 1 {
		t.Errorf("the agent's MCP servers = %v, want only the one the user chose", cfg.Servers)
	}
	if !slices.Contains(args, "--strict-mcp-config") {
		t.Errorf("args lack --strict-mcp-config: %q", args)
	}
	// The one chosen that the computer does not have is said, not dropped in silence.
	if got := r.Rounds[0].Agent; !slices.Equal(got.MCP, []string{"docs"}) || !slices.Equal(got.MissingMCP, []string{"missing"}) {
		t.Errorf("the run says its MCP servers are %v and that it lacks %v", got.MCP, got.MissingMCP)
	}
}

// The tasks may run with another Claude account than the user's sessions, with a folder of its own: the user's MCP servers
// are still those of their sessions, and the run says whose settings, skills and plugins it loaded.
func TestATaskOfAnotherAccountHasTheUsersMCPServersAndSaysWhoseSettings(t *testing.T) {
	for _, c := range []struct {
		name          string
		linked, other bool
	}{{"with settings of its own", false, true}, {"with links to the user's", true, false}} {
		t.Run(c.name, func(t *testing.T) {
			own, tasks := t.TempDir(), t.TempDir()
			if err := os.Mkdir(filepath.Join(own, "skills"), 0o700); err != nil {
				t.Fatal(err)
			}
			for dir, servers := range map[string]string{own: `{"docs":{"command":"docs-mcp"}}`, tasks: `{"docs":{"command":"old-mcp"},"inbox":{"command":"inbox-mcp"}}`} {
				if err := os.WriteFile(filepath.Join(dir, ".claude.json"), []byte(`{"mcpServers":`+servers+`}`), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if c.linked {
				if err := os.Symlink(filepath.Join(own, "skills"), filepath.Join(tasks, "skills")); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("CLAUDE_CONFIG_DIR", own)
			t.Setenv("KAMAR_USER_CLAUDE_CONFIG_DIR", "")
			os.Unsetenv("KAMAR_USER_CLAUDE_CONFIG_DIR")
			if _, err := account.UseForTasks(tasks); err != nil {
				t.Fatal(err)
			}
			fk := newFake(t)
			keepsMCP(t, fk)
			f := fk.factory(t, false)
			f.Agents = func() config.Agents {
				return config.Agents{Harness: config.Harness{UserMCP: []string{"docs", "inbox"}}}
			}
			r, err := f.Run(t.Context(), Task{Source: source(t), Text: "Add work.txt"})
			if err != nil || !r.Done() {
				t.Fatalf("report = %+v, %v", r, err)
			}
			if got := fk.get(t, "mcp-1"); !strings.Contains(got, "docs-mcp") || !strings.Contains(got, "inbox-mcp") || strings.Contains(got, "old-mcp") {
				t.Errorf("the agent's MCP servers = %s, want the user's own first", got)
			}
			if got := r.Rounds[0].Agent; got.UserSettings != proc.Fold(tasks) || got.OtherSettings != c.other || got.MissingMCP != nil {
				t.Errorf("the run says it loaded the settings of %q, another's: %v, and lacks %v", got.UserSettings, got.OtherSettings, got.MissingMCP)
			}
		})
	}
}

// The tasks may move to another account while an agent works: its run still says whose settings it started with, and the
// next one those of the account it moved to.
func TestARunSaysTheSettingsItStartedWithThoughTheTasksMoveMeanwhile(t *testing.T) {
	own, other := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(own, "skills"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, first, second string }{
		{"from the user's folder to another", own, other}, {"from another to the user's", other, own}} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("CLAUDE_CONFIG_DIR", c.first)
			t.Setenv("KAMAR_USER_CLAUDE_CONFIG_DIR", own)
			fk := newFake(t)
			moved := false
			r, err := fk.factory(t, true).Run(t.Context(), Task{Source: source(t), Text: "Add work.txt",
				OnEvent: func(agent.Event) {
					if !moved {
						moved = true
						if _, err := account.UseForTasks(c.second); err != nil {
							t.Error(err)
						}
					}
				}})
			if err != nil || !r.Done() || !moved {
				t.Fatalf("report = %+v, %v; moved: %v", r, err, moved)
			}
			if got := r.Rounds[0].Agent; got.UserSettings != proc.Fold(c.first) || got.OtherSettings != (c.first != own) {
				t.Errorf("the agent's run says the settings of %q, another's: %v; it started with those of %s", got.UserSettings, got.OtherSettings, c.first)
			}
			if got := r.Rounds[0].Review.Agent; got.UserSettings != proc.Fold(c.second) || got.OtherSettings != (c.second != own) {
				t.Errorf("the reviewer's run says the settings of %q, another's: %v; it started with those of %s", got.UserSettings, got.OtherSettings, c.second)
			}
		})
	}
}

// The keys the user's MCP servers carry are in no log nor report, and ordinary words beside them stay.
func TestTheKeysOfTheUsersMCPServersAreHidden(t *testing.T) {
	cfgDir := t.TempDir()
	servers := `{"mcpServers":{"docs":{"type":"http","url":"https://docs.example.com/mcp","headers":{"Authorization":"Bearer tok-abc-123","Accept":"application/json"}},
		"inbox":{"command":"inbox-mcp","env":{"INBOX_PASS":"correcthorse","MODE":"production"}}}}`
	if err := os.WriteFile(filepath.Join(cfgDir, ".claude.json"), []byte(servers), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", cfgDir)
	fk := newFake(t)
	fk.set(t, "says-1", "I sent tok-abc-123 and correcthorse in production as application/json.")
	f := fk.factory(t, false)
	f.Agents = func() config.Agents {
		return config.Agents{Harness: config.Harness{UserMCP: []string{"docs", "inbox"}}}
	}
	r, err := f.Run(t.Context(), Task{Source: source(t), Text: "Add work.txt"})
	if err != nil || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	said := "I sent [secret docs.Authorization] and [secret inbox.INBOX_PASS] in production as application/json."
	report, _ := json.Marshal(r)
	logs := string(report)
	files, _ := filepath.Glob(filepath.Join(f.Data, "runs", r.ID, "*"))
	for _, file := range files {
		data, _ := os.ReadFile(file)
		logs += string(data)
	}
	if strings.Count(logs, said) < 2 || strings.Contains(logs, "tok-abc-123") || strings.Contains(logs, "correcthorse") {
		t.Errorf("the report and the logs of %v say:\n%s", files, logs)
	}
}

func TestAHarnessWithoutDenialsDeniesThePush(t *testing.T) {
	if got := (config.Harness{}).Denials(); !slices.Equal(got, strings.Split(alwaysDenied, ",")) {
		t.Errorf("the default denials = %v", got)
	}
	// A list without the push adds to it: the push stays denied whatever the list says.
	if got := (config.Harness{Denied: []string{"WebFetch"}}).Denials(); !slices.Equal(got, strings.Split(alwaysDenied+",WebFetch", ",")) {
		t.Errorf("the denials of a list without the push = %v", got)
	}
	if !(config.Harness{}).LoadsUserSettings() {
		t.Error("the user's settings are off by default")
	}
}

func TestTheTrialAndTheReviewerWorkWithTheHarnessOfTheTasksAgent(t *testing.T) {
	cfgDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(cfgDir, ".claude.json"), []byte(`{"mcpServers":{"docs":{"type":"stdio","command":"docs-mcp"},"inbox":{"type":"stdio","command":"inbox-mcp"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", cfgDir)
	fk := newFake(t)
	f := fk.factory(t, true)
	f.Agents = func() config.Agents {
		return config.Agents{Harness: config.Harness{Denied: []string{"WebFetch"}, UserMCP: []string{"docs"}}}
	}
	r, err := f.Run(context.Background(), Task{Source: source(t), Text: "Add work.txt", Verify: "Run the app",
		MCP: []config.MCPServer{{Name: "errors", Type: config.MCPStdio, Command: "errors-mcp"}}})
	if err != nil || len(r.Rounds) == 0 || !r.Rounds[0].Tried || r.Rounds[0].Review == nil {
		t.Fatalf("report = %+v, %v", r, err)
	}
	runs := map[string][]string{}
	for _, n := range []string{"1", "2", "3"} {
		args := argsOf(t, fk, n)
		switch {
		case slices.Contains(args, "--json-schema"):
			runs["reviewer"] = args
		case strings.Contains(fk.get(t, "prompt-"+n), "Now try it end to end"):
			runs["trial"] = args
		default:
			runs["task"] = args
		}
	}
	evidence := "Edit(/" + EvidenceDir(f.Data, r.ID, 1) + "/**)"
	for name, want := range map[string]struct{ denied, mode string }{
		"task":     {alwaysDenied + ",WebFetch", "default"},
		"trial":    {alwaysDenied + ",WebFetch", "default"},
		"reviewer": {alwaysDenied + ",WebFetch," + evidence, "default"},
	} {
		args := runs[name]
		if args == nil {
			t.Errorf("the %s did not run", name)
			continue
		}
		for flagName, v := range map[string]string{"--tools": "default", "--setting-sources": "user,project",
			"--disallowedTools": want.denied, "--permission-mode": want.mode} {
			if got := flag(args, flagName); got != v {
				t.Errorf("the %s: %s = %q, want %q", name, flagName, got, v)
			}
		}
		// The user's CLAUDE.md and skills come with their settings: what they say of the user's sessions is not for it.
		told := flag(args, "--append-system-prompt")
		for _, want := range []string{"not in a session of the user's", "how to talk to them", "what to end a reply with", "what is pending, notes or ideas", "None of that is for you"} {
			if !strings.Contains(told, want) {
				t.Errorf("the %s is not told %q of the user's own rules: %q", name, want, told)
			}
		}
		// A tool of a newer Claude Code's stays closed to it.
		if hook := flag(args, "--settings"); !strings.Contains(hook, "kamar denies this tool") {
			t.Errorf("the %s: nothing closes the tools kamar does not know: %s", name, hook)
		}
		allowed := flag(args, "--allowedTools")
		if !strings.HasSuffix(allowed, workRules+",mcp__errors,mcp__docs") {
			t.Errorf("the %s: --allowedTools = %q", name, allowed)
		}
		if !slices.Contains(args, "--strict-mcp-config") || flag(args, "--mcp-config") == "" || strings.Contains(allowed, "inbox") {
			t.Errorf("the %s: its MCP servers in %q", name, args)
		}
		// Its subagents may have worktrees of their own, in a folder beside its own where its file tools reach.
		subtrees := subtreesDir(r.Worktree.Dir)
		if name == "reviewer" {
			subtrees = subtreesDir(f.reviewCopyDir(r.ID, 1))
		}
		if hook := worktreeHook(t, flag(args, "--settings")); !strings.Contains(hook, shellQuote(subtrees+"/agent-XXXXXX")) {
			t.Errorf("the %s: its subagents' worktrees are made with %q, want them in %s", name, hook, subtrees)
		}
		if !slices.Contains(args, subtrees) || !strings.Contains(allowed, ",Edit(/"+subtrees+"/**)") || !strings.Contains(allowed, ",Read(/"+subtrees+"/**)") {
			t.Errorf("the %s: its subagents cannot work in %s: %q", name, subtrees, args)
		}
		if _, err := os.Stat(subtrees); err == nil {
			t.Errorf("the %s: %s stays with nothing in it", name, subtrees)
		}
	}
}

// A reviewer whose time runs out once it answered, as while a subagent it left never ends, has given its verdict.
func TestTheAnswerOfAReviewerStandsWhenItsTimeRunsOutAfterIt(t *testing.T) {
	const limit = 4 * time.Second
	reviewer := func(t *testing.T, limit time.Duration) (fake, func(context.Context, string) (Review, error)) {
		fk := newFake(t)
		f := fk.factory(t, false)
		f.Runner.Grace = 100 * time.Millisecond
		src := source(t)
		r, err := f.Run(t.Context(), Task{Source: src, Text: "Add work.txt"})
		if err != nil {
			t.Fatal(err)
		}
		f.Limits.Agent = limit
		return fk, func(ctx context.Context, verify string) (Review, error) {
			return f.review(ctx, Task{Source: src, Text: "Add work.txt", Verify: verify}, r.ID, r.Worktree, nil, "", "", nil, Round{Number: 1}, "", nil, Report{})
		}
	}

	fk, review := reviewer(t, limit)
	fk.set(t, "hangs-1", "")
	fk.set(t, "verdict-1", `{"summary":"It may not start.","findings":[],"try":true}`)
	fk.set(t, "hangs-2", "")
	fk.set(t, "verdict-2", `{"summary":"Tried it.","findings":[]}`)
	if v, err := review(t.Context(), "Run the app"); err != nil || !v.Approved() || v.Summary != "Tried it." {
		t.Errorf("one that asked for the turn: %+v, %v", v, err)
	}

	for _, c := range []struct {
		name, verdict string
		limit, task   time.Duration
		approved      bool
	}{
		{"it gave its verdict", "approve", limit, time.Minute, true},
		{"it gave none", "none", limit, time.Minute, false},
		{"it is the task that is stopped", "approve", time.Minute, limit, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			fk, review := reviewer(t, c.limit)
			fk.set(t, "hangs-1", "")
			fk.set(t, "verdict-1", c.verdict)
			ctx, cancel := context.WithTimeout(t.Context(), c.task)
			defer cancel()
			v, err := review(ctx, "")
			if approved := err == nil && v.Approved(); approved != c.approved {
				t.Errorf("the review = %+v, %v", v, err)
			}
			if !c.approved && !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("it ended with %v", err)
			}
		})
	}
}

// The reviewer of a report works as that of a change, to run what settles the report's claims: with the harness of the
// task's agent and in a copy that goes with it, but with no turn to try the application.
func TestTheReviewerOfAReportWorksInACopyWithTheHarnessOfTheTasksAgent(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", "echo left > left.txt")
	fk.set(t, "says-1", "All is well.")
	fk.set(t, "verdict-1", "scratch")
	f := fk.factory(t, true)
	f.Agents = func() config.Agents { return config.Agents{Harness: config.Harness{Denied: []string{"WebFetch"}}} }
	trialSlot <- struct{}{}
	defer func() { <-trialSlot }()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	r, err := f.Run(ctx, Task{Source: source(t), Text: "Review production.", Setup: "echo ready > .git-ready", Verify: "Run the app", ReportOnly: true})
	if err != nil || len(r.Rounds) != 1 || r.Rounds[0].Review == nil {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if v := r.Rounds[0].Review; v.Tampered || v.Invalid != "" {
		t.Errorf("review = %+v", v)
	}
	task, args := argsOf(t, fk, "1"), argsOf(t, fk, "2")
	for _, name := range []string{"--tools", "--setting-sources", "--permission-mode"} {
		if got, want := flag(args, name), flag(task, name); got != want || got == "" {
			t.Errorf("the reviewer: %s = %q, the task's agent: %q", name, got, want)
		}
	}
	if got, want := flag(args, "--disallowedTools"), alwaysDenied+",WebFetch,Edit(/"+r.Worktree.Dir+"/**)"; got != want {
		t.Errorf("the reviewer: --disallowedTools = %q, want %q", got, want)
	}
	dir := strings.TrimSpace(fk.get(t, "review-dir"))
	if dir == r.Worktree.Dir || !strings.Contains(fk.get(t, "review-ls"), ".git-ready") {
		t.Errorf("the reviewer worked in %s with:\n%s", dir, fk.get(t, "review-ls"))
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the reviewer's copy stays: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(r.Worktree.Dir, "left.txt")); err != nil || string(data) != "left\n" {
		t.Errorf("what the agent left = %q, %v", data, err)
	}
	if told := fk.get(t, "prompt-2"); !strings.Contains(told, "left.txt") || !strings.Contains(told, "only in its own worktree, "+r.Worktree.Dir) {
		t.Errorf("the reviewer was told:\n%s", told)
	}
}

// A reviewer that may try the change end to end reviews without this computer's turn to do it, and only one that asks for
// it waits: it goes on in its session, in the same copy and log, and the verdict it gives then is the one that counts.
func TestTheReviewerTriesTheChangeInItsTurn(t *testing.T) {
	fk := newFake(t)
	f := fk.factory(t, false)
	src := source(t)
	r, err := f.Run(t.Context(), Task{Source: src, Text: "Add work.txt"})
	if err != nil {
		t.Fatal(err)
	}
	var turns []int
	review := func(ctx context.Context, n int, verify string) (Review, error) {
		turns = nil
		onEvent := func(e agent.Event) {
			if e.Type == "result" {
				turns = append(turns, len(trialSlot))
			}
		}
		return f.review(ctx, Task{Source: src, Text: "Add work.txt", Verify: verify, OnEvent: onEvent}, r.ID, r.Worktree, nil, "", "", nil, Round{Number: n}, "", nil, Report{})
	}
	reviews := func() string {
		b, _ := os.ReadFile(filepath.Join(fk.state, "reviews"))
		return strings.TrimSpace(string(b))
	}
	const asks = `{"summary":"It may not start.","findings":[{"file":"work.txt","severity":"major","problem":"asked, not judged"}],"try":true}`

	trialSlot <- struct{}{}
	for n, verify := range []string{"", "Run the app"} {
		if v, err := review(t.Context(), n+1, verify); err != nil || !v.Approved() {
			t.Errorf("a reviewer that does not ask for the turn, with verify %q: %+v, %v", verify, v, err)
		}
	}
	fk.set(t, "verdict-3", asks)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if v, err := review(ctx, 3, "Run the app"); err == nil || reviews() != "3" {
		t.Errorf("the reviewer went on while another task tried its change: %+v, %v", v, err)
	}
	if _, err := os.Stat(f.reviewCopyDir(r.ID, 3)); !os.IsNotExist(err) {
		t.Errorf("the review that never had its turn left its copy: %v", err)
	}
	<-trialSlot

	fk.set(t, "verdict-4", asks)
	fk.set(t, "verdict-5", `{"summary":"Tried it.","findings":[]}`)
	v, err := review(t.Context(), 4, "Run the app")
	if err != nil || !v.Approved() || v.Summary != "Tried it." {
		t.Errorf("in its turn, the review = %+v, %v", v, err)
	}
	if !slices.Equal(turns, []int{0, 1}) {
		t.Errorf("the turn was taken at each answer: %v, want only at the last", turns)
	}
	if len(trialSlot) != 0 {
		t.Error("the review kept the turn once it ended")
	}
	if log, err := os.ReadFile(v.Log); err != nil || strings.Count(string(log), `"type":"result"`) != 2 {
		t.Errorf("its log lacks one of its two answers: %v\n%s", err, log)
	}

	// One that asks for the turn it already had has given no verdict, though it found nothing.
	fk.set(t, "verdict-6", asks)
	fk.set(t, "verdict-7", `{"summary":"It may not start.","findings":[],"try":true}`)
	if v, err := review(t.Context(), 5, "Run the app"); err != nil || v.Approved() || v.Invalid == "" {
		t.Errorf("a reviewer that asks for its turn twice: %+v, %v", v, err)
	}

	const says = "This repository says how: Run the app."
	without, with, first, second := fk.get(t, "prompt-3"), fk.get(t, "prompt-4"), fk.get(t, "prompt-6"), fk.get(t, "prompt-7")
	if strings.Contains(without, "This repository says how") || !strings.Contains(with, says) || !strings.Contains(with, "you do not have it yet") {
		t.Errorf("how to try the change is not told as it should be:\n%s\n---\n%s", without, with)
	}
	if !strings.Contains(first, "you do not have it yet") || !strings.HasPrefix(second, "It is your turn") || !strings.Contains(second, says) {
		t.Errorf("the reviewer that asked was told:\n%s\n---\n%s", first, second)
	}
	for _, p := range []string{without, with} {
		for _, want := range []string{"stop everything you started before you finish, containers included", "Do not stop or touch anything you did not start"} {
			if !strings.Contains(p, want) {
				t.Errorf("the reviewer's prompt lacks %q", want)
			}
		}
	}
	for n, try := range map[string]bool{"3": false, "4": true, "6": true, "7": true} {
		if schema := flag(argsOf(t, fk, n), "--json-schema"); !json.Valid([]byte(schema)) || strings.Contains(schema, `"try"`) != try {
			t.Errorf("run %s: --json-schema = %s", n, schema)
		}
	}
	// Going on, all but the session is as before, the copy it works in too, for Claude Code to reuse its prompt cache.
	asked, went := argsOf(t, fk, "6"), argsOf(t, fk, "7")
	i := slices.Index(went, "--resume")
	if i < 0 || went[i+1] != "rev-6" || !slices.Equal(slices.Delete(slices.Clone(went), i, i+2), asked) {
		t.Errorf("it went on with:\n%q\nafter:\n%q", went, asked)
	}
}

// A review its reviewer did not finish is empty, and blocks nothing: it says it has no verdict, not that it approved.
func TestAReviewWithNoVerdictSaysWhy(t *testing.T) {
	for want, v := range map[string]Review{
		"the reviewer did not finish": {},
		"it ended without one":        {Invalid: "it ended without one"},
		reason.ReviewerChanged.Text(): {Tampered: true, Summary: "Fine."},
	} {
		if got := v.Problem(); got != want {
			t.Errorf("the problem of %+v = %q, want %q", v, got, want)
		}
	}
	for _, v := range []Review{{Summary: "Fine."}, {Findings: []Finding{{File: "a.go", Severity: "major", Problem: "a nil map"}}}} {
		if got := v.Problem(); got != "" {
			t.Errorf("the problem of %+v = %q, with a verdict", v, got)
		}
	}
}
