package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// skillsTree is a worktree with a skill, Claude Code's settings and a link out of .claude/skills, and a folder out
// of it.
func skillsTree(t *testing.T) (dir, outside string) {
	t.Helper()
	dir, outside = t.TempDir(), t.TempDir()
	for _, d := range []string{".claude/skills/verify/bin", ".claude/hooks", ".claude/agents", ".claude/commands"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{".claude/skills/verify/SKILL.md", ".claude/settings.json", filepath.Join(outside, "x")} {
		if !filepath.IsAbs(f) {
			f = filepath.Join(dir, f)
		}
		if err := os.WriteFile(f, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for link, to := range map[string]string{
		".claude/skills/out":       outside,
		".claude/skills/hooks":     filepath.Join(dir, ".claude/hooks"),
		".claude/skills/settings":  filepath.Join(dir, ".claude/settings.json"),
		".claude/skills/dangling":  filepath.Join(outside, "nothing"),
		".claude/skills/verify/up": filepath.Join(dir, ".claude"),
	} {
		if err := os.Symlink(to, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	return dir, outside
}

func canUse(id, tool string, input any) string {
	line, _ := json.Marshal(map[string]any{"type": "control_request", "request_id": id,
		"request": map[string]any{"subtype": "can_use_tool", "tool_name": tool, "input": input}})
	return string(line)
}

func behavior(t *testing.T, reply []byte) string {
	t.Helper()
	var r struct {
		Type     string `json:"type"`
		Response struct {
			Subtype  string `json:"subtype"`
			ID       string `json:"request_id"`
			Response struct {
				Behavior string          `json:"behavior"`
				Input    json.RawMessage `json:"updatedInput"`
			} `json:"response"`
		} `json:"response"`
	}
	if err := json.Unmarshal(reply, &r); err != nil || r.Type != "control_response" {
		t.Fatalf("the reply %s is no control response: %v", reply, err)
	}
	if r.Response.Subtype == "error" {
		return "error"
	}
	return r.Response.Response.Behavior
}

func TestOnlyEditAndWriteInsideTheWritableFoldersAreAllowed(t *testing.T) {
	dir, outside := skillsTree(t)
	s := Spec{Dir: dir, Writable: []string{".claude/skills"}}
	in := func(p string) string { return filepath.Join(dir, p) }
	for _, c := range []struct {
		name, tool string
		input      any
		want       string
	}{
		{"Edit of a skill", "Edit", map[string]any{"file_path": in(".claude/skills/verify/SKILL.md"), "old_string": "x", "new_string": "y"}, "allow"},
		{"Write of a skill's script", "Write", map[string]any{"file_path": in(".claude/skills/verify/bin/run"), "content": "y"}, "allow"},
		{"Write of a new skill", "Write", map[string]any{"file_path": in(".claude/skills/new/deep/SKILL.md"), "content": "y"}, "allow"},
		{"Edit of the settings", "Edit", map[string]any{"file_path": in(".claude/settings.json"), "old_string": "x", "new_string": "y"}, "deny"},
		{"Write of the settings", "Write", map[string]any{"file_path": in(".claude/settings.json"), "content": "{}"}, "deny"},
		{"Write of the local settings", "Write", map[string]any{"file_path": in(".claude/settings.local.json"), "content": "{}"}, "deny"},
		{"Write of a hook", "Write", map[string]any{"file_path": in(".claude/hooks/pre.sh"), "content": "y"}, "deny"},
		{"Write of an agent", "Write", map[string]any{"file_path": in(".claude/agents/a.md"), "content": "y"}, "deny"},
		{"Write of a command", "Write", map[string]any{"file_path": in(".claude/commands/c.md"), "content": "y"}, "deny"},
		{"Write of .claude/skills itself", "Write", map[string]any{"file_path": in(".claude/skills"), "content": "y"}, "deny"},
		{"Write next to the skills", "Write", map[string]any{"file_path": in(".claude/skillsx/a.md"), "content": "y"}, "deny"},
		{"Write out with ..", "Write", map[string]any{"file_path": in(".claude/skills/../settings.json"), "content": "{}"}, "deny"},
		{"Write out of the worktree with ..", "Write", map[string]any{"file_path": in(".claude/skills/../../../x"), "content": "y"}, "deny"},
		{"Write out of the worktree", "Write", map[string]any{"file_path": filepath.Join(outside, "x"), "content": "y"}, "deny"},
		{"Write through a link out of the worktree", "Write", map[string]any{"file_path": in(".claude/skills/out/x"), "content": "y"}, "deny"},
		{"Write through a link to the hooks", "Write", map[string]any{"file_path": in(".claude/skills/hooks/pre.sh"), "content": "y"}, "deny"},
		{"Edit through a link to the settings", "Edit", map[string]any{"file_path": in(".claude/skills/settings"), "old_string": "x", "new_string": "y"}, "deny"},
		{"Write through a dangling link", "Write", map[string]any{"file_path": in(".claude/skills/dangling"), "content": "y"}, "deny"},
		{"Write through a link up to .claude", "Write", map[string]any{"file_path": in(".claude/skills/verify/up/settings.json"), "content": "{}"}, "deny"},
		{"a relative path", "Write", map[string]any{"file_path": ".claude/skills/verify/SKILL.md", "content": "y"}, "deny"},
		{"Bash in the skills", "Bash", map[string]any{"command": "sed -i s/x/y/ " + in(".claude/skills/verify/SKILL.md")}, "deny"},
		{"Bash on the settings", "Bash", map[string]any{"command": "echo {} > .claude/settings.json"}, "deny"},
		{"git push", "Bash", map[string]any{"command": "git push origin HEAD"}, "deny"},
		{"another tool on a skill", "NotebookEdit", map[string]any{"notebook_path": in(".claude/skills/verify/SKILL.md"), "new_source": "y"}, "deny"},
		{"a tool without a name", "", map[string]any{"file_path": in(".claude/skills/verify/SKILL.md"), "content": "y"}, "deny"},
		{"no path", "Write", map[string]any{"content": "y"}, "deny"},
		{"a path that is no string", "Write", map[string]any{"file_path": 7, "content": "y"}, "deny"},
		{"an input that is no object", "Write", "write it", "deny"},
		{"no input", "Write", nil, "deny"},
	} {
		if got := behavior(t, s.answer([]byte(canUse("r-1", c.tool, c.input)))); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	if got := behavior(t, s.answer([]byte(`{"type":"control_request","request_id":"r-2","request":"can_use_tool"}`))); got != "deny" {
		t.Errorf("a request kamar cannot read: %s, want deny", got)
	}
	if got := behavior(t, s.answer([]byte(`{"type":"control_request","request_id":"r-3","request":{"subtype":"can_use_tool","tool_name":["Write"],"input":{}}}`))); got != "deny" {
		t.Errorf("a tool name that is no string: %s, want deny", got)
	}
	if got := behavior(t, s.answer([]byte(`{"type":"control_request","request_id":"r-4","request":{"subtype":"mcp_message"}}`))); got != "error" {
		t.Errorf("a request that is not for a permission: %s, want error", got)
	}
	for _, line := range []string{`{"type":"control_request","request":{"subtype":"can_use_tool"}}`, `not json`, canUse("", "Write", nil)} {
		if got := s.answer([]byte(line)); got != nil {
			t.Errorf("a request without an id to reply to got %s", got)
		}
	}
	for _, w := range [][]string{nil, {"."}, {".."}, {"../" + filepath.Base(outside)}, {outside}} {
		s := Spec{Dir: dir, Writable: w}
		if got := behavior(t, s.answer([]byte(canUse("r-5", "Write", map[string]any{"file_path": filepath.Join(outside, "x"), "content": "y"})))); got != "deny" {
			t.Errorf("with writable %q, a write out of the worktree: %s", w, got)
		}
	}
}

// askedBy is canUse with what else Claude Code says of why it asks.
func askedBy(why map[string]any, tool string, input any) string {
	req := map[string]any{"subtype": "can_use_tool", "tool_name": tool, "input": input}
	for k, v := range why {
		req[k] = v
	}
	line, _ := json.Marshal(map[string]any{"type": "control_request", "request_id": "r-2", "request": req})
	return string(line)
}

// TestAllowRestOpensOnlyTheToolsKamarKnows has a run with AllowRest use the tools kamar knows to stay in the run, while
// one it has never heard of, those that take something out, the denied ones, those the rules settle, those of MCP servers
// and any file out of the worktree or in its hidden folders stay closed.
func TestAllowRestOpensOnlyTheToolsKamarKnows(t *testing.T) {
	dir, outside := skillsTree(t)
	s := Spec{Dir: dir, Writable: []string{".claude/skills"}, AllowRest: true, Denied: []string{"Bash(git push *)", "CronDelete"}}
	in := func(p string) string { return filepath.Join(dir, p) }
	for _, c := range []struct {
		name, tool string
		input      any
		want       string
	}{
		{"a tool kamar does not know", "BrandNewTool", map[string]any{"what": "x"}, "deny"},
		{"a workflow", "Workflow", map[string]any{"script": "x"}, "allow"},
		{"a file of the worktree", "LSP", map[string]any{"filePath": in("a/b.go")}, "allow"},
		{"the worktree", "LSP", map[string]any{"filePath": dir}, "allow"},
		{"what an MCP server given to the run has", "ReadMcpResourceDirTool", map[string]any{"server": "docs", "uri": "docs://guides/"}, "allow"},
		{"publishing a plugin", "PublishPlugin", map[string]any{"name": "x"}, "deny"},
		{"saving a plugin", "SavePlugin", map[string]any{"name": "x"}, "deny"},
		{"a remote agent", "RemoteTrigger", map[string]any{"action": "run"}, "deny"},
		{"work for later", "CronCreate", map[string]any{"cron": "* * * * *"}, "deny"},
		{"a wake-up", "ScheduleWakeup", map[string]any{"delaySeconds": 60}, "deny"},
		{"a page a rule asks for", "WebFetch", map[string]any{"url": "https://example.com"}, "deny"},
		{"a skill a rule asks for", "Skill", map[string]any{"skill": "x"}, "deny"},
		{"a subagent a rule asks for", "Agent", map[string]any{"prompt": "x"}, "deny"},
		{"a notebook", "NotebookEdit", map[string]any{"notebook_path": in("study.ipynb"), "new_source": "y"}, "allow"},
		{"Write of a skill", "Write", map[string]any{"file_path": in(".claude/skills/new/SKILL.md"), "content": "y"}, "allow"},
		{"a denied tool", "CronDelete", map[string]any{"id": "x"}, "deny"},
		{"a notification", "PushNotification", map[string]any{"message": "x"}, "deny"},
		{"a question to the user", "AskUserQuestion", map[string]any{"questions": []any{}}, "deny"},
		{"a host the sandbox does not allow", "SandboxNetworkAccess", map[string]any{"host": "example.com"}, "deny"},
		{"an MCP server not given", "mcp__inbox__send", map[string]any{}, "deny"},
		{"a notebook out of the worktree", "NotebookEdit", map[string]any{"notebook_path": filepath.Join(outside, "x.ipynb")}, "deny"},
		{"a notebook in .claude", "NotebookEdit", map[string]any{"notebook_path": in(".claude/x.ipynb")}, "deny"},
		{"a notebook in .git", "NotebookEdit", map[string]any{"notebook_path": in(".git/x.ipynb")}, "deny"},
		{"a notebook through a link out", "NotebookEdit", map[string]any{"notebook_path": in(".claude/skills/out/x.ipynb")}, "deny"},
		{"a relative path", "LSP", map[string]any{"filePath": "a/b.go"}, "deny"},
		{"a path that is no string", "LSP", map[string]any{"filePath": 7}, "deny"},
		{"Write of the settings", "Write", map[string]any{"file_path": in(".claude/settings.json"), "content": "{}"}, "deny"},
		{"Read out of the worktree", "Read", map[string]any{"file_path": filepath.Join(outside, "x")}, "deny"},
		{"Bash on the settings", "Bash", map[string]any{"command": "echo {} > .claude/settings.json"}, "deny"},
		{"a tool without a name", "", map[string]any{}, "deny"},
		{"an input that is no object", "Workflow", "x", "deny"},
	} {
		if got := behavior(t, s.answer([]byte(canUse("r-1", c.tool, c.input)))); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	// A rule that wants a person's answer closes what would be open: nobody is there to give it. Claude Code 2.1.354 says
	// so in one of two ways, and asks for a skill by itself with a reason of its own.
	for tool, input := range map[string]map[string]any{"NotebookEdit": {"notebook_path": in("study.ipynb"), "new_source": "y"},
		"Workflow": {"script": "x"}, "Write": {"file_path": in(".claude/skills/new/SKILL.md"), "content": "y"}} {
		for _, c := range []struct {
			why  map[string]any
			want string
		}{
			{map[string]any{"matched_ask_rule": map[string]any{"source": "userSettings", "tool_name": tool}}, "deny"},
			{map[string]any{"decision_reason_type": "rule", "decision_reason_rule_source": "projectSettings"}, "deny"},
			{map[string]any{"decision_reason_type": "safetyCheck", "decision_reason": "you haven't granted it yet"}, "allow"},
		} {
			if got := behavior(t, s.answer([]byte(askedBy(c.why, tool, input)))); got != c.want {
				t.Errorf("%s, asked for by %v: %s, want %s", tool, c.why, got, c.want)
			}
		}
	}
	if a := (Spec{AllowRest: true}).args(); !slices.Contains(a, "--permission-prompt-tool") {
		t.Errorf("a run with AllowRest does not ask kamar: %q", a)
	}
}

// Claude Code does not ask for every tool that takes something out: the hook closes those kamar does not know, beside the
// hooks the run had, and leaves those of MCP servers to the rules.
func TestOnlyTheToolsKamarKnowsRun(t *testing.T) {
	settings, err := OnlyKnownTools(`{"autoMemoryEnabled":false,"disableAllHooks":true,"hooks":{"PreToolUse":[{"matcher":"Edit","hooks":[]}],"PostToolUse":[]}}`)
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Memory *bool `json:"autoMemoryEnabled"`
		Off    *bool `json:"disableAllHooks"`
		Hooks  map[string][]struct {
			Matcher string
			Hooks   []struct{ Type, Command string }
		}
	}
	if err := json.Unmarshal([]byte(settings), &s); err != nil {
		t.Fatal(err)
	}
	pre := s.Hooks["PreToolUse"]
	if _, post := s.Hooks["PostToolUse"]; s.Memory == nil || !post || len(pre) != 2 || pre[0].Matcher != "Edit" || len(pre[1].Hooks) != 1 {
		t.Fatalf("the settings are now %s", settings)
	}
	// Said here, it goes before what the user's settings or the repository's say.
	if s.Off == nil || *s.Off {
		t.Errorf("the run's hooks can be turned off: %s", settings)
	}
	// The matcher is a JavaScript expression that takes any name but these.
	names, ok := strings.CutPrefix(pre[1].Matcher, "^(?!(?:")
	names, closed := strings.CutSuffix(names, ")$|mcp__)")
	known := strings.Split(names, "|")
	if !ok || !closed {
		t.Fatalf("the matcher is %q", pre[1].Matcher)
	}
	for _, tool := range []string{"Bash", "Read", "Edit", "Write", "Agent", "Skill", "WebFetch", "ToolSearch", "NotebookEdit", "StructuredOutput", "SubagentHandback", "ReadMcpResourceDirTool"} {
		if !slices.Contains(known, tool) {
			t.Errorf("%s is closed", tool)
		}
	}
	for _, tool := range []string{"BrandNewTool", "PublishPlugin", "SavePlugin", "RemoteTrigger", "PushNotification", "CronCreate", "ScheduleWakeup"} {
		if slices.Contains(known, tool) {
			t.Errorf("%s is open", tool)
		}
	}
	// Claude Code denies the use when the hook ends with 2, and tells the agent what it printed as its error.
	out, err := exec.Command("sh", "-c", pre[1].Hooks[0].Command).CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 || !strings.Contains(string(out), "kamar denies this tool") {
		t.Errorf("the hook ended with %v and said %q", err, out)
	}
}

// A subagent's worktree, in Worktrees, is as open to it as Dir is to the agent, and no more.
func TestASubagentWorksInItsOwnWorktreeAsTheAgentInIts(t *testing.T) {
	dir, outside := skillsTree(t)
	trees := t.TempDir()
	own := filepath.Join(trees, "agent-1")
	if err := os.MkdirAll(filepath.Join(own, ".claude", "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := Spec{Dir: dir, Worktrees: trees, Tools: []string{DefaultTools}, Allowed: []string{"Read", "Edit"}, Writable: []string{".claude/skills"}, AllowRest: true}
	for _, c := range []struct{ tool, field, path, want string }{
		{"NotebookEdit", "notebook_path", filepath.Join(own, "study.ipynb"), "allow"},
		{"Write", "file_path", filepath.Join(own, ".claude/skills/new/SKILL.md"), "allow"},
		{"Write", "file_path", filepath.Join(dir, ".claude/skills/new/SKILL.md"), "allow"},
		{"Write", "file_path", filepath.Join(own, ".claude/settings.json"), "deny"},
		{"NotebookEdit", "notebook_path", filepath.Join(own, ".git/x.ipynb"), "deny"},
		{"NotebookEdit", "notebook_path", filepath.Join(trees, "x.ipynb"), "deny"},
		{"Write", "file_path", filepath.Join(trees, ".claude/skills/new/SKILL.md"), "deny"},
		{"NotebookEdit", "notebook_path", filepath.Join(outside, "x.ipynb"), "deny"},
	} {
		if got := behavior(t, s.answer([]byte(canUse("r-1", c.tool, map[string]any{c.field: c.path})))); got != c.want {
			t.Errorf("%s of %s: %s, want %s", c.tool, c.path, got, c.want)
		}
	}
	for _, rule := range []string{"Read(/" + filepath.ToSlash(trees) + "/**)", "Edit(/" + filepath.ToSlash(trees) + "/**)"} {
		if !slices.Contains(s.allowed(), rule) {
			t.Errorf("%s is not allowed: %v", rule, s.allowed())
		}
	}
	if a := s.args(); !slices.Contains(a, trees) {
		t.Errorf("the run is not given its subagents' folder: %q", a)
	}
}

func TestAnAllowedUseKeepsItsInput(t *testing.T) {
	dir, _ := skillsTree(t)
	input := map[string]any{"file_path": filepath.Join(dir, ".claude/skills/verify/SKILL.md"), "old_string": "x", "new_string": "y"}
	reply := Spec{Dir: dir, Writable: []string{".claude/skills"}}.answer([]byte(canUse("r-1", "Edit", input)))
	want, _ := json.Marshal(input)
	if !strings.Contains(string(reply), `"updatedInput":`+string(want)) || !strings.Contains(string(reply), `"request_id":"r-1"`) {
		t.Errorf("reply: %s", reply)
	}
}

func TestWritableFoldersHaveKamarAnswerEachPermission(t *testing.T) {
	dir, _ := skillsTree(t)
	bin, state := fakeClaude(t, "")
	script := `#!/bin/sh
for a in "$@"; do printf '%s\n' "$a"; done > "` + state + `/args"
read -r prompt
printf '%s\n' "$prompt" > "` + state + `/stdin"
echo '` + canUse("r-1", "Edit", map[string]any{"file_path": filepath.Join(dir, ".claude/skills/verify/SKILL.md"), "old_string": "x", "new_string": "y"}) + `'
read -r one
echo '` + canUse("r-2", "Edit", map[string]any{"file_path": filepath.Join(dir, ".claude/settings.json"), "old_string": "x", "new_string": "y"}) + `'
read -r two
printf '%s\n%s\n' "$one" "$two" > "` + state + `/answers"
echo '{"type":"result","subtype":"success","is_error":false,"result":"ok","session_id":"s-1","num_turns":1}'
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	var log strings.Builder
	res, err := Runner{Binary: bin}.Run(context.Background(), Spec{Dir: dir, Prompt: "Fix the skill.", Tools: []string{"Edit"},
		Allowed: []string{"Edit"}, Writable: []string{".claude/skills"}, Log: &log})
	if err != nil || res.Text != "ok" {
		t.Fatalf("Run = %+v, %v", res, err)
	}
	args := read(t, filepath.Join(state, "args"))
	for _, want := range []string{"--permission-mode\ndefault\n", "--permission-prompt-tool\nstdio\n", "--input-format\nstream-json\n"} {
		if !strings.Contains(args, want) {
			t.Errorf("args lack %q:\n%s", want, args)
		}
	}
	if in := read(t, filepath.Join(state, "stdin")); !strings.Contains(in, `"text":"Fix the skill."`) {
		t.Errorf("the agent read:\n%s", in)
	}
	answers := strings.Split(strings.TrimSpace(read(t, filepath.Join(state, "answers"))), "\n")
	if len(answers) != 2 || behavior(t, []byte(answers[0])) != "allow" || behavior(t, []byte(answers[1])) != "deny" {
		t.Errorf("answers:\n%s", strings.Join(answers, "\n"))
	}
	if strings.Count(log.String(), `"type":"control_response"`) != 2 {
		t.Errorf("the log lacks kamar's answers:\n%s", log.String())
	}
}

func TestWithoutWritableFoldersNothingIsAsked(t *testing.T) {
	for _, s := range []Spec{{Tools: []string{"Read"}}, {Tools: []string{"Read"}, Inbox: func() []string { return nil }},
		{Bypass: true, Writable: []string{".claude/skills"}}} {
		a := strings.Join(s.args(), "\n")
		if strings.Contains(a, "--permission-prompt-tool") || strings.Contains(a, "--permission-mode\ndefault") {
			t.Errorf("args:\n%s", a)
		}
	}
}

// TestTheFileToolsReachOnlyTheRunsFolders has the file tools allowed bare become rules on the run's folders, Dir and
// Dirs, so that no agent reads or writes a file of the user's outside them, such as a key in the home or another
// task's log; the other tools stay as they were given.
func TestTheFileToolsReachOnlyTheRunsFolders(t *testing.T) {
	noDependencyCaches(t)
	work, evidence := t.TempDir(), t.TempDir()
	args := Spec{Dir: work, Tools: []string{"Read", "Edit", "Write", "Bash", "Grep", "Glob"},
		Allowed: []string{"Read", "Edit", "Write", "Bash", "Grep", "Glob", "mcp__errors"}, Dirs: []string{evidence, work}}.args()
	i := slices.Index(args, "--allowedTools")
	if i < 0 {
		t.Fatalf("no --allowedTools in %q", args)
	}
	want := []string{"Read(/" + work + "/**)", "Read(/" + evidence + "/**)", "Edit(/" + work + "/**)", "Edit(/" + evidence + "/**)", "Bash", "mcp__errors"}
	if got := strings.Split(args[i+1], ","); !slices.Equal(got, want) {
		t.Errorf("--allowedTools = %q, want %q", got, want)
	}
	if j := slices.Index(args, "--tools"); args[j+1] != "Read,Edit,Write,Bash,Grep,Glob" {
		t.Errorf("--tools = %q: the agent still has every tool, only where they reach changes", args[j+1])
	}

	// A folder given relative to where kamar runs is named by its absolute path.
	wd, _ := os.Getwd()
	args = Spec{Dir: "work", Tools: []string{"Read"}, Allowed: []string{"Read"}}.args()
	if got := args[slices.Index(args, "--allowedTools")+1]; got != "Read(/"+filepath.Join(wd, "work")+"/**)" {
		t.Errorf("--allowedTools of a relative folder = %q", got)
	}

	// Bash limited to some commands, as the readers have it, stays as it is.
	args = Spec{Dir: work, Tools: []string{"Read", "Bash"}, Allowed: []string{"Read", "Bash(git diff *)"}}.args()
	if got := args[slices.Index(args, "--allowedTools")+1]; got != "Read(/"+work+"/**),Bash(git diff *)" {
		t.Errorf("--allowedTools of a reader = %q", got)
	}
}

// TestReadIsDeniedInTheHomeAndKamarsDataButForTheRunsFolders has a run whose tools read files denied Read of every
// entry of the user's home and of kamar's data folder that is not one of the run's folders nor holds one, down to
// them: the keys in the home and the other tasks' worktrees, logs and evidence, with the run's own left alone.
func TestReadIsDeniedInTheHomeAndKamarsDataButForTheRunsFolders(t *testing.T) {
	home := t.TempDir()
	data := filepath.Join(home, ".local", "share", "kamar")
	t.Setenv("HOME", home)
	t.Setenv("GOMODCACHE", filepath.Join(t.TempDir(), "none"))
	t.Setenv("KAMAR_DATA", "")
	t.Setenv("XDG_DATA_HOME", "")
	work, evidence := filepath.Join(data, "worktrees", "t1"), filepath.Join(data, "evidence", "t1", "1")
	for _, d := range []string{work, evidence, filepath.Join(data, "worktrees", "t2"), filepath.Join(data, "evidence", "t2", "1"),
		filepath.Join(data, "evidence", "t1", "2"), filepath.Join(data, "runs", "t2"), filepath.Join(home, ".ssh"), filepath.Join(home, ".local", "bin")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{filepath.Join(home, ".netrc"), filepath.Join(data, "kamar.db")} {
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// The run's own rules go on the command line, and those of the home and kamar's data in its settings: see
	// TestTheReadRulesGoInTheRunsSettingsFile.
	denied := func(s Spec) []string {
		var out []string
		args := s.args()
		if i := slices.Index(args, "--disallowedTools"); i >= 0 {
			out = strings.Split(args[i+1], ",")
		}
		if slices.ContainsFunc(out, func(r string) bool { return strings.HasPrefix(r, "Read(") }) {
			t.Errorf("--disallowedTools has the rules of the home: %q", out)
		}
		return append(out, s.readDenied()...)
	}
	rule := func(p string) string { return "Read(/" + filepath.ToSlash(p) + ")" }
	want := []string{"Bash(git push *)", rule(filepath.Join(home, ".netrc")), rule(filepath.Join(home, ".local", "bin") + "/**"),
		rule(filepath.Join(data, "evidence", "t1", "2") + "/**"), rule(filepath.Join(data, "evidence", "t2") + "/**"),
		rule(filepath.Join(data, "kamar.db")), rule(filepath.Join(data, "runs") + "/**"), rule(filepath.Join(data, "worktrees", "t2") + "/**"),
		rule(filepath.Join(home, ".ssh") + "/**")}
	task := Spec{Dir: work, Dirs: []string{evidence}, Tools: []string{"Read", "Edit", "Write", "Bash"}, Allowed: []string{"Read", "Bash"},
		Denied: []string{"Bash(git push *)"}}
	got := denied(task)
	if !slices.Equal(got[:1], want[:1]) || !sameSet(got, want) {
		t.Errorf("--disallowedTools =\n%q\nwant, in any order after the run's own,\n%q", got, want)
	}

	// A reader, with Bash only to read, has the same; a run with no tool that reads, and one with bypass permissions,
	// the user's own, have only theirs.
	if got := denied(Spec{Dir: work, Dirs: []string{evidence}, Tools: []string{"Read", "Bash"}, Allowed: []string{"Read", "Bash(cat *)"}}); !sameSet(got, want[1:]) {
		t.Errorf("the reader's --disallowedTools = %q", got)
	}
	if got := denied(Spec{Dir: work, Tools: []string{"Edit"}, Denied: []string{"Bash(git push *)"}}); !slices.Equal(got, want[:1]) {
		t.Errorf("--disallowedTools of a run that reads nothing = %q", got)
	}
	if got := denied(Spec{Dir: work, Tools: []string{"Read"}, Bypass: true}); got != nil {
		t.Errorf("--disallowedTools with bypass permissions = %q", got)
	}

	// A run whose folders are all outside them has both denied whole, and kamar's data folder only through the home
	// that holds it.
	if got := denied(Spec{Dir: t.TempDir(), Tools: []string{"Read"}}); !slices.Equal(got, []string{rule(home + "/**")}) {
		t.Errorf("--disallowedTools of a run outside the home = %q", got)
	}
}

// TestTheReadRulesGoInTheRunsSettingsFile has the rules that deny Read in the home and kamar's data reach Claude Code
// in a settings file of the run's, with the run's own settings, and not on its command line: there is one for each
// task kamar keeps evidence of, and thousands of them do not fit in one argument of a command, which Linux cuts at
// 128 KiB. The file goes once the run ends.
func TestTheReadRulesGoInTheRunsSettingsFile(t *testing.T) {
	home := t.TempDir()
	data := filepath.Join(home, ".local", "share", "kamar")
	t.Setenv("HOME", home)
	t.Setenv("KAMAR_DATA", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("GOMODCACHE", "")
	t.Setenv("GOPATH", "")
	work, evidence := filepath.Join(data, "worktrees", "t0"), filepath.Join(data, "evidence", "t0", "1")
	for _, d := range []string{work, evidence} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	for _, d := range []string{filepath.Join(home, ".claude", "skills", "s"), filepath.Join(home, ".claude", "plugins", "cache"),
		filepath.Join(home, ".claude", "plugins", "marketplaces"), filepath.Join(home, ".claude", "plugins", "data"),
		filepath.Join(home, ".agents", "skills", "linked"), filepath.Join(home, ".agents", "skills", "other"),
		filepath.Join(home, ".claude", "projects", "-elsewhere"), filepath.Join(home, ".claude", "projects",
			strings.ReplaceAll(strings.ReplaceAll(work, "/", "-"), ".", "-"))} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, ".claude", ".credentials.json"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, ".agents", "skills", "linked"), filepath.Join(home, ".claude", "skills", "linked")); err != nil {
		t.Fatal(err)
	}
	const tasks = 5000
	for i := 1; i < tasks; i++ {
		if err := os.MkdirAll(filepath.Join(data, "evidence", fmt.Sprintf("task-%08d", i), "1"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	bin, dir := fakeClaude(t, keepSettings+`cat "$(dirname "$0")/stream"`)
	spec := Spec{Dir: work, Dirs: []string{evidence}, Prompt: "Read hello.txt", Tools: []string{"Read", "Edit", "Bash"},
		Allowed: []string{"Read", "Edit", "Bash"}, Denied: []string{"Bash(git push *)"}, Settings: `{"autoMemoryEnabled":false}`}
	if _, err := (Runner{Binary: bin}).Run(context.Background(), spec); err != nil {
		t.Fatalf("the run with %d tasks' evidence: %v", tasks, err)
	}
	args := strings.Split(strings.TrimSpace(read(t, filepath.Join(dir, "args"))), "\n")
	longest := slices.MaxFunc(args, func(a, b string) int { return len(a) - len(b) })
	if len(longest) > 4096 {
		t.Errorf("an argument of %d bytes: %.200s…", len(longest), longest)
	}
	if got := args[slices.Index(args, "--disallowedTools")+1]; got != "Bash(git push *)" {
		t.Errorf("--disallowedTools = %q", got)
	}
	file := args[slices.Index(args, "--settings")+1]
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("the run's settings file %s is still there: %v", file, err)
	}
	var settings struct {
		AutoMemoryEnabled *bool `json:"autoMemoryEnabled"`
		Permissions       struct {
			Deny []string `json:"deny"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal([]byte(read(t, filepath.Join(dir, "settings"))), &settings); err != nil {
		t.Fatal(err)
	}
	if settings.AutoMemoryEnabled == nil || *settings.AutoMemoryEnabled {
		t.Errorf("the run's own settings were lost: %+v", settings)
	}
	if got := len(settings.Permissions.Deny); got < tasks-1 {
		t.Errorf("the settings deny Read on %d entries, want one for each of the other %d tasks' evidence", got, tasks-1)
	}
	if want := "Read(/" + filepath.Join(data, "evidence", "task-00004999") + "/**)"; !slices.Contains(settings.Permissions.Deny, want) {
		t.Errorf("the settings do not deny %s", want)
	}
	if slices.ContainsFunc(settings.Permissions.Deny, func(r string) bool { return strings.Contains(r, "/t0") }) {
		t.Errorf("the settings deny the run's own folders: %q", settings.Permissions.Deny)
	}
	// Claude Code's folder stays denied but for the run's own project in it, where an output too long to show goes
	// for the agent to read.
	project := filepath.Join(home, ".claude", "projects", strings.ReplaceAll(strings.ReplaceAll(work, "/", "-"), ".", "-"))
	if got := args[slices.Index(args, "--allowedTools")+1]; !strings.Contains(got, "Read(/"+project+"/**)") {
		t.Errorf("--allowedTools = %q, without the run's project in Claude Code's folder, %s", got, project)
	}
	for _, want := range []string{"Read(/" + filepath.Join(home, ".claude", ".credentials.json") + ")", "Read(/" + filepath.Join(home, ".claude", "projects", "-elsewhere") + "/**)"} {
		if !slices.Contains(settings.Permissions.Deny, want) {
			t.Errorf("the settings do not deny %s", want)
		}
	}
	// The user's skills, those linked from another folder where they are, and the plugins' code, whose files a skill
	// has the agent read, stay readable too; the plugins' data, and the rest of the folder skills are linked from, not.
	for _, d := range []string{filepath.Join(home, ".claude", "skills"), filepath.Join(home, ".agents", "skills", "linked"),
		filepath.Join(home, ".claude", "plugins", "cache"), filepath.Join(home, ".claude", "plugins", "marketplaces")} {
		rule := "Read(/" + d + "/**)"
		if got := args[slices.Index(args, "--allowedTools")+1]; !strings.Contains(got, rule) || slices.Contains(settings.Permissions.Deny, rule) {
			t.Errorf("%s is not readable: --allowedTools = %q", d, got)
		}
	}
	for _, want := range []string{"Read(/" + filepath.Join(home, ".claude", "plugins", "data") + "/**)", "Read(/" + filepath.Join(home, ".agents", "skills", "other") + "/**)"} {
		if !slices.Contains(settings.Permissions.Deny, want) {
			t.Errorf("the settings do not deny %s", want)
		}
	}

	// Settings given as a file are read from it, and a run that reads nothing keeps them as they were given.
	given := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(given, []byte(`{"permissions":{"deny":["WebFetch"]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	spec.Settings = given
	got, remove, err := spec.withReadDenied()
	if err != nil {
		t.Fatal(err)
	}
	defer remove()
	if !strings.Contains(read(t, got.Settings), `{"permissions":{"deny":["WebFetch","Read(/`) {
		t.Errorf("the settings from a file = %.200s", read(t, got.Settings))
	}
	if got, _, _ := (Spec{Dir: work, Tools: []string{"Edit"}, Settings: given}).withReadDenied(); got.Settings != given {
		t.Errorf("the settings of a run that reads nothing = %s", got.Settings)
	}
	if _, _, err := (Spec{Dir: work, Tools: []string{"Read"}, Settings: "{not json"}).withReadDenied(); err == nil {
		t.Error("settings that are not JSON gave no error")
	}
}

// TestTheDependencyCachesStayReadable has every run that reads files read the code of the dependencies the toolchains
// keep in the home, with the files beside them, such as Cargo's and Maven's credentials, denied as the rest of the home.
func TestTheDependencyCachesStayReadable(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("KAMAR_DATA", filepath.Join(home, ".local", "share", "kamar"))
	t.Setenv("GOMODCACHE", "")
	t.Setenv("GOPATH", "")
	mod, cargo, maven := filepath.Join(home, "go", "pkg", "mod"), filepath.Join(home, ".cargo", "registry"), filepath.Join(home, ".m2", "repository")
	work := filepath.Join(home, ".local", "share", "kamar", "worktrees", "t1")
	for _, d := range []string{mod, filepath.Join(home, "go", "pkg", "sumdb"), cargo, maven, work, filepath.Join(home, ".ssh")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{filepath.Join(home, ".cargo", "credentials.toml"), filepath.Join(home, ".m2", "settings.xml")} {
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	flagOf := func(args []string, name string) []string {
		if i := slices.Index(args, name); i >= 0 {
			return strings.Split(args[i+1], ",")
		}
		return nil
	}
	dir := func(p string) string { return "Read(/" + filepath.ToSlash(p) + "/**)" }
	file := func(p string) string { return "Read(/" + filepath.ToSlash(p) + ")" }

	args := Spec{Dir: work, Tools: []string{"Read", "Edit", "Bash"}, Allowed: []string{"Read", "Edit", "Bash"}}.args()
	if got, want := flagOf(args, "--allowedTools"), []string{dir(work), dir(mod), dir(cargo), dir(maven), "Edit(/" + work + "/**)", "Bash"}; !slices.Equal(got, want) {
		t.Errorf("--allowedTools = %q, want %q", got, want)
	}
	denied := Spec{Dir: work, Tools: []string{"Read", "Edit", "Bash"}}.readDenied()
	for _, cache := range []string{mod, cargo, maven} {
		if slices.ContainsFunc(denied, func(r string) bool { return strings.HasPrefix(dir(cache), strings.TrimSuffix(r, "/**)")) }) {
			t.Errorf("--disallowedTools denies %s, or a folder that holds it: %q", cache, denied)
		}
	}
	for _, want := range []string{dir(filepath.Join(home, "go", "pkg", "sumdb")), file(filepath.Join(home, ".cargo", "credentials.toml")),
		file(filepath.Join(home, ".m2", "settings.xml")), dir(filepath.Join(home, ".ssh"))} {
		if !slices.Contains(denied, want) {
			t.Errorf("--disallowedTools = %q, without %s", denied, want)
		}
	}

	// GOMODCACHE, or else the first folder of GOPATH, says where Go keeps its modules; a cache that is not there is
	// left out.
	elsewhere := t.TempDir()
	t.Setenv("GOPATH", elsewhere+string(filepath.ListSeparator)+t.TempDir())
	if err := os.MkdirAll(filepath.Join(elsewhere, "pkg", "mod"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(maven); err != nil {
		t.Fatal(err)
	}
	if got, want := DependencyCaches(work), []string{filepath.Join(elsewhere, "pkg", "mod"), cargo}; !slices.Equal(got, want) {
		t.Errorf("the caches with GOPATH = %q, want %q", got, want)
	}
	t.Setenv("GOMODCACHE", mod)
	if got, want := DependencyCaches(work), []string{mod, cargo}; !slices.Equal(got, want) {
		t.Errorf("the caches with GOMODCACHE = %q, want %q", got, want)
	}

	// A GOMODCACHE set with go env -w, in go's own settings, counts too.
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go to ask")
	}
	t.Setenv("GOMODCACHE", "")
	t.Setenv("GOENV", filepath.Join(home, "go.env"))
	written := filepath.Join(home, "written", "mod")
	if err := os.MkdirAll(written, 0o700); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("go", "env", "-w", "GOMODCACHE="+written).CombinedOutput(); err != nil {
		t.Fatalf("go env -w: %v: %s", err, out)
	}
	if got, want := DependencyCaches(work), []string{written, cargo}; !slices.Equal(got, want) {
		t.Errorf("the caches with GOMODCACHE set by go env -w = %q, want %q", got, want)
	}

	// Cargo's git dependencies, Gradle's caches and the standard libraries of the toolchains in the home count too,
	// and Go's only when it is in the home.
	gitDeps, gradle, goroot := filepath.Join(home, ".cargo", "git"), filepath.Join(home, ".gradle", "caches"), filepath.Join(home, ".local", "go")
	rust, python := filepath.Join(home, ".rustup", "toolchains"), filepath.Join(home, ".local", "share", "uv", "python")
	for _, d := range []string{gitDeps, gradle, filepath.Join(goroot, "src", "runtime"), rust, python} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GOROOT", goroot)
	if got, want := DependencyCaches(work), []string{written, cargo, gitDeps, gradle, goroot, rust, python}; !slices.Equal(got, want) {
		t.Errorf("the caches = %q, want %q", got, want)
	}
	outsideGo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(outsideGo, "src", "runtime"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOROOT", outsideGo)
	if got := DependencyCaches(work); slices.Contains(got, goroot) || slices.Contains(got, outsideGo) || len(got) != 6 {
		t.Errorf("the caches with Go outside the home = %q", got)
	}

	// A go on PATH that is a shim, a link to a version manager in ~/.local/bin, does not make ~/.local Go's folder:
	// that would let kamar's data in it be read. Go's folder is what go env says, when it has Go's sources.
	t.Setenv("GOROOT", "")
	bin, installed := filepath.Join(home, ".local", "bin"), filepath.Join(home, ".local", "share", "manager", "go", "1.27")
	for _, d := range []string{bin, filepath.Join(installed, "src", "runtime"), filepath.Join(home, ".local", "share", "kamar")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, ".local", "share", "kamar", "vault.key"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	shim := func(says string) {
		t.Helper()
		script := "#!/bin/sh\n[ \"$1 $2\" = \"env GOROOT\" ] && echo '" + says + "'\n"
		if err := os.WriteFile(filepath.Join(bin, "manager"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(bin, "manager"), filepath.Join(bin, "go")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	shim(installed)
	if got := DependencyCaches(work); !slices.Contains(got, installed) || slices.Contains(got, filepath.Join(home, ".local")) {
		t.Errorf("the caches with a shim of go = %q, want %s and not ~/.local", got, installed)
	}
	// The manager answers as it would in the run's folder, where the repository may pin another version of Go.
	pinned := filepath.Join(home, ".local", "share", "manager", "go", "1.26")
	if err := os.MkdirAll(filepath.Join(pinned, "src", "runtime"), 0o700); err != nil {
		t.Fatal(err)
	}
	// It answers only when it may not fetch another toolchain, as go would otherwise for a go.mod that asks for one.
	script := "#!/bin/sh\n[ \"$1 $2\" = \"env GOROOT\" ] && [ \"$GOTOOLCHAIN\" = local ] || exit 1\n" +
		"if [ -f .go-version ]; then echo '" + pinned + "'; else echo '" + installed + "'; fi\n"
	if err := os.WriteFile(filepath.Join(bin, "manager"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, ".go-version"), []byte("1.26\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := DependencyCaches(work); !slices.Contains(got, pinned) || slices.Contains(got, installed) {
		t.Errorf("the caches of a run whose folder pins Go 1.26 = %q, want %s", got, pinned)
	}
	if allowed := (Spec{Dir: work, Tools: []string{"Read"}, Allowed: []string{"Read"}}).allowed(); !slices.Contains(allowed, dir(pinned)) {
		t.Errorf("--allowedTools of a run whose folder pins Go 1.26 = %q", allowed)
	}
	if err := os.Remove(filepath.Join(work, ".go-version")); err != nil {
		t.Fatal(err)
	}
	for _, says := range []string{filepath.Join(home, ".local"), ""} {
		shim(says)
		if got := DependencyCaches(work); slices.ContainsFunc(got, func(c string) bool { return strings.HasPrefix(filepath.Join(home, ".local", "share"), c) }) {
			t.Errorf("with a shim of go that says %q, the caches = %q", says, got)
		}
		if denied := (Spec{Dir: work, Tools: []string{"Read"}}).readDenied(); !slices.Contains(denied, file(filepath.Join(home, ".local", "share", "kamar", "vault.key"))) {
			t.Errorf("with a shim of go that says %q, kamar's vault.key is not denied: %q", says, denied)
		}
	}
	// Whatever finds a folder to read, one that holds kamar's data or the home is not let back.
	for _, f := range []string{filepath.Join(home, ".local"), home} {
		s := Spec{Dir: work, Tools: []string{"Read"}, Allowed: []string{"Read"}, readOnly: []string{f}}
		if denied := s.readDenied(); !slices.Contains(denied, file(filepath.Join(home, ".local", "share", "kamar", "vault.key"))) ||
			slices.Contains(s.allowed(), dir(f)) {
			t.Errorf("a folder to read at %s lets kamar's data be read: %q", f, denied)
		}
	}
	if denied := (Spec{Dir: work, Tools: []string{"Read"}}).readDenied(); slices.ContainsFunc(denied, func(r string) bool {
		return strings.Contains(r, "/.gradle/caches") || strings.Contains(r, "/.cargo/git") || strings.Contains(r, "/.rustup/toolchains")
	}) || !slices.Contains(denied, file(filepath.Join(home, ".cargo", "credentials.toml"))) {
		t.Errorf("the rules deny a cache, or not Cargo's credentials: %q", denied)
	}
}

// noDependencyCaches leaves the run of a test with no dependency cache to read, so that its rules are only those of
// its folders.
func noDependencyCaches(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GOMODCACHE", "")
	t.Setenv("GOPATH", "")
}

func sameSet(a, b []string) bool {
	return len(a) == len(b) && !slices.ContainsFunc(a, func(x string) bool { return !slices.Contains(b, x) })
}
