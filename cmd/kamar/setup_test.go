package main

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/wong/memory/hook"

	"github.com/17tayyy/kamar/plugin"
)

// setupFiles reads every file under dir, by its path from dir.
func setupFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		rel, _ := filepath.Rel(dir, p)
		files[filepath.ToSlash(rel)] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func writeFile(t *testing.T, file, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func runSetup(t *testing.T, home, agent string, remove bool) *agentSetup {
	t.Helper()
	s := &agentSetup{home: home, kamar: "/opt/kamar/bin/kamar", brain: filepath.Join(home, ".wong"), remove: remove}
	if err := s.run(agent); err != nil {
		t.Fatal(err)
	}
	return s
}

func jsonOf(t *testing.T, data string) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal([]byte(data), &v); err != nil {
		t.Fatalf("%v in %s", err, data)
	}
	return v
}

// checkRoundTrip runs setup twice, checks the second changes nothing, then removes it and checks the user's files
// are as they were.
func checkRoundTrip(t *testing.T, home, agent string, check func(files map[string]string)) {
	t.Helper()
	before := setupFiles(t, home)
	runSetup(t, home, agent, false)
	first := setupFiles(t, home)
	check(first)
	if again := runSetup(t, home, agent, false); len(again.changed) > 0 {
		t.Errorf("a second setup changed %v", again.changed)
	}
	if second := setupFiles(t, home); !equalFiles(first, second) {
		t.Error("a second setup changed the files")
	}
	runSetup(t, home, agent, true)
	after := setupFiles(t, home)
	for name, data := range before {
		if after[name] != data {
			t.Errorf("--remove left %s as\n%s\nnot\n%s", name, after[name], data)
		}
	}
	for name := range after {
		if _, ok := before[name]; !ok {
			t.Errorf("--remove left %s", name)
		}
	}
	if again := runSetup(t, home, agent, true); len(again.changed) > 0 {
		t.Errorf("a second --remove changed %v", again.changed)
	}
}

func equalFiles(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func TestSetupCodex(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", "")
	writeFile(t, filepath.Join(home, ".codex", "config.toml"), "model = \"gpt-5\"\n\n[mcp_servers.docs]\ncommand = \"docs-server\"\n")
	writeFile(t, filepath.Join(home, ".codex", "hooks.json"), `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"notify-start"}]}]}}`)
	writeFile(t, filepath.Join(home, ".agents", "skills", "correct", "SKILL.md"), "the user's own skill\n")
	checkRoundTrip(t, home, "codex", func(files map[string]string) {
		config := files[".codex/config.toml"]
		for _, want := range []string{"model = \"gpt-5\"", "[mcp_servers.docs]", "[mcp_servers.kamar]\ncommand = \"/opt/kamar/bin/kamar\"\nargs = [\"mcp\"]\n"} {
			if !strings.Contains(config, want) {
				t.Errorf("config.toml lacks %q:\n%s", want, config)
			}
		}
		hooks := files[".codex/hooks.json"]
		for _, want := range []string{"notify-start", "/opt/kamar/bin/kamar hook session-start --agent codex", "/opt/kamar/bin/kamar hook session-end --agent codex",
			"/opt/kamar/bin/kamar hook pre-tool-use --agent codex", "/opt/kamar/bin/kamar hook post-tool-use --agent codex"} {
			if !strings.Contains(hooks, want) {
				t.Errorf("hooks.json lacks %q:\n%s", want, hooks)
			}
		}
		if files[".agents/skills/correct/SKILL.md"] != "the user's own skill\n" {
			t.Error("setup overwrote the user's skill")
		}
		if files[".agents/skills/maintain-brain/SKILL.md"] == "" || files[".agents/skills/maintain-brain/.kamar"] == "" {
			t.Errorf("setup did not write kamar's skills: %v", files)
		}
	})
}

func TestSetupCursor(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".cursor", "mcp.json"), `{"mcpServers":{"docs":{"command":"docs-server"}}}`)
	writeFile(t, filepath.Join(home, ".cursor", "hooks.json"), "{\n    \"version\": 1,\n    \"hooks\": {\n        \"preToolUse\": [\n            {\"command\": \"guard.sh\", \"matcher\": \"Shell\", \"timeout\": 2.5}\n        ]\n    }\n}\n")
	checkRoundTrip(t, home, "cursor", func(files map[string]string) {
		mcp := jsonOf(t, files[".cursor/mcp.json"])["mcpServers"].(map[string]any)
		if mcp["docs"] == nil || mcp["kamar"] == nil {
			t.Errorf("mcp.json holds %v", mcp)
		}
		hooks := jsonOf(t, files[".cursor/hooks.json"])["hooks"].(map[string]any)
		pre := hooks["preToolUse"].([]any)
		if len(pre) != 2 || pre[0].(map[string]any)["command"] != "guard.sh" ||
			pre[1].(map[string]any)["command"] != "/opt/kamar/bin/kamar hook pre-tool-use --agent cursor" {
			t.Errorf("preToolUse holds %v", pre)
		}
		for _, event := range []string{"sessionStart", "sessionEnd", "postToolUse"} {
			if len(hooks[event].([]any)) != 1 {
				t.Errorf("%s holds %v", event, hooks[event])
			}
		}
		if files[".cursor/skills/strange/SKILL.md"] == "" {
			t.Error("setup did not write kamar's skills")
		}
	})
}

