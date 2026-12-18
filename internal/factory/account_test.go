package factory

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/gates"
)

func TestTheAgentsClaudeNeverGetsASecretThatWouldChangeItsAccount(t *testing.T) {
	t.Setenv("ANTHROPIC_BASE_URL", "https://proxy.example.com")
	src := source(t)
	fk := newFake(t)
	fk.set(t, "implementer", `env > "`+filepath.Join(fk.state, "agent-env")+`"
echo change >> work.txt && git add work.txt && git commit --quiet -m work`)
	gateEnv := filepath.Join(fk.state, "gate-env")
	r, err := fk.factory(t, false).Run(context.Background(), Task{Source: src, Text: "Add work.txt",
		Gates:   []gates.Gate{{Name: "env", Command: "env > " + gateEnv}},
		Secrets: map[string]string{"ANTHROPIC_API_KEY": "sk-ant-api-123", "CLAUDE_CODE_USE_BEDROCK": "1", "STRIPE_KEY": "sk-live-456"}})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Done() {
		t.Fatalf("report = %+v", r)
	}
	agent, gate := fk.get(t, "agent-env"), fk.get(t, "gate-env")
	if strings.Contains(agent, "ANTHROPIC_") || strings.Contains(agent, "CLAUDE_CODE_USE_BEDROCK") || !strings.Contains(agent, "STRIPE_KEY=sk-live-456\n") {
		t.Errorf("the agent's claude got:\n%s", agent)
	}
	if !strings.Contains(gate, "ANTHROPIC_API_KEY=sk-ant-api-123\n") || !strings.Contains(gate, "CLAUDE_CODE_USE_BEDROCK=1\n") ||
		!strings.Contains(gate, "STRIPE_KEY=sk-live-456\n") || strings.Contains(gate, "ANTHROPIC_BASE_URL") {
		t.Errorf("the gate got:\n%s", gate)
	}
	if prompt := fk.get(t, "prompt-1"); !strings.Contains(prompt, "by name: STRIPE_KEY.") {
		t.Errorf("the agent is told of secrets it does not get:\n%s", prompt)
	}
}

// TestTheNextRoundRunsWithTheAccountChosenWhileTheTaskRan has the tasks move to another account while the first round's
// reviewer judges: the round in flight ends with the account it started with, and the next one runs with the new one and
// goes on in the session the implementer had, as Claude Code finds it only in the folder of the account it runs with.
func TestTheNextRoundRunsWithTheAccountChosenWhileTheTaskRan(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", first)
	fk := newFake(t)
	fk.set(t, "verdict-1", "major")
	// The claude the factory runs keeps the folder of each call's account and, as Claude Code, fails to go on in a
	// session that is not in it, and keeps the implementer's session there.
	inner := fk.bin
	fk.bin = filepath.Join(t.TempDir(), "claude")
	wrapper := `#!/bin/sh
S="` + fk.state + `"
echo "$CLAUDE_CONFIG_DIR" >> "$S/accounts"
prev=""; for a in "$@"; do
	if [ "$prev" = "--resume" ] && ! ls "$CLAUDE_CONFIG_DIR"/projects/*/"$a".jsonl >/dev/null 2>&1; then
		echo "No conversation found with session ID: $a" >&2; exit 1
	fi
	prev=$a
done
"` + inner + `" "$@"; code=$?
case " $* " in *" --json-schema "*) ;; *) mkdir -p "$CLAUDE_CONFIG_DIR/projects/p" && echo "{}" >> "$CLAUDE_CONFIG_DIR/projects/p/impl-1.jsonl" ;; esac
exit $code
`
	if err := os.WriteFile(fk.bin, []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	moved := false
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt",
		OnEvent: func(e agent.Event) {
			if e.Type == "result" && bytes.Contains(e.Raw, []byte(`"session_id":"rev-`)) && !moved {
				moved = true
				if _, err := account.UseForTasks(second); err != nil {
					t.Error(err)
				}
			}
		}})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Done() || len(r.Rounds) != 2 {
		t.Fatalf("report = %+v", r)
	}
	// The first round, its implementer and its reviewer, on the account it started with; the rest, on the new one.
	got := strings.Fields(fk.get(t, "accounts"))
	if len(got) < 4 || got[0] != first || got[1] != first || slices.ContainsFunc(got[2:], func(a string) bool { return a != second }) {
		t.Errorf("the runs went with the accounts %v, not %s twice and %s from then on", got, first, second)
	}
	if args := fk.get(t, "args-3"); !strings.Contains(args, "--resume\nimpl-1\n") {
		t.Errorf("the second round did not go on in the implementer's session:\n%s", args)
	}
}
