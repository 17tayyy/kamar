package config

import (
	"testing"

	"github.com/17tayyy/kamar/internal/everyfield"
)

// A setting added to TaskSettings that TaskSettings of a Config does not read from kamar.yaml would stay at its zero.
func TestTheSettingsOfATaskAllComeFromKamarYAML(t *testing.T) {
	no := false
	c := Config{Strange: Strange{Language: "español"}, Projects: []Project{{Name: "Acme", Author: "Ada <ada@example.com>"}},
		Repos: []Repo{{Source: "/code/api", Project: "Acme", Setup: "make setup", Verify: "run it", Fixes: &no, Public: true,
			MCP: []MCPServer{{Name: "docs", Type: MCPHTTP, URL: "https://example.com/mcp"}}}}}
	if missing := everyfield.Empty(c.TaskSettings("/code/api")); len(missing) > 0 {
		t.Errorf("a task of /code/api does not get %v from kamar.yaml", missing)
	}
	other := c.TaskSettings("/code/other")
	if other.Setup != "" || other.Public || other.NoFixes || other.Author != "" || other.Language != "español" || other.Rounds != DefaultRounds {
		t.Errorf("a task of a repository kamar.yaml does not have runs as %+v", other)
	}
}