func TestSetupOpenCode(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", "")
	writeFile(t, filepath.Join(home, ".config", "opencode", "opencode.json"),
		"{\n\t\"$schema\": \"https://opencode.ai/config.json\",\n\t\"model\": \"some/model\",\n\t\"mcp\": {\"docs\": {\"type\": \"local\", \"command\": [\"docs-server\"]}}\n}\n")
	writeFile(t, filepath.Join(home, ".config", "opencode", "plugins", "other.js"), "export default {}\n")
	checkRoundTrip(t, home, "opencode", func(files map[string]string) {
		config := jsonOf(t, files[".config/opencode/opencode.json"])
		mcp := config["mcp"].(map[string]any)
		kamar, _ := mcp["kamar"].(map[string]any)
		if mcp["docs"] == nil || config["model"] != "some/model" || kamar["type"] != "local" {
			t.Errorf("opencode.json holds %v", config)
		}
		js := files[".config/opencode/plugins/kamar.js"]
		if !strings.Contains(js, `const kamar = "/opt/kamar/bin/kamar"`) || strings.Contains(js, "__KAMAR__") || strings.Contains(js, "__BRAIN__") {
			t.Errorf("kamar.js is\n%s", js)
		}
		if files[".config/opencode/skills/maintain-brain/SKILL.md"] == "" {
			t.Error("setup did not write kamar's skills")
		}
	})
}

func TestSetupFromNothing(t *testing.T) {
	for _, agent := range []string{"codex", "cursor", "opencode"} {
		t.Run(agent, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("CODEX_HOME", "")
			t.Setenv("XDG_CONFIG_HOME", "")
			checkRoundTrip(t, home, agent, func(files map[string]string) {
				if len(files) == 0 {
					t.Error("setup wrote nothing")
				}
			})
		})
	}
}

func TestSetupUnknownAgent(t *testing.T) {
	s := &agentSetup{home: t.TempDir(), kamar: "kamar"}
	if err := s.run("other"); err == nil {
		t.Error("setup took an unknown agent")
	}
}

func TestSetupNamesCodexSkillAsInstalled(t *testing.T) {
	if got := agentSkill(hook.Codex, "kamar:maintain-brain"); got != "maintain-brain" {
		t.Errorf("Codex is told of %q", got)
	}
	if _, err := fs.Stat(plugin.Files, "skills/maintain-brain/SKILL.md"); err != nil {
		t.Errorf("setup installs no skill by that name: %v", err)
	}
	if got := agentSkill(hook.Claude, "kamar:maintain-brain"); got != "kamar:maintain-brain" {
		t.Errorf("Claude Code is told of %q", got)
	}
}
