package factory

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/17tayyy/kamar/internal/config"
)

// mcpAskPrefix starts the question of a task that waits for a secret one of its repository's MCP servers names; the
// apps say it in their language.
const mcpAskPrefix = "the MCP server "

// mcpMissing is the first secret the task's MCP servers name that its repository lacks, and the question that asks
// for it, or nothing when it has them all.
func mcpMissing(t Task) (name, question string) {
	for _, m := range t.MCP {
		if _, err := m.Resolved(t.Secrets); err != nil {
			var miss *config.MissingSecret
			if errors.As(err, &miss) {
				return miss.Name, mcpAskPrefix + miss.Server + " of this repository needs this secret"
			}
			return "", ""
		}
	}
	return "", ""
}

// writeMCP writes the --mcp-config of the task's agents, with its secrets in, where only the user can read it: under
// mcp/ in the factory's data, outside every worktree. It is the file's path, or "" when the repository has no servers.
func (f Factory) writeMCP(id string, t Task) (string, error) {
	if len(t.MCP) == 0 {
		return "", nil
	}
	servers := map[string]any{}
	for _, m := range t.MCP {
		s, err := m.Resolved(t.Secrets)
		if err != nil {
			return "", err
		}
		servers[m.Name] = s
	}
	data, err := json.Marshal(map[string]any{"mcpServers": servers})
	if err != nil {
		return "", err
	}
	dir := filepath.Join(f.Data, "mcp")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, id+".json")
	tmp, err := os.CreateTemp(dir, id+"-*.tmp")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return "", err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	return path, os.Rename(tmp.Name(), path)
}

// mcpAllowed are the rules that let the task's agent use every tool of its MCP servers without asking.
func mcpAllowed(servers []config.MCPServer) []string {
	var out []string
	for _, m := range servers {
		out = append(out, "mcp__"+m.Name)
	}
	return out
}
