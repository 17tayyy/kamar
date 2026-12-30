package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/mcp"
)

func TestKamarCarriesItsPluginForClaudeCode(t *testing.T) {
	dir := t.TempDir()
	was := release
	release = "abc1234"
	defer func() { release = was }()
	if err := writePlugin(dir); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{
		".claude-plugin/marketplace.json":      `"source": "./kamar"`,
		"kamar/.claude-plugin/plugin.json":     `-abc1234"`,
		"kamar/hooks/hooks.json":               `"sh \"${CLAUDE_PLUGIN_ROOT}/hooks/kamar.sh\" hook session-start"`,
		"kamar/.mcp.json":                      `"${CLAUDE_PLUGIN_ROOT}/hooks/kamar.sh"`,
		"kamar/hooks/kamar.sh":                 `exec "$k" "$@"`,
		"kamar/skills/strange/SKILL.md":        "name: strange",
		"kamar/skills/maintain-brain/SKILL.md": "maintain-brain",
	} {
		data, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil || !strings.Contains(string(data), want) {
			t.Errorf("%s lacks %q: %v\n%s", file, want, err, data)
		}
	}
}

func TestThePluginCarriesTheVerificationAndRuleRecipes(t *testing.T) {
	dir := t.TempDir()
	if err := writePlugin(dir); err != nil {
		t.Fatal(err)
	}
	skills := filepath.Join(dir, "kamar", "skills")
	for _, name := range []string{
		"create-verification-skill", "maintain-verification-skill", "correct",
		"principle-prove-it-works", "principle-build-the-lever", "principle-encode-lessons-in-structure",
		"principle-fix-root-causes", "principle-test-behavior-not-implementation",
		"principle-sequence-verifiable-units", "principle-separate-before-serializing-shared-state",
		"principle-guard-the-context-window", "control-ui", "control-cli",
	} {
		data, err := os.ReadFile(filepath.Join(skills, name, "SKILL.md"))
		if err != nil {
			t.Errorf("the plugin lacks the skill %s: %v", name, err)
			continue
		}
		front, ok := strings.CutPrefix(string(data), "---\n")
		front, _, closed := strings.Cut(front, "\n---\n")
		lines := strings.Split(front, "\n")
		described := slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, "description: ") })
		if !ok || !closed || !slices.Contains(lines, "name: "+name) || !described {
			t.Errorf("%s has no frontmatter with its name and a description:\n%s", name, front)
		}
		if !strings.Contains(string(data), "93b916d") {
			t.Errorf("%s does not say where it comes from", name)
		}
	}
	for _, file := range []string{
		"NOTICE",
		"create-verification-skill/references/feature-map-example/README.md",
		"create-verification-skill/references/feature-map-example/create-note.md",
		"create-verification-skill/references/feature-map-example/search.md",
	} {
		if _, err := os.Stat(filepath.Join(skills, file)); err != nil {
			t.Errorf("the plugin lacks %s: %v", file, err)
		}
	}
}

func TestAnOlderPluginIsWrittenAgain(t *testing.T) {
	t.Setenv("KAMAR_DATA", t.TempDir())
	was := release
	defer func() { release = was }()
	release = "abc1234"
	if pluginStale() {
		t.Error("a plugin kamar never wrote here is stale")
	}
	dir, _ := pluginHome()
	if err := writePlugin(dir); err != nil {
		t.Fatal(err)
	}
	if pluginStale() {
		t.Error("the plugin this kamar wrote is stale")
	}
	release = "def5678"
	if !pluginStale() {
		t.Error("the plugin of an older kamar is not stale")
	}
}

func TestThePluginRunsTheFileHookOnEveryToolThatTouchesAFile(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "plugin", "hooks", "hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	var hooks struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(data, &hooks); err != nil {
		t.Fatal(err)
	}
	for _, h := range hooks.Hooks["PreToolUse"] {
		if !strings.HasSuffix(h.Hooks[0].Command, "hook pre-tool-use") {
			continue
		}
		tools := strings.Split(strings.SplitN(h.Matcher, "|mcp", 2)[0], "|")
		for _, want := range []string{"Read", "Edit", "MultiEdit", "Write", "NotebookEdit", "Bash"} {
			if !slices.Contains(tools, want) {
				t.Errorf("the plugin's pre-tool-use hook does not run on %s: %q", want, h.Matcher)
			}
		}
		return
	}
	t.Fatal("the plugin has no pre-tool-use hook")
}

