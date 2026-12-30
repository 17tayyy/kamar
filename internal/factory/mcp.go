package factory

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/proc"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/secretproxy"
)

// mcpMissing is the first secret the task's MCP servers name that its repository lacks, and the question that asks
// for it, or nothing when it has them all.
func mcpMissing(t Task) (name, question string) {
	for _, m := range t.MCP {
		if _, err := m.Resolved(t.given()); err != nil {
			var miss *config.MissingSecret
			if errors.As(err, &miss) {
				return miss.Name, reason.MCPSecret.Text("server", miss.Server)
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
			"env": f.kamarEnv(t.proxy != nil)}
	}
	for _, m := range t.MCP {
		s, err := m.Resolved(t.given())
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
// that it opens this kamar's store, or reaches this computer's server as kamar worker does, and not another. With
// proxied, it is off the proxy of the task.
func (f Factory) kamarEnv(proxied bool) map[string]string {
	env := map[string]string{}
	if proxied {
		env = secretproxy.Direct()
	}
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
// scope: those of their own sessions, or else those of the account the tasks run with. A name neither has is left out.
func userMCPServers(names []string) map[string]any {
	out := map[string]any{}
	for _, dir := range []string{proc.UserClaudeConfig(), proc.TasksClaudeConfig()} {
		if len(names) == 0 {
			break
		}
		data, err := os.ReadFile(proc.ClaudeJSON(dir))
		if err != nil {
			continue
		}
		var cfg struct {
			Servers map[string]any `json:"mcpServers"`
		}
		if json.Unmarshal(data, &cfg) != nil {
			continue
		}
		for _, n := range names {
			if s, ok := cfg.Servers[n]; ok && out[n] == nil && n != kamarMCP {
				out[n] = s
			}
		}
	}
	return out
}

// userMCPSecrets are the values the user's MCP servers carry in their environment and their headers, each by the name
// of its server and its own, which nothing a run writes may show.
func userMCPSecrets(servers map[string]any) map[string]string {
	out := map[string]string{}
	for server, s := range servers {
		fields, _ := s.(map[string]any)
		for _, field := range []string{"env", "headers"} {
			values, _ := fields[field].(map[string]any)
			for name, v := range values {
				value, _ := v.(string)
				// The key of a header such as Authorization goes after its scheme, and is written without it too.
				if scheme, key, ok := strings.Cut(value, " "); ok && field == "headers" && !strings.Contains(key, " ") && scheme != "" {
					value = key
				}
				if keyName.MatchString(name) || !plainValue.MatchString(value) {
					out[server+"."+name] = value
				}
			}
		}
	}
	return out
}

var (
	keyName = regexp.MustCompile(`(?i)key|token|secret|pass|auth|cred|cookie`)
	// plainValue is a word, a path or an address with no digits, such as production or application/json: hiding it would
	// hide ordinary text of the logs.
	plainValue = regexp.MustCompile(`^([A-Za-z_.:/-]*|~?/[\w./-]*)$`)
)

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
