package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

const stream = `{"type":"system","subtype":"init","session_id":"s-1","tools":["Read"]}
{"type":"assistant","session_id":"s-1","message":{"content":[{"type":"tool_use","name":"Read","input":{"file_path":"hello.txt"}}]}}
{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","unifiedWindows":{"five_hour":{"utilization":0.1,"resetsAt":1794580200,"status":"allowed"},"seven_day":{"utilization":0.57,"resetsAt":1794618000,"status":"allowed"}}}}
{"type":"user","session_id":"s-1","message":{"content":[{"type":"tool_result","content":"banana split"}]}}
{"type":"result","subtype":"success","is_error":false,"result":"banana","session_id":"s-1","num_turns":2,"total_cost_usd":0.06,"usage":{"input_tokens":12,"output_tokens":340,"cache_creation_input_tokens":5000,"cache_read_input_tokens":90000},"permission_denials":[]}
`

// fakeClaude writes a claude that records how it was called into dir and then runs body.
func fakeClaude(t *testing.T, body string) (bin, dir string) {
	t.Helper()
	dir = t.TempDir()
	bin = filepath.Join(dir, "claude")
	script := "#!/bin/sh\n" +
		"for a in \"$@\"; do printf '%s\\n' \"$a\"; done > \"" + dir + "/args\"\n" +
		"cat > \"" + dir + "/stdin\"\n" +
		"env > \"" + dir + "/env\"\n" +
		"pwd > \"" + dir + "/pwd\"\n" + body + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "stream"), []byte(stream), 0o644); err != nil {
		t.Fatal(err)
	}
	return bin, dir
}