// What the hooks, the MCP server and the mod run finds kamar in any folder, and none of them names one of its own.
func TestThePluginFindsKamarWhereverItIs(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh here")
	}
	hooks := filepath.Join("..", "..", "plugin", "hooks")
	mod, err := os.ReadFile(filepath.Join(hooks, "mod.tsx"))
	if err != nil {
		t.Fatal(err)
	}
	inMod := regexp.MustCompile(`(?m)^export const KAMAR =\n  '([^'\\]+)'$`).FindSubmatch(mod)
	if inMod == nil {
		t.Fatal("mod.tsx has no KAMAR")
	}
	install := func(dir string) string {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "kamar")
		if err := os.WriteFile(path, []byte("#!/bin/sh\necho \"$0:$*\"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	for name, run := range map[string][]string{
		"kamar.sh": {filepath.Join(hooks, "kamar.sh")},
		"mod.tsx":  {"-c", string(inMod[1]), "kamar"},
	} {
		t.Run(name, func(t *testing.T) {
			home, onPath, state := t.TempDir(), t.TempDir(), t.TempDir()
			said := func(env ...string) string {
				t.Helper()
				cmd := exec.Command(sh, append(slices.Clone(run), "hook", "a b")...)
				cmd.Env = append([]string{"HOME=" + home, "PATH=" + onPath + ":/usr/bin:/bin"}, env...)
				out, _ := cmd.CombinedOutput()
				return strings.TrimSpace(string(out))
			}
			byDefault := install(filepath.Join(home, ".local", "bin"))
			if got := said(); got != byDefault+":hook a b" {
				t.Errorf("with kamar in ~/.local/bin alone, it runs %q", got)
			}
			inPath := install(onPath)
			if got := said(); got != inPath+":hook a b" {
				t.Errorf("with kamar on the PATH, it runs %q", got)
			}
			elsewhere := install(filepath.Join(t.TempDir(), "my tools"))
			for _, file := range []string{filepath.Join(home, ".local", "state", "kamar", "program"), filepath.Join(state, "kamar", "program")} {
				if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte(elsewhere+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if got := said(); got != elsewhere+":hook a b" {
				t.Errorf("with kamar where it said it is, it runs %q", got)
			}
			if got := said("XDG_STATE_HOME=" + state); got != elsewhere+":hook a b" {
				t.Errorf("with XDG_STATE_HOME, it runs %q", got)
			}
			if err := os.Remove(elsewhere); err != nil {
				t.Fatal(err)
			}
			if got := said(); got != inPath+":hook a b" {
				t.Errorf("with the kamar that said where it is gone, it runs %q", got)
			}
		})
	}
	for _, file := range []string{"hooks.json", "mod.tsx", filepath.Join("..", ".mcp.json")} {
		data, err := os.ReadFile(filepath.Join(hooks, file))
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(string(data), ".local/bin/kamar"); file != "mod.tsx" && n > 0 || n > 1 {
			t.Errorf("%s names the folder of kamar", file)
		}
	}
}

func TestInstallingThePluginSaysWhereKamarIs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("KAMAR_DATA", filepath.Join(home, "data"))
	t.Setenv("PATH", t.TempDir())
	for _, k := range []string{"KAMAR_EVIDENCE", "KAMAR_WORKTREE", "KAMAR_TASK"} {
		t.Setenv(k, "")
	}
	if _, err := execute(t, "plugin", "install"); err != nil {
		t.Fatal(err)
	}
	exe, err := programPath()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(home, ".local", "state", "kamar", "program")
	if got, err := os.ReadFile(file); err != nil || strings.TrimSpace(string(got)) != exe {
		t.Errorf("program = %q %v, want %s", got, err, exe)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KAMAR_TASK", "t1")
	if _, err := execute(t, "plugin", "install"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("the kamar a task runs says it is the user's")
	}
}

// Claude Code may leave something running with its output open, as it ends: how it ended says whether it did what it was
// asked.
func TestThePluginInstallsWhateverClaudeCodeLeavesRunning(t *testing.T) {
	for name, c := range map[string]struct {
		// markets are those Claude Code has, install how it ends installing the plugin, and leaves the commands, as a
		// pattern of the shell, that leave something running.
		markets, install, leaves string
		asked                    []string
		says, fails              string
	}{
		"a first time": {
			markets: "[]", install: "exit 0", leaves: "*",
			asked: []string{"marketplace list", "marketplace add", "install", "update"},
			says:  "kamar's plugin is in Claude Code",
		},
		"with a marketplace of kamar's in another folder": {
			markets: `[{"name":"kamar","path":"/opt/kamar"}]`, install: "exit 0", leaves: "*list*",
			asked: []string{"marketplace list", "marketplace update", "install", "update"},
			says:  "Claude Code takes kamar's plugin from /opt/kamar already",
		},
		"when it fails": {
			markets: "[]", install: "echo no such plugin; exit 1", leaves: "*install*",
			asked: []string{"marketplace list", "marketplace add", "install"},
			fails: "installing kamar's plugin: no such plugin",
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newJoinWorld(t)
			left := filepath.Join(w.home, "left")
			w.command("claude", `case "$*" in `+c.leaves+`) /bin/sleep 60 & echo $! >>'`+left+`' ;; esac
case "$*" in *list*) echo '`+c.markets+`' ;; "plugin install"*) `+c.install+` ;; esac`)
			t.Cleanup(func() {
				b, _ := os.ReadFile(left)
				for _, f := range strings.Fields(string(b)) {
					if pid, err := strconv.Atoi(f); err == nil {
						_ = endWorker(pid)
					}
				}
			})
			out, err := execute(t, "plugin", "install")
			if said := fmt.Sprint(err); c.fails == "" && err != nil || c.fails != "" && said != c.fails {
				t.Errorf("installing = %v, want %q", err, c.fails)
			}
			if !strings.Contains(out, c.says) || strings.Contains(out, "updating kamar's") {
				t.Errorf("installing says\n%s", out)
			}
			var asked []string
			for line := range strings.Lines(w.asked()) {
				words := strings.Fields(line)
				if n := 3; len(words) >= n {
					if words[2] == "marketplace" {
						n = 4
					}
					asked = append(asked, strings.Join(words[2:n], " "))
				}
			}
			if !slices.Equal(asked, c.asked) {
				t.Errorf("Claude Code was asked %q, want %q", asked, c.asked)
			}
		})
	}
}

// The skills that hand work to kamar name only tools it serves, and define-issue all those of ideas and issues.
func TestTheSkillsNameToolsKamarServes(t *testing.T) {
	answer, err := (&mcp.Server{}).Handle(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	if err != nil {
		t.Fatal(err)
	}
	var listed struct {
		Result struct {
			Tools []struct{ Name string }
		}
	}
	if err := json.Unmarshal(answer, &listed); err != nil {
		t.Fatal(err)
	}
	var served []string
	for _, tool := range listed.Result.Tools {
		served = append(served, tool.Name)
	}
	verbs := regexp.MustCompile("`((?:add|list|get|edit|create|order|drop|start|set|cancel|answer|publish|search|read|take|check)_[a-z_]+)`")
	// Arguments of a tool, called as one.
	arguments := []string{"start_mode"}
	named := map[string][]string{}
	for _, name := range []string{"define-issue", "strange"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "plugin", "skills", name, "SKILL.md"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(data), "---\nname: "+name+"\ndescription: ") {
			t.Errorf("%s has no frontmatter with its name and a description", name)
		}
		for _, m := range verbs.FindAllStringSubmatch(string(data), -1) {
			named[name] = append(named[name], m[1])
			if !slices.Contains(served, m[1]) && !slices.Contains(arguments, m[1]) {
				t.Errorf("%s names %s, which kamar does not serve", name, m[1])
			}
		}
	}
	for _, tool := range []string{"add_idea", "list_ideas", "edit_idea", "drop_idea", "create_issue", "get_issue", "edit_issue", "order_issue", "drop_issue", "start_issue", "add_task"} {
		if !slices.Contains(named["define-issue"], tool) {
			t.Errorf("define-issue does not say when to use %s", tool)
		}
	}
	if !slices.Contains(named["strange"], "create_issue") {
		t.Error("strange does not send what the user wants defined to create_issue")
	}
}

// A task gets the reader an issue gets: strange sends its draft to the words of define-issue's step 2, which are there
// to give to another agent, and add_task says so to who has no plugin.
func TestATaskIsReadByAnotherAgentBeforeItIsAdded(t *testing.T) {
	skill := func(name string) string {
		data, err := os.ReadFile(filepath.Join("..", "..", "plugin", "skills", name, "SKILL.md"))
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(strings.Fields(string(data)), " ")
	}
	_, step, _ := strings.Cut(skill("define-issue"), "### 2. ")
	step, _, _ = strings.Cut(step, "### 3. ")
	for _, want := range []string{"have another agent read it", "> You are going to build this issue, in this repository, with nobody to ask.",
		"Correct in the draft what does not fit the code", "Do not ask it: name it in a line of the summary"} {
		if !strings.Contains(step, want) {
			t.Errorf("step 2 of define-issue lacks %q", want)
		}
	}
	if got := skill("strange"); !strings.Contains(got, "Unless the task is small or a report, have another agent read the draft") ||
		!strings.Contains(got, "step 2 of the skill `kamar:define-issue`") {
		t.Error("strange does not have another agent read a task as step 2 of define-issue says")
	}

	answer, err := (&mcp.Server{}).Handle(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	if err != nil {
		t.Fatal(err)
	}
	var listed struct {
		Result struct {
			Tools []struct{ Name, Description string }
		}
	}
	if err := json.Unmarshal(answer, &listed); err != nil {
		t.Fatal(err)
	}
	for _, tool := range listed.Result.Tools {
		if tool.Name == "add_task" && !strings.Contains(tool.Description, "unless it is small or a report, have another agent read it") {
			t.Errorf("add_task does not ask for another agent to read the task: %s", tool.Description)
		}
	}
}
