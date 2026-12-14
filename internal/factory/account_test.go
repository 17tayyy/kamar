package factory

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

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
