package factory

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
)

// keepsMCP has the fake implementer keep, while it runs, the --mcp-config it got, its mode and where it was.
func keepsMCP(t *testing.T, fk fake) {
	fk.set(t, "implementer", `S="`+fk.state+`"; n=$(cat "$S/count")
p=$(sed -n '/^--mcp-config$/{n;p;}' "$S/args-$n")
if [ -n "$p" ]; then echo "$p" > "$S/mcp-path-$n"; cp "$p" "$S/mcp-$n"; stat -c %a "$p" > "$S/mcp-mode-$n"; fi
echo "change $n" >> work.txt && git add work.txt && git commit --quiet -m "work $n"`)
}

func argsOf(t *testing.T, fk fake, n string) []string {
	return strings.Split(strings.TrimSpace(fk.get(t, "args-"+n)), "\n")
}

func flag(args []string, name string) string {
	if i := slices.Index(args, name); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return ""
}

// taskFileRules are the rules a task's agent of its first round gets for its file tools: Read and Edit in its worktree,
// those of its subagents, its temporary folder and its evidence folder, with Read in what it reads of Claude Code's folder and in the dependency caches too.
func taskFileRules(f Factory, r Report) string {
	evidence, temp := filepath.Join(f.Data, "evidence", r.ID, "1"), filepath.Join(f.Data, "tmp", r.ID)
	subtrees := subtreesDir(r.Worktree.Dir)
	read := "Read(/" + r.Worktree.Dir + "/**),Read(/" + subtrees + "/**),Read(/" + temp + "/**),Read(/" + evidence + "/**)"
	for _, c := range agent.ClaudeReadable("", r.Worktree.Dir) {
		read += ",Read(/" + c + "/**)"
	}
	for _, c := range agent.DependencyCaches(r.Worktree.Dir) {
		read += ",Read(/" + c + "/**)"
	}
	return read + ",Edit(/" + r.Worktree.Dir + "/**),Edit(/" + subtrees + "/**),Edit(/" + temp + "/**),Edit(/" + evidence + "/**)"
}

// workRules are the rules of workAllowed after the file tools', which agent.Spec turns into rules on folders.
const workRules = ",Bash,Agent,Task,Skill,WebSearch,WebFetch,ToolSearch,TodoWrite,BashOutput,KillShell,Monitor"

func TestWithoutMCPServersTheAgentsArgumentsStayTheSame(t *testing.T) {
	s := workSpec(Task{}, "s1", "/evidence")
	if s.MCPConfig != "" || !slices.Equal(s.Allowed, workAllowed) {
		t.Errorf("the spec of a task without MCP servers = %+v", s)
	}
	fk := newFake(t)
	keepsMCP(t, fk)
	f := fk.factory(t, false)
	r, err := f.Run(context.Background(), Task{Source: source(t), Text: "Add work.txt", Secrets: map[string]string{"TOKEN": "abc"}})
	if err != nil || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	args := argsOf(t, fk, "1")
	if slices.Contains(args, "--mcp-config") || flag(args, "--allowedTools") != taskFileRules(f, r)+workRules || !slices.Contains(args, "--strict-mcp-config") {
		t.Errorf("the agent's arguments without MCP servers = %q", args)
	}
	if _, err := os.Stat(filepath.Join(f.Data, "mcp")); !os.IsNotExist(err) {
		t.Errorf("a task without MCP servers made the folder of their configs: %v", err)
	}
}

