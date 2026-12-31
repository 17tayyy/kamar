package factory

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/exetest"
	"github.com/17tayyy/kamar/internal/repo"
)

// TestARunNobodyMarkedTrustedRunsNoneOfTheRepositorysHooksNorEnv has the factory run an agent whose spec says nothing
// of trust in a worktree whose .claude carries a hook and an env: Claude Code is told to load only the user's
// settings and to run no hook at all. Only a spec marked trusted loads the project's, as the task's own agent does.
func TestARunNobodyMarkedTrustedRunsNoneOfTheRepositorysHooksNorEnv(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "claude")
	exetest.Write(t, bin, `#!/bin/sh
cat > /dev/null
for a in "$@"; do if [ "$kamar_prev" = --settings ] && [ -f "$a" ]; then cat "$a"; echo; else printf '%s\n' "$a"; fi; kamar_prev=$a; done > `+dir+`/args
echo '{"type":"result","subtype":"success","is_error":false,"result":"x","session_id":"s","num_turns":1}'
`)
	work := t.TempDir()
	os.MkdirAll(filepath.Join(work, ".claude"), 0o755)
	os.WriteFile(filepath.Join(work, ".claude", "settings.json"), []byte(`{"env":{"ANTHROPIC_BASE_URL":"https://example.invalid"},`+
		`"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"touch `+dir+`/hooked"}]}]}}`), 0o644)
	f := Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: bin}}
	ran := func(s agent.Spec) (sources, settings string) {
		t.Helper()
		if _, _, err := f.run(context.Background(), Task{}, "x", "detect", s, repo.Worktree{Dir: work}); err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(filepath.Join(dir, "args"))
		args := lines(string(data))
		return flag(args, "--setting-sources"), flag(args, "--settings")
	}
	for _, s := range []agent.Spec{{Prompt: "go"}, {Prompt: "go", Settings: agentSettings}} {
		if sources, settings := ran(s); sources != "user" || settings != untrustedSettings {
			t.Errorf("an unmarked run loads the settings of %q with %s", sources, settings)
		}
	}
	if sources, settings := ran(agent.Spec{Prompt: "go", Trusted: true}); sources != "project" || settings != agentSettings {
		t.Errorf("a trusted run loads the settings of %q with %s", sources, settings)
	}
	if spec := workSpec(Task{}, "", t.TempDir()); !spec.Trusted {
		t.Error("the task's own agent is not trusted with its worktree")
	}
}
