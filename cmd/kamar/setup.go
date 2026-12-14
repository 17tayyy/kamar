package main

import (
	"bytes"
	"cmp"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/plugin"
)

//go:embed opencode.js
var openCodePlugin string

// skillMark marks a skill folder kamar wrote, so that it never overwrites or removes one of the user's.
const skillMark = ".kamar"

type agentHook struct {
	event, matcher, kind string
	timeout              int
}

var codexHooks = []agentHook{
	{"SessionStart", "", "session-start", 30},
	{"SessionEnd", "", "session-end", 10},
	{"PreToolUse", "^(apply_patch|Bash)$", "pre-tool-use", 5},
	{"PostToolUse", "^apply_patch$", "post-tool-use", 5},
}

var cursorHooks = []agentHook{
	{"sessionStart", "", "session-start", 30},
	{"sessionEnd", "", "session-end", 10},
	{"preToolUse", "^(Read|Write|Delete|Shell)$", "pre-tool-use", 5},
	{"postToolUse", "^Write$", "post-tool-use", 5},
}

// agentSetup is what kamar setup writes for an agent: the paths it changed.
type agentSetup struct {
	home, kamar, brain string
	remove             bool
	changed            []string
	skipped            []string
}

func newSetupCmd(home string) *cobra.Command {
	var agent string
	var remove bool
	cmd := &cobra.Command{
		Use:   "setup --agent codex|opencode|cursor",
		Short: "Set kamar up in Codex, OpenCode or Cursor: its MCP server, the brain's hooks and its skills",
		Long: "Set kamar up in Codex, OpenCode or Cursor: its MCP server (kamar mcp), the brain's hooks\n" +
			"(kamar hook --agent <agent>) and the skills of kamar's plugin, in the agent's user configuration.\n\n" +
			"codex     ~/.codex/config.toml, ~/.codex/hooks.json (CODEX_HOME moves both) and ~/.agents/skills\n" +
			"opencode  ~/.config/opencode/opencode.json, plugins/kamar.js and skills there (XDG_CONFIG_HOME moves it)\n" +
			"cursor    ~/.cursor/mcp.json, ~/.cursor/hooks.json and ~/.cursor/skills\n\n" +
			"It keeps every other entry, and running it again changes nothing. --remove takes out what it added.\n" +
			"Claude Code takes kamar from its plugin instead: kamar plugin install.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			kamar, err := os.Executable()
			if err != nil {
				return err
			}
			if resolved, err := filepath.EvalSymlinks(kamar); err == nil {
				kamar = resolved
			}
			brain, err := brainDir()
			if err != nil {
				return err
			}
			s := &agentSetup{home: home, kamar: kamar, brain: brain, remove: remove}
			if err := s.run(agent); err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			for _, p := range s.skipped {
				fmt.Fprintf(out, "left alone, not kamar's: %s\n", p)
			}
			switch {
			case len(s.changed) == 0:
				fmt.Fprintf(out, "%s is already as kamar setup leaves it\n", agent)
			default:
				for _, p := range s.changed {
					fmt.Fprintf(out, "changed %s\n", p)
				}
				if !remove {
					fmt.Fprintf(out, "New %s sessions pick kamar up.\n", agent)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&agent, "agent", "", "the agent: codex, opencode or cursor")
	cmd.Flags().BoolVar(&remove, "remove", false, "take out what kamar setup added")
	_ = cmd.MarkFlagRequired("agent")
	return cmd
}

func (s *agentSetup) run(agent string) error {
	switch agent {
	case "codex":
		dir := cmp.Or(os.Getenv("CODEX_HOME"), filepath.Join(s.home, ".codex"))
		return errors.Join(
			s.codexMCP(filepath.Join(dir, "config.toml")),
			s.editJSON(filepath.Join(dir, "hooks.json"), func(c map[string]any) error { return s.nestedHooks(c, "codex", codexHooks) }),
			s.skills(filepath.Join(s.home, ".agents", "skills")))
	case "cursor":
		dir := filepath.Join(s.home, ".cursor")
		return errors.Join(
			s.editJSON(filepath.Join(dir, "mcp.json"), func(c map[string]any) error {
				return s.setEntry(c, "mcpServers", map[string]any{"command": s.kamar, "args": []any{"mcp"}})
			}),
			s.editJSON(filepath.Join(dir, "hooks.json"), s.flatHooks),
			s.skills(filepath.Join(dir, "skills")))
	case "opencode":
		dir := filepath.Join(cmp.Or(os.Getenv("XDG_CONFIG_HOME"), filepath.Join(s.home, ".config")), "opencode")
		config := filepath.Join(dir, "opencode.json")
		if !fileExists(config) && fileExists(filepath.Join(dir, "opencode.jsonc")) {
			return fmt.Errorf("%s has comments kamar does not keep: add kamar's server to its mcp by hand, %q", filepath.Join(dir, "opencode.jsonc"),
				`"kamar": {"type": "local", "command": ["kamar", "mcp"]}`)
		}
		js := strings.NewReplacer(`"__KAMAR__"`, jsonString(s.kamar), `"__BRAIN__"`, jsonString(s.brain)).Replace(openCodePlugin)
		return errors.Join(
			s.editJSON(config, func(c map[string]any) error {
				return s.setEntry(c, "mcp", map[string]any{"type": "local", "command": []any{s.kamar, "mcp"}, "enabled": true})
			}),
			s.file(filepath.Join(dir, "plugins", "kamar.js"), js),
			s.skills(filepath.Join(dir, "skills")))
	}
	return fmt.Errorf("unknown agent %q: codex, opencode or cursor", agent)
}

// setEntry puts kamar's entry under key in a config, or takes it out with --remove.
func (s *agentSetup) setEntry(config map[string]any, key string, entry map[string]any) error {
	servers, ok := config[key].(map[string]any)
	if config[key] != nil && !ok {
		return fmt.Errorf("%s is not an object", key)
	}
	if s.remove {
		if servers != nil {
			delete(servers, "kamar")
			if len(servers) == 0 {
				delete(config, key)
			}
		}
		return nil
	}
	if servers == nil {
		servers = map[string]any{}
		config[key] = servers
	}
	servers["kamar"] = entry
	return nil
}

func (s *agentSetup) command(kind, agent string) string {
	exe := s.kamar
	if strings.ContainsAny(exe, " '\"") {
		exe = `"` + exe + `"`
	}
	return exe + " hook " + kind + " --agent " + agent
}

// ours says whether a hook's command is one kamar setup wrote for the agent.
func ours(command, agent string) bool {
	return strings.Contains(command, "kamar") && strings.Contains(command, " hook ") && strings.HasSuffix(command, " --agent "+agent)
}

// nestedHooks sets kamar's hooks in a hooks.json laid out as Claude Code's, which Codex reads.
func (s *agentSetup) nestedHooks(config map[string]any, agent string, wanted []agentHook) error {
	hooks, err := object(config, "hooks")
	if err != nil {
		return err
	}
	for _, h := range wanted {
		groups, ok := hooks[h.event].([]any)
		if hooks[h.event] != nil && !ok {
			return fmt.Errorf("hooks.%s is not a list", h.event)
		}
		groups = slices.DeleteFunc(groups, func(g any) bool {
			group, _ := g.(map[string]any)
			inner, _ := group["hooks"].([]any)
			kept := slices.DeleteFunc(slices.Clone(inner), func(e any) bool {
				entry, _ := e.(map[string]any)
				c, _ := entry["command"].(string)
				return ours(c, agent)
			})
			if len(kept) == len(inner) {
				return false
			}
			group["hooks"] = kept
			return len(kept) == 0
		})
		if !s.remove {
			group := map[string]any{"hooks": []any{map[string]any{"type": "command", "command": s.command(h.kind, agent), "timeout": h.timeout}}}
			if h.matcher != "" {
				group["matcher"] = h.matcher
			}
			groups = append(groups, group)
		}
		setList(hooks, h.event, groups)
	}
	if len(hooks) == 0 {
		delete(config, "hooks")
	}
	return nil
}

// flatHooks sets kamar's hooks in Cursor's hooks.json.
func (s *agentSetup) flatHooks(config map[string]any) error {
	hooks, err := object(config, "hooks")
	if err != nil {
		return err
	}
	for _, h := range cursorHooks {
		list, ok := hooks[h.event].([]any)
		if hooks[h.event] != nil && !ok {
			return fmt.Errorf("hooks.%s is not a list", h.event)
		}
		list = slices.DeleteFunc(list, func(e any) bool {
			entry, _ := e.(map[string]any)
			c, _ := entry["command"].(string)
			return ours(c, "cursor")
		})
		if !s.remove {
			entry := map[string]any{"command": s.command(h.kind, "cursor"), "timeout": h.timeout}
			if h.matcher != "" {
				entry["matcher"] = h.matcher
			}
			list = append(list, entry)
		}
		setList(hooks, h.event, list)
	}
	if len(hooks) == 0 {
		delete(config, "hooks")
		if len(config) == 1 && config["version"] != nil {
			delete(config, "version")
		}
	} else if config["version"] == nil {
		config["version"] = 1
	}
	return nil
}

func object(config map[string]any, key string) (map[string]any, error) {
	if config[key] == nil {
		config[key] = map[string]any{}
	}
	o, ok := config[key].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s is not an object", key)
	}
	return o, nil
}

func setList(o map[string]any, key string, list []any) {
	if len(list) == 0 {
		delete(o, key)
		return
	}
	o[key] = list
}

// editJSON changes a JSON config in place, writing it only when it changed and deleting it when kamar's entries were all it held.
func (s *agentSetup) editJSON(file string, edit func(map[string]any) error) error {
	data, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	existed := err == nil
	config := map[string]any{}
	if len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, &config); err != nil {
			return fmt.Errorf("%s does not parse as JSON: %w", file, err)
		}
	}
	if err := edit(config); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	if len(config) == 0 {
		if existed && s.remove && len(bytes.TrimSpace(data)) > 0 {
			s.changed = append(s.changed, file)
			return os.Remove(file)
		}
		return nil
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(config); err != nil {
		return err
	}
	if bytes.Equal(buf.Bytes(), data) {
		return nil
	}
	if existed {
		var before any
		_ = json.Unmarshal(data, &before)
		var after any
		_ = json.Unmarshal(buf.Bytes(), &after)
		if jsonEqual(before, after) {
			return nil
		}
	}
	return s.write(file, buf.Bytes())
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}

