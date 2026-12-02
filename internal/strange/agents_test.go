package strange

import (
	"context"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
)

func TestTheLibrarianRunsWithItsModelAndEffort(t *testing.T) {
	for _, c := range []struct {
		what          string
		cfg           config.Config
		model, effort string
	}{
		{"by default, as before", config.Config{}, "claude-opus-5-5", "low"},
		{"with strange.model, as before", config.Config{Strange: config.Strange{Model: "sonnet"}}, "sonnet", "low"},
		{"as the agents block says", config.Config{Strange: config.Strange{Model: "sonnet"}, Agents: config.Agents{Librarian: config.AgentRun{Model: "m-lib", Effort: "high"}}}, "m-lib", "high"},
	} {
		s, state := librarianFixture(t, c.cfg)
		say(t, state, "none", map[string]string{"x": "y"})
		var out map[string]string
		if err := s.ask(context.Background(), "Say x.", `{"type":"object"}`, &out); err != nil {
			t.Fatal(err)
		}
		args := readFile(t, state, "args-1")
		if !strings.Contains(args, "--model\n"+c.model+"\n") || !strings.Contains(args, "--effort\n"+c.effort+"\n") {
			t.Errorf("%s: the librarian's agent ran with:\n%s", c.what, args)
		}
	}
}

func TestTheAgentThatFixesNotesRunsWithItsModelAndEffort(t *testing.T) {
	for _, c := range []struct {
		what          string
		agents        config.Agents
		model, effort string
	}{
		{"by default, as before", config.Agents{}, "claude-opus-5-5", "medium"},
		{"as the agents block says", config.Agents{FixNotes: config.AgentRun{Model: "m-fix", Effort: "xhigh"}}, "m-fix", "xhigh"},
	} {
		s, state := keeper(t)
		cfg := s.Config.Get()
		cfg.Agents = c.agents
		s.Config = config.Fixed(cfg)
		ctx := context.Background()
		if _, err := s.CheckBrain(ctx); err != nil {
			t.Fatal(err)
		}
		answer(t, state, map[string]string{"verdict": "unsure", "summary": "no sé"})
		if _, looked, err := s.FixBrain(ctx, 5, ""); err != nil || looked != 1 {
			t.Fatalf("FixBrain looked at %d: %v", looked, err)
		}
		args := readFile(t, state, "args-1")
		if !strings.Contains(args, "--model\n"+c.model+"\n") || !strings.Contains(args, "--effort\n"+c.effort+"\n") {
			t.Errorf("%s: the agent that fixes notes ran with:\n%s", c.what, args)
		}
	}
}