func TestTheAgentGetsItsRepositorysMCPServersWithTheirSecrets(t *testing.T) {
	fk := newFake(t)
	keepsMCP(t, fk)
	f := fk.factory(t, false)
	servers := []config.MCPServer{
		{Name: "errors", Type: config.MCPHTTP, URL: "https://errors.example.com/mcp", Headers: map[string]string{"Authorization": "Bearer ${ERRORS_TOKEN}"}},
		{Name: "local", Type: config.MCPStdio, Command: "local-mcp", Args: []string{"--quiet"}, Env: map[string]string{"KEY": "${LOCAL_KEY}"}},
	}
	secrets := map[string]string{"ERRORS_TOKEN": "tok_s3cret", "LOCAL_KEY": "k_s3cret"}
	r, err := f.Run(context.Background(), Task{Source: source(t), Text: "Fix the error", Secrets: secrets, MCP: servers})
	if err != nil || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	args := argsOf(t, fk, "1")
	path := strings.TrimSpace(fk.get(t, "mcp-path-1"))
	if flag(args, "--mcp-config") != path || !slices.Contains(args, "--strict-mcp-config") {
		t.Errorf("the agent's arguments = %q", args)
	}
	if got := flag(args, "--allowedTools"); got != taskFileRules(f, r)+workRules+",mcp__errors,mcp__local" {
		t.Errorf("--allowedTools = %q", got)
	}
	if strings.Contains(strings.Join(args, " "), "s3cret") {
		t.Errorf("a secret is in the agent's arguments: %q", args)
	}
	if mode := strings.TrimSpace(fk.get(t, "mcp-mode-1")); mode != "600" {
		t.Errorf("the config's mode = %s, not 600", mode)
	}
	if rel, err := filepath.Rel(r.Worktree.Dir, path); err != nil || filepath.IsLocal(rel) {
		t.Errorf("the config %s is in the worktree %s", path, r.Worktree.Dir)
	}
	if dir, _ := os.Stat(filepath.Dir(path)); dir == nil || dir.Mode().Perm() != 0o700 {
		t.Errorf("the config's folder = %v", dir)
	}
	var got map[string]map[string]map[string]any
	if err := json.Unmarshal([]byte(fk.get(t, "mcp-1")), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]map[string]any{
		"errors": {"type": "http", "url": "https://errors.example.com/mcp", "headers": map[string]any{"Authorization": "Bearer tok_s3cret"}},
		"local":  {"type": "stdio", "command": "local-mcp", "args": []any{"--quiet"}, "env": map[string]any{"KEY": "k_s3cret"}},
	}
	if b1, _ := json.Marshal(got["mcpServers"]); string(b1) != mustJSON(want) {
		t.Errorf("the config = %s, want %s", b1, mustJSON(want))
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the config is still there once the task ran: %v", err)
	}
	logs, _ := filepath.Glob(filepath.Join(f.Data, "runs", r.ID, "*.jsonl"))
	for _, l := range logs {
		if b, _ := os.ReadFile(l); strings.Contains(string(b), "s3cret") {
			t.Errorf("%s keeps a secret", l)
		}
	}
	if b, _ := json.Marshal(r); strings.Contains(string(b), "s3cret") {
		t.Errorf("the report keeps a secret")
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestAMissingSecretOfAnMCPServerLeavesTheTaskWaitingForIt(t *testing.T) {
	fk := newFake(t)
	keepsMCP(t, fk)
	f := fk.factory(t, false)
	src := source(t)
	task := Task{ID: "t1", Source: src, Text: "Fix the error", MCP: []config.MCPServer{
		{Name: "errors", Type: config.MCPHTTP, URL: "https://errors.example.com/mcp", Headers: map[string]string{"Authorization": "Bearer ${ERRORS_TOKEN}"}}}}
	r, err := f.Run(context.Background(), task)
	if err != nil || r.Secret != "ERRORS_TOKEN" || r.Question != "the MCP server errors of this repository needs this secret" || r.Done() || len(r.Rounds) != 0 {
		t.Fatalf("a task whose MCP server lacks its secret: %+v, %v", r, err)
	}
	if _, err := os.Stat(filepath.Join(fk.state, "count")); !os.IsNotExist(err) {
		t.Errorf("an agent ran without the secret")
	}

	task.Secrets = map[string]string{"ERRORS_TOKEN": "tok_s3cret"}
	task.Prior, task.Reply = &r, "Kamar: the user stored the secret ERRORS_TOKEN."
	r, err = f.Run(context.Background(), task)
	if err != nil || !r.Done() || r.Secret != "" || r.Question != "" || r.ID != "t1" {
		t.Fatalf("once given the secret: %+v, %v", r, err)
	}
	if !strings.Contains(fk.get(t, "mcp-1"), "Bearer tok_s3cret") {
		t.Errorf("the config = %s", fk.get(t, "mcp-1"))
	}

	task.Secrets, task.Prior, task.Reply = nil, &r, "Go on"
	again, err := f.Run(context.Background(), task)
	if err != nil || again.Secret != "ERRORS_TOKEN" || len(again.Rounds) != len(r.Rounds) || again.Worktree != r.Worktree {
		t.Errorf("a task that goes on once its secret is gone: %+v, %v", again, err)
	}
}

func TestTheConfigsOfMCPServersADeadProcessLeftGoAndATasksGoWithItsCleanup(t *testing.T) {
	f := Factory{Data: t.TempDir()}
	dead := exec.Command("true")
	if err := dead.Run(); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(f.Data, "mcp")
	os.MkdirAll(dir, 0o700)
	write := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(`{"mcpServers":{}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	left := write(fmt.Sprintf("%d-t1.json", dead.Process.Pid))
	odd := write("t2.json")
	mine := write(fmt.Sprintf("%d-t3.json", os.Getpid()))
	other := write(fmt.Sprintf("%d-t4.json", os.Getppid()))
	f.SweepMCP()
	for _, p := range []string{left, odd} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s, of no process running, is still there", filepath.Base(p))
		}
	}
	for _, p := range []string{mine, other} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s, of a process that runs, went: %v", filepath.Base(p), err)
		}
	}
	if err := f.Cleanup(context.Background(), t.TempDir(), "t3"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mine); !os.IsNotExist(err) {
		t.Errorf("the task's config stays after its cleanup")
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("another task's config went with t3's cleanup: %v", err)
	}
}