// keepSettings is the start of a fake claude's body that copies the file of its --settings beside it, as settings:
// kamar removes the file once the run ends.
const keepSettings = `while [ $# -gt 0 ]; do if [ "$1" = --settings ]; then cat "$2" > "$(dirname "$0")/settings"; fi; shift; done
`

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestRunReportsTheResultAndEveryEvent(t *testing.T) {
	bin, dir := fakeClaude(t, keepSettings+`cat "$(dirname "$0")/stream"`)
	work := t.TempDir()
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("CLAUDE_CONFIG_DIR", "/home/someone/.claude-agents")
	home, data := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("KAMAR_DATA", data)
	var log bytes.Buffer
	var types []string
	r := Runner{Binary: bin, OnEvent: func(e Event) { types = append(types, e.Type) }}
	res, err := r.Run(context.Background(), Spec{
		Dir: work, Prompt: "Read hello.txt", Tools: []string{"Read", "Grep"}, Allowed: []string{"Read"}, Denied: []string{"Bash(git push *)"},
		Model: "claude-opus-5-5", MaxTurns: 3, Env: []string{"STRIPE_KEY=k", "CLAUDE_CODE_OAUTH_TOKEN=t", "ANTHROPIC_API_KEY=sk"}, Log: &log,
		Trusted: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.SessionID != "s-1" || res.Subtype != "success" || res.IsError || res.Text != "banana" || res.Turns != 2 || res.CostUSD != 0.06 {
		t.Errorf("result = %+v", res)
	}
	if want := (Tokens{Input: 12, Output: 340, CacheWrite: 5000, CacheRead: 90000}); res.Tokens != want {
		t.Errorf("tokens = %+v, want %+v", res.Tokens, want)
	}
	if res.Usage.FiveHour.Utilization != 0.1 || res.Usage.SevenDay.Utilization != 0.57 || !res.Usage.SevenDay.ResetsAt.Equal(time.Unix(1794618000, 0)) {
		t.Errorf("usage = %+v", res.Usage)
	}
	if want := []string{"system", "assistant", "rate_limit_event", "user", "result"}; !slices.Equal(types, want) {
		t.Errorf("events = %v", types)
	}
	came := regexp.MustCompile(`(?m)^\{"kamar_at":"([^"]+)",`)
	if came.ReplaceAllString(log.String(), "{") != stream {
		t.Errorf("the log does not hold the stream as it came:\n%s", log.String())
	}
	times := came.FindAllStringSubmatch(log.String(), -1)
	if len(times) != len(types) {
		t.Errorf("%d of the log's %d lines say when they came:\n%s", len(times), len(types), log.String())
	}
	for _, m := range times {
		if at, err := time.Parse(time.RFC3339, m[1]); err != nil || time.Since(at) > time.Minute || time.Since(at) < 0 {
			t.Errorf("a line came at %s: %v", m[1], err)
		}
	}
	args := strings.Split(strings.TrimSpace(read(t, filepath.Join(dir, "args"))), "\n")
	for _, pair := range [][2]string{{"--output-format", "stream-json"}, {"--setting-sources", "project"}, {"--permission-mode", "dontAsk"},
		{"--tools", "Read,Grep"}, {"--allowedTools", "Read(/" + work + "/**),Read(/" + ClaudeProject("", work) + "/**)"}, {"--disallowedTools", "Bash(git push *)"}, {"--model", "claude-opus-5-5"}, {"--max-turns", "3"}} {
		if i := slices.Index(args, pair[0]); i < 0 || i+1 >= len(args) || args[i+1] != pair[1] {
			t.Errorf("args lack %s %s: %v", pair[0], pair[1], args)
		}
	}
	if got, want := read(t, filepath.Join(dir, "settings")), `{"permissions":{"deny":["Read(/`+home+`/**)","Read(/`+data+`/**)"]}}`; got != want {
		t.Errorf("the run's settings = %s, want %s", got, want)
	}
	if !slices.Contains(args, "--strict-mcp-config") || slices.Contains(args, "--resume") {
		t.Errorf("args = %v", args)
	}
	if got := read(t, filepath.Join(dir, "stdin")); got != "Read hello.txt" {
		t.Errorf("the prompt went in as %q", got)
	}
	if got := strings.TrimSpace(read(t, filepath.Join(dir, "pwd"))); got != work {
		t.Errorf("ran in %s", got)
	}
	env := read(t, filepath.Join(dir, "env"))
	if strings.Contains(env, "CLAUDECODE") || strings.Contains(env, "CLAUDE_CODE_OAUTH_TOKEN") || strings.Contains(env, "ANTHROPIC_API_KEY") ||
		!strings.Contains(env, "STRIPE_KEY=k") ||
		!strings.Contains(env, "CLAUDE_CONFIG_DIR=/home/someone/.claude-agents") {
		t.Errorf("the agent's environment:\n%s", env)
	}
}

// TestAnUnmarkedSpecLoadsNoProjectSettings has a run nobody marked trusted load only the user's settings, so that the
// hooks and env of the code it works on never run; only one marked trusted loads the project's.
func TestAnUnmarkedSpecLoadsNoProjectSettings(t *testing.T) {
	sources := func(s Spec) string {
		a := s.args()
		i := slices.Index(a, "--setting-sources")
		if i < 0 || i+1 >= len(a) {
			t.Fatalf("no --setting-sources in %v", a)
		}
		return a[i+1]
	}
	if got := sources(Spec{Prompt: "go"}); got != "user" {
		t.Errorf("an unmarked spec loads the settings of %q", got)
	}
	if got := sources(Spec{Prompt: "go", Trusted: true}); got != "project" {
		t.Errorf("a trusted spec loads the settings of %q", got)
	}
	if got := sources(Spec{Prompt: "go", Trusted: true, UserSettings: true}); got != "user,project" {
		t.Errorf("a trusted spec with the user's settings loads the settings of %q", got)
	}
	// The user's settings come with the project's only: an unmarked spec loads the user's alone, as ever.
	if got := sources(Spec{Prompt: "go", UserSettings: true}); got != "user" {
		t.Errorf("an unmarked spec with the user's settings loads the settings of %q", got)
	}
}

func TestASpecWithTheDefaultToolsHasThemAllAndItsReadsKeptOut(t *testing.T) {
	work := t.TempDir()
	s := Spec{Dir: work, Prompt: "go", Tools: []string{DefaultTools}, Trusted: true}
	a := s.args()
	if i := slices.Index(a, "--tools"); i < 0 || i+1 >= len(a) || a[i+1] != "default" {
		t.Errorf("args = %v, want --tools default", a)
	}
	// Default tools read files as Read and Bash do, so the user's home stays out of their reach the same.
	if len(s.readDenied()) == 0 {
		t.Error("a spec with the default tools denies reading nothing of the user's home")
	}
}

func TestToolsCanBeNone(t *testing.T) {
	if got := (Spec{}).args(); !slices.Contains(got, "--tools") || got[slices.Index(got, "--tools")+1] != "" {
		t.Errorf("a spec without tools should pass --tools \"\": %v", got)
	}
}

func TestAnErrorResultIsAResult(t *testing.T) {
	bin, _ := fakeClaude(t, `echo '{"type":"result","subtype":"error_max_turns","is_error":true,"session_id":"s-2","num_turns":3}'`)
	res, err := Runner{Binary: bin}.Run(context.Background(), Spec{Dir: t.TempDir()})
	if err != nil || res.Subtype != "error_max_turns" || !res.IsError || res.Turns != 3 {
		t.Errorf("Run = %+v, %v", res, err)
	}
}

func TestACrashSaysWhy(t *testing.T) {
	bin, _ := fakeClaude(t, `echo boom >&2; exit 3`)
	_, err := Runner{Binary: bin}.Run(context.Background(), Spec{Dir: t.TempDir()})
	if !errors.Is(err, ErrNoResult) || !strings.Contains(err.Error(), "boom") {
		t.Errorf("err = %v", err)
	}
}

// ranOut says whether the fake claude in dir got past its sleep 30 and so ended on its own, not stopped.
func ranOut(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "ran-out"))
	return err == nil
}

