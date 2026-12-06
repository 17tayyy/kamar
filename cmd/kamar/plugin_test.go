package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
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