func jsonString(v string) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func (s *agentSetup) write(file string, data []byte) error {
	if old, err := os.ReadFile(file); err == nil && bytes.Equal(old, data) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	s.changed = append(s.changed, file)
	return os.WriteFile(file, data, 0o644)
}

// file writes a file that is kamar's alone, or deletes it with --remove.
func (s *agentSetup) file(file, data string) error {
	if !s.remove {
		return s.write(file, []byte(data))
	}
	if !fileExists(file) {
		return nil
	}
	s.changed = append(s.changed, file)
	return os.Remove(file)
}

// codexMCP sets the [mcp_servers.kamar] table of Codex's config.toml, keeping the rest of the file as it is.
func (s *agentSetup) codexMCP(file string) error {
	data, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	text := withoutTable(string(data), "mcp_servers.kamar")
	if !s.remove {
		block := fmt.Sprintf("[mcp_servers.kamar]\ncommand = %s\nargs = [\"mcp\"]\n", jsonString(s.kamar))
		switch {
		case text == "":
		case strings.HasSuffix(text, "\n\n"):
		case strings.HasSuffix(text, "\n"):
			text += "\n"
		default:
			text += "\n\n"
		}
		text += block
	}
	if text == string(data) {
		return nil
	}
	if text == "" && s.remove {
		s.changed = append(s.changed, file)
		return os.Remove(file)
	}
	return s.write(file, []byte(text))
}

