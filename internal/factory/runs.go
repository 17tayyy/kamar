package factory

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/17tayyy/kamar/internal/config"
)

// The phases of a task's runs: what each run is for, which starts the name of its log.
const (
	RunPlan        = "plan"
	RunImplement   = "implement"
	RunVerify      = "verify"
	RunReview      = "review"
	RunLearn       = "learn"
	RunConsolidate = "learn-consolidate"
	RunDescribe    = "describe"
	RunNotes       = "notes"
	RunBrief       = "brief"
	RunDetect      = "detect"
)

// Steps are what a running task's round goes through, in order, as the board shows them: getting ready (its worktree
// and, when it has one, its plan), the agent at work, the gates, the agent trying its change, and the review.
var Steps = []string{StepSetup, StepWork, StepGates, StepTry, StepReview}

const (
	StepSetup  = "setup"
	StepWork   = "work"
	StepGates  = "gates"
	StepTry    = "try"
	StepReview = "review"
)

// RunKind is what a run of a phase is: the agent of kamar.yaml's agents block it runs as, the step of the board its
// task is on meanwhile, none for a run of no task, and whether it belongs to a round.
type RunKind struct {
	Agent   string
	Step    string
	InRound bool
}

// RunKinds has every run the factory makes, by its phase: it runs no other.
var RunKinds = map[string]RunKind{
	RunPlan:        {Agent: config.AgentPlan, Step: StepSetup},
	RunImplement:   {Agent: config.AgentTask, Step: StepWork, InRound: true},
	RunVerify:      {Agent: config.AgentTrial, Step: StepTry, InRound: true},
	RunReview:      {Agent: config.AgentReviewer, Step: StepReview, InRound: true},
	RunLearn:       {Agent: config.AgentLearn, Step: StepReview},
	RunConsolidate: {Agent: config.AgentLearn, Step: StepReview},
	RunDescribe:    {Agent: config.AgentLearn, Step: StepReview},
	RunNotes:       {Agent: config.AgentNotes, Step: StepReview},
	RunBrief:       {Agent: config.AgentBriefs},
	RunDetect:      {Agent: config.AgentStrange},
}

// runName is the name of a run of a phase, and of its log: implement-2, implement-2-3 when the agent went on in its
// second round, plan-1-paths, learn and so on.
func runName(phase string, more ...any) string {
	for _, m := range more {
		phase += "-" + fmt.Sprint(m)
	}
	return phase
}

// RunOf reads a run's name back: its phase, what a run of it is, and the task's round it is in, 0 outside the rounds.
// It is false for a name the factory gives no run.
func RunOf(name string) (phase string, kind RunKind, round int, ok bool) {
	if kind, ok = RunKinds[name]; ok {
		return name, kind, 0, true
	}
	phase, rest, _ := strings.Cut(name, "-")
	kind, ok = RunKinds[phase]
	if ok && kind.InRound {
		n, _, _ := strings.Cut(rest, "-")
		round, _ = strconv.Atoi(n)
	}
	return phase, kind, round, ok
}
