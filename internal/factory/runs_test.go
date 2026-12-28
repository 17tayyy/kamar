package factory

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/repo"
)

func TestTheNameOfEveryRunReadsBackAsWhatItIs(t *testing.T) {
	for phase, want := range RunKinds {
		names := map[string]int{runName(phase): 0}
		if want.InRound {
			names = map[string]int{runName(phase, 2): 2, runName(phase, 12, 3): 12}
		} else if phase == RunPlan {
			names = map[string]int{runName(phase, 1): 0, runName(phase, 2, "paths"): 0}
		}
		for name, round := range names {
			if got, kind, n, ok := RunOf(name); !ok || got != phase || kind != want || n != round {
				t.Errorf("%s reads as %s %+v of round %d, %v", name, got, kind, n, ok)
			}
		}
		if want.Agent == "" || want.Step != "" && !slices.Contains(Steps, want.Step) {
			t.Errorf("%s runs as %q on the step %q", phase, want.Agent, want.Step)
		}
	}
	if _, kind, _, _ := RunOf(runName(RunConsolidate)); kind.Agent != config.AgentLearn {
		t.Errorf("%s runs as %s", RunConsolidate, kind.Agent)
	}
}

func TestTheFactoryMakesNoRunItDoesNotKnow(t *testing.T) {
	f := Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: "false"}}
	for _, name := range []string{"polish-1", "", "implementing"} {
		if _, _, err := f.run(context.Background(), Task{}, "x", name, agent.Spec{Prompt: "go"}, repo.Worktree{Dir: t.TempDir()}); err == nil || !strings.Contains(err.Error(), "has no run") {
			t.Errorf("a run named %q: %v", name, err)
		}
	}
	if logs, _ := filepath.Glob(filepath.Join(f.Data, "runs", "x", "*")); len(logs) > 0 {
		t.Errorf("it left %v", logs)
	}
}

func TestTheAppShowsTheStepsOfTheFactory(t *testing.T) {
	for _, file := range []string{"../../ui/src/app/BoardBits.tsx", "../../ui/src/app/StateIcon.tsx"} {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if want := `const phases = ["` + strings.Join(Steps, `", "`) + `"] as const;`; !strings.Contains(string(src), want) {
			t.Errorf("%s does not have the steps of the factory: %s", file, want)
		}
	}
}