// withoutTable takes a TOML table, and its subtables, out of a file, with the blank lines before it.
func withoutTable(text, name string) string {
	var out []string
	skipping := false
	for line := range strings.Lines(text) {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			header := strings.Trim(strings.SplitN(trimmed, "#", 2)[0], "[] \t")
			skipping = header == name || strings.HasPrefix(header, name+".")
			if skipping {
				for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
					out = out[:len(out)-1]
				}
			}
		}
		if !skipping {
			out = append(out, line)
		}
	}
	result := strings.Join(out, "")
	if strings.TrimSpace(result) == "" {
		return ""
	}
	return strings.TrimRight(result, "\n") + "\n"
}

// skills writes the skills of kamar's plugin to the folder an agent reads them from, each with kamar's mark, and leaves
// alone a folder of the same name that has no mark.
func (s *agentSetup) skills(dir string) error {
	names, err := fs.ReadDir(plugin.Files, "skills")
	if err != nil {
		return err
	}
	for _, n := range names {
		if !n.IsDir() {
			continue
		}
		target := filepath.Join(dir, n.Name())
		mine := fileExists(filepath.Join(target, skillMark))
		if fileExists(target) && !mine {
			s.skipped = append(s.skipped, target)
			continue
		}
		if s.remove {
			if mine {
				s.changed = append(s.changed, target)
				if err := os.RemoveAll(target); err != nil {
					return err
				}
			}
			continue
		}
		before := len(s.changed)
		root := path.Join("skills", n.Name())
		err := fs.WalkDir(plugin.Files, root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := fs.ReadFile(plugin.Files, p)
			if err != nil {
				return err
			}
			rel := strings.TrimPrefix(p, root+"/")
			return s.write(filepath.Join(target, filepath.FromSlash(rel)), data)
		})
		if err != nil {
			return err
		}
		if err := s.write(filepath.Join(target, skillMark), []byte("Written by kamar setup, which updates and removes this skill.\n")); err != nil {
			return err
		}
		if len(s.changed) > before {
			s.changed = append(s.changed[:before], target)
		}
	}
	return nil
}