func TestCancellingStopsTheRun(t *testing.T) {
	for name, body := range map[string]string{
		"it stops when asked":        `sleep 30; touch "$(dirname "$0")/ran-out"`,
		"it is killed when it won't": `trap '' TERM; sleep 30; touch "$(dirname "$0")/ran-out"`,
	} {
		t.Run(name, func(t *testing.T) {
			bin, dir := fakeClaude(t, body)
			ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
			defer cancel()
			_, err := Runner{Binary: bin, Grace: 300 * time.Millisecond}.Run(ctx, Spec{Dir: t.TempDir()})
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("err = %v", err)
			}
			if ranOut(dir) {
				t.Error("the run went on until it ended by itself")
			}
		})
	}
}

func TestARunThatGaveItsResultIsDone(t *testing.T) {
	result := `echo '{"type":"result","subtype":"success","is_error":false,"result":"ok","session_id":"s","num_turns":1}'`
	t.Run("even when it lingers", func(t *testing.T) {
		bin, dir := fakeClaude(t, result+`; sleep 30; touch "$(dirname "$0")/ran-out"`)
		res, err := Runner{Binary: bin, Linger: 200 * time.Millisecond, Grace: 200 * time.Millisecond}.Run(context.Background(), Spec{Dir: t.TempDir()})
		if err != nil || res.Text != "ok" {
			t.Errorf("Run = %+v, %v", res, err)
		}
		if ranOut(dir) {
			t.Error("a lingering run was not stopped")
		}
	})
	t.Run("even when ctx ends after the result", func(t *testing.T) {
		// ctx ends once kamar read the event that comes after the result.
		bin, _ := fakeClaude(t, result+`; echo '{"type":"system","subtype":"after"}'; sleep 30`)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		onEvent := func(e Event) {
			if e.Subtype == "after" {
				cancel()
			}
		}
		res, err := Runner{Binary: bin, OnEvent: onEvent, Linger: time.Minute, Grace: 200 * time.Millisecond}.Run(ctx, Spec{Dir: t.TempDir()})
		if err != nil || res.Text != "ok" {
			t.Errorf("Run = %+v, %v", res, err)
		}
		if ctx.Err() == nil {
			t.Error("ctx did not end")
		}
	})
	t.Run("but not when the result came after ctx ended", func(t *testing.T) {
		bin, _ := fakeClaude(t, `trap 'echo {\"type\":\"result\",\"subtype\":\"error_during_execution\",\"is_error\":true}; exit 1' TERM; echo '{"type":"system","subtype":"init","session_id":"s"}'; sleep 30 & wait`)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		onEvent := func(e Event) {
			if e.Subtype == "init" {
				cancel()
			}
		}
		if _, err := (Runner{Binary: bin, OnEvent: onEvent, Grace: time.Second}).Run(ctx, Spec{Dir: t.TempDir()}); !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v", err)
		}
	})
}

func TestASchemaGivesAStructuredAnswer(t *testing.T) {
	bin, dir := fakeClaude(t, `echo '{"type":"result","subtype":"success","is_error":false,"result":"{\"verdict\":\"yes\"}","structured_output":{"verdict":"yes"},"session_id":"s","num_turns":2}'`)
	schema := `{"type":"object","properties":{"verdict":{"type":"string"}},"required":["verdict"]}`
	res, err := Runner{Binary: bin}.Run(context.Background(), Spec{Dir: t.TempDir(), Schema: schema})
	if err != nil || string(res.Structured) != `{"verdict":"yes"}` {
		t.Errorf("Run = %+v, %v", res, err)
	}
	args := strings.Split(strings.TrimSpace(read(t, filepath.Join(dir, "args"))), "\n")
	if i := slices.Index(args, "--json-schema"); i < 0 || args[i+1] != schema {
		t.Errorf("args = %v", args)
	}
}

