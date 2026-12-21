package factory

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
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
	if len(t.MCP) == 0 && f.Kamar == "" && len(t.userMCP) == 0 {
		return "", nil
	}
	servers := map[string]any{}
	for name, s := range t.userMCP {
		servers[name] = s
	}
	if f.Kamar != "" {
		// kamar's own, with the tools of the task's pages alone, for its agent to publish pages and read what the
		// user says of them.
		servers[kamarMCP] = map[string]any{"type": "stdio", "command": f.Kamar, "args": []string{"mcp", "--task", id},
			"env": f.kamarEnv()}
	}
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

// kamarEnv is what kamar's MCP server of a task's agent needs beyond the agent's clean environment to be this kamar:
// its data folder and the folders it reads its configuration and its brain from, when this process names them, so
// that it opens this kamar's store, or reaches this computer's server as kamar worker does, and not another.
func (f Factory) kamarEnv() map[string]string {
	env := map[string]string{}
	for _, k := range []string{"KAMAR_DATA", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "WONG_BRAIN"} {
		if v := os.Getenv(k); v != "" {
			env[k] = v
		}
	}
	if f.Data != "" {
		env["KAMAR_DATA"] = f.Data
	}
	return env
}

// kamarMCP is the name of kamar's own MCP server among those of a task's agent.
const kamarMCP = "kamar"

// pagesNote tells the task's agent it may publish pages, when it has kamar's MCP server.
const pagesNote = "\nTo show the user something better seen than read, such as a mockup, a chart or a report, publish it " +
	"as a page in kamar with the publish_page tool of kamar's MCP server: it gives back its address, which the task's " +
	"pull request links, and what the user comments on it reaches you as what they tell the task. Publish its next " +
	"version with the page's id; get_page_comments reads the comments.\n"

// mcpAllowed are the rules that let the task's agent use every tool of its MCP servers without asking, and the tools of
// its pages on kamar's when it has it.
func mcpAllowed(servers []config.MCPServer, kamar bool) []string {
	var out []string
	if kamar {
		out = append(out, "mcp__"+kamarMCP+"__publish_page", "mcp__"+kamarMCP+"__get_page_comments")
	}
	for _, m := range servers {
		out = append(out, "mcp__"+m.Name)
	}
	return out
}

// userMCPServers are the user's own MCP servers of those names, as their Claude Code config keeps them at the user's
// scope, in .claude.json of CLAUDE_CONFIG_DIR or of the home; a name it lacks is left out.
func userMCPServers(names []string) map[string]any {
	if len(names) == 0 {
		return nil
	}
	path := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), ".claude.json")
	if os.Getenv("CLAUDE_CONFIG_DIR") == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		path = filepath.Join(home, ".claude.json")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var cfg struct {
		Servers map[string]any `json:"mcpServers"`
	}
	if json.Unmarshal(data, &cfg) != nil {
		return nil
	}
	out := map[string]any{}
	for _, n := range names {
		if s, ok := cfg.Servers[n]; ok && n != kamarMCP {
			out[n] = s
		}
	}
	return out
}

// userMCPAllowed are the rules that let the agent use the tools of the user's MCP servers without asking.
func userMCPAllowed(servers map[string]any) []string {
	var out []string
	for name := range servers {
		out = append(out, "mcp__"+name)
	}
	slices.Sort(out)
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
