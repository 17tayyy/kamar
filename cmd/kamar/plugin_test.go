package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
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
		"kamar/hooks/hooks.json":               `$HOME/.local/bin/kamar\" hook session-start`,
		"kamar/.mcp.json":                      `${HOME}/.local/bin/kamar`,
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
