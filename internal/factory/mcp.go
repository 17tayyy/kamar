package factory

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/proc"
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
// mcp/ in the factory's data, outside every worktree, named by this process and the task, for SweepMCP to tell those
// a process that died left. It is the file's path, or "" when the repository has no servers.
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
	path := filepath.Join(dir, fmt.Sprintf("%d-%s.json", os.Getpid(), id))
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

// SweepMCP removes the configs of MCP servers that a process no longer running left, as one killed while its task ran:
// each holds the task's secrets in clear.
func (f Factory) SweepMCP() {
	files, _ := filepath.Glob(filepath.Join(f.Data, "mcp", "*.json"))
	for _, file := range files {
		pid, _, _ := strings.Cut(filepath.Base(file), "-")
		if n, err := strconv.Atoi(pid); err != nil || n != os.Getpid() && !proc.Alive(n) {
			_ = os.Remove(file)
		}
	}
}

// dropMCP removes the configs of MCP servers of the task, whatever process wrote them.
func dropMCP(data, id string) {
	files, _ := filepath.Glob(filepath.Join(data, "mcp", "*-"+id+".json"))
	for _, file := range files {
		_ = os.Remove(file)
	}
}