func TestWhatTheUserSaysReachesTheAgentWhileItWorks(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "claude")
	script := `#!/bin/sh
for a in "$@"; do printf '%s\n' "$a"; done > "` + dir + `/args"
read -r first
read -r second
printf '%s\n%s\n' "$first" "$second" > "` + dir + `/stdin"
echo '{"type":"result","subtype":"success","is_error":false,"result":"ok","session_id":"s-1","num_turns":1}'
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	asked := 0
	inbox := func() []string {
		asked++
		if asked == 1 {
			return []string{"Also add BANANA."}
		}
		return nil
	}
	res, err := Runner{Binary: bin}.Run(context.Background(), Spec{Dir: t.TempDir(), Prompt: "Do it.", Tools: []string{"Bash"}, Log: &log, Inbox: inbox, Bypass: true})
	if err != nil || res.Text != "ok" {
		t.Fatalf("Run = %+v, %v", res, err)
	}
	in := read(t, filepath.Join(dir, "stdin"))
	if !strings.Contains(in, `"text":"Do it."`) || !strings.Contains(in, `"text":"Also add BANANA."`) || !strings.Contains(in, `"type":"user"`) {
		t.Errorf("the agent read:\n%s", in)
	}
	args := read(t, filepath.Join(dir, "args"))
	if !strings.Contains(args, "--input-format\nstream-json") || !strings.Contains(args, "--permission-mode\nbypassPermissions") {
		t.Errorf("args:\n%s", args)
	}
	if !strings.Contains(log.String(), `"type":"kamar_user"`) || !strings.Contains(log.String(), `"text":"Also add BANANA."`) {
		t.Errorf("the log lacks what the user said:\n%s", log.String())
	}
}

func TestTheUsersSkillsAndPluginsStayReadableWithTheDefaultTools(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	config := filepath.Join(home, ".claude")
	for _, d := range []string{"skills/notes", "plugins/cache/kit", "plugins/data", "projects"} {
		if err := os.MkdirAll(filepath.Join(config, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	work := t.TempDir()
	s := Spec{Dir: work, Prompt: "go", Tools: []string{DefaultTools}, Allowed: []string{"Read"}, Trusted: true, UserSettings: true}
	s.readOnly = ClaudeReadable(config, work)
	skills, plugins := filepath.Join(config, "skills"), filepath.Join(config, "plugins", "cache")
	for _, f := range []string{skills, plugins} {
		if rule := "Read(/" + filepath.ToSlash(f) + "/**)"; !slices.Contains(s.allowed(), rule) {
			t.Errorf("%s is not allowed: %v", rule, s.allowed())
		}
	}
	for _, r := range s.readDenied() {
		denied := strings.TrimSuffix(strings.TrimPrefix(r, "Read(/"), "/**)")
		for _, f := range []string{skills, filepath.Join(skills, "notes"), plugins} {
			if f = filepath.ToSlash(f); f == denied || strings.HasPrefix(f, denied+"/") {
				t.Errorf("the rule %s denies reading %s", r, f)
			}
		}
	}
	// The plugins' data, where they keep their state, stays denied.
	if !slices.Contains(s.readDenied(), "Read(/"+filepath.ToSlash(filepath.Join(config, "plugins", "data"))+"/**)") {
		t.Errorf("the plugins' data is readable: %v", s.readDenied())
	}
}

func TestARunReadsAndChangesItsTemporaryFolderAndNoOtherTasks(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	data := t.TempDir()
	t.Setenv("KAMAR_DATA", data)
	own, other, work := filepath.Join(data, "tmp", "1a2b3c4d"), filepath.Join(data, "tmp", "5e6f7a8b"), filepath.Join(data, "worktrees", "1a2b3c4d")
	for _, d := range []string{own, other, work} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	s := Spec{Dir: work, Temp: own, Prompt: "go", Tools: []string{DefaultTools}, Allowed: []string{"Read", "Edit"}}
	for _, tool := range []string{"Read", "Edit"} {
		if rule := tool + "(/" + filepath.ToSlash(own) + "/**)"; !slices.Contains(s.allowed(), rule) {
			t.Errorf("%s is not allowed: %v", rule, s.allowed())
		}
	}
	denies := func(f string) bool {
		return slices.ContainsFunc(s.readDenied(), func(r string) bool {
			d := strings.TrimSuffix(strings.TrimPrefix(r, "Read(/"), "/**)")
			return f == d || strings.HasPrefix(f, d+"/")
		})
	}
	if denies(filepath.ToSlash(own)) || !denies(filepath.ToSlash(other)) {
		t.Errorf("denied %v, want another task's temporary folder and not the run's own", s.readDenied())
	}
}

// Another account's folder may have the user's skills and plugins by links: they are read where they are, and what the
// plugins keep there stays denied.
func TestPluginsLinkedFromTheUsersFolderStayReadable(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	own, config := filepath.Join(home, ".claude"), filepath.Join(home, ".claude-agents")
	for _, d := range []string{".claude/plugins/cache/kit", ".claude/plugins/marketplaces/shop", ".claude/plugins/data", ".claude-agents/projects"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(own, "plugins"), filepath.Join(config, "plugins")); err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	s := Spec{Dir: work, Prompt: "go", Tools: []string{DefaultTools}, Allowed: []string{"Read"}, Trusted: true, UserSettings: true}
	s.readOnly = ClaudeReadable(config, work)
	denied := func(f string) bool {
		return slices.ContainsFunc(s.readDenied(), func(r string) bool {
			d := strings.TrimSuffix(strings.TrimPrefix(r, "Read(/"), "/**)")
			return f == d || strings.HasPrefix(f, d+"/")
		})
	}
	for _, dir := range []string{config, own} {
		for _, f := range []string{"plugins/cache/kit/SKILL.md", "plugins/marketplaces/shop/SKILL.md"} {
			if f = filepath.ToSlash(filepath.Join(dir, f)); denied(f) {
				t.Errorf("reading %s is denied: %v", f, s.readDenied())
			}
		}
	}
	if f := filepath.ToSlash(filepath.Join(own, "plugins", "data", "kit.json")); !denied(f) {
		t.Errorf("reading the plugins' data is not denied: %v", s.readDenied())
	}
}

func TestWhatTheAgentIsWritingComesInAFewPiecesCutBetweenWords(t *testing.T) {
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	delta := func(kind, text, parent string) []byte {
		line, _ := json.Marshal(map[string]any{"type": "stream_event", "uuid": "u", "parent_tool_use_id": parent, "event": map[string]any{
			"type": "content_block_delta", "index": 0, "delta": map[string]string{"type": kind + "_delta", kind: text}}})
		return line
	}
	var p pieces
	var said []string
	take := func(line []byte) {
		if out := p.join(line, now); len(out) > 0 {
			said = append(said, strings.TrimSpace(string(out)))
		}
		now = now.Add(100 * time.Millisecond)
	}
	take([]byte(`{"type":"stream_event","event":{"type":"content_block_start"}}`))
	for _, w := range []string{"The ", "key is sk", "_li", "ve_ab", "c123 ", "and ", "it works", " well"} {
		take(delta("text", w, ""))
	}
	take(delta("text", "a subagent's ", "tool-1"))
	take([]byte(`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"input_json_delta","partial_json":"{"}}}`))
	whole := `{"type":"assistant","parent_tool_use_id":null,"message":{"content":[{"type":"text","text":"The key is sk_live_abc123 and it works well"}]}}`
	take([]byte(whole))
	now = now.Add(time.Second)
	take(delta("thinking", "Next ", ""))
	piece := func(kind, text string) string {
		return `{"event":{"delta":{"` + map[string]string{"text": `text":"` + text + `","type":"text_delta"`, "thinking": `thinking":"` + text + `","type":"thinking_delta"`}[kind] +
			`},"type":"content_block_delta"},"type":"stream_event"}`
	}
	now = now.Add(time.Second)
	take(delta("text", "https://db.test/?user=1&key=<b2> ", ""))
	want := []string{piece("text", "The "), piece("text", "key is sk_live_abc123 and "), whole, piece("thinking", "Next "), piece("text", "https://db.test/?user=1&key=<b2> ")}
	if !slices.Equal(said, want) {
		t.Errorf("the run gave:\n%s\nwant:\n%s", strings.Join(said, "\n"), strings.Join(want, "\n"))
	}
}
