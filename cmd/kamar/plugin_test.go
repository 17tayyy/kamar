package main

import (
	"os"
	"path/filepath"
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
