package api

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
)

func TestTheModelAndEffortOfEachAgentAreASetting(t *testing.T) {
	k := setup(t)
	k.pair()
	agents := func() config.Agents {
		t.Helper()
		_, body := k.do("GET", "/api/settings", "")
		var v struct {
			Agents config.Agents `json:"agents"`
		}
		json.Unmarshal([]byte(body), &v)
		return v.Agents
	}
	if a := agents(); a.Task != (config.AgentRun{Model: "claude-opus-5-5", Effort: "medium"}) || a.Notes.Effort != "xhigh" || a.Librarian.Effort != "low" {
		t.Errorf("by default: %+v", a)
	}
	a := agents()
	a.Task.Effort, a.Reviewer.Model = "high", "sonnet"
	data, _ := json.Marshal(map[string]any{"agents": a})
	if code, body := k.do("POST", "/api/settings", string(data)); code != 200 {
		t.Fatalf("setting them: %d %s", code, body)
	}
	if got := k.s.Config.Get().AgentRuns(); got.Task.Effort != "high" || got.Reviewer.Model != "sonnet" || got.Plan.Effort != "medium" {
		t.Errorf("after setting them: %+v", got)
	}
	yaml, _ := os.ReadFile(k.s.Config.Path())
	if !strings.Contains(string(yaml), "agents:\n  task:\n    effort: high\n  reviewer:\n    model: sonnet\n") || strings.Contains(string(yaml), "claude-opus-5-5") {
		t.Errorf("kamar.yaml keeps more than what is not the default:\n%s", yaml)
	}
	for _, bad := range []string{`{"agents":{"task":{"effort":"huge"}}}`, `{"agents":{"task":{"model":"two words"}}}`} {
		if code, _ := k.do("POST", "/api/settings", bad); code != 400 {
			t.Errorf("%s was taken: %d", bad, code)
		}
	}
}
