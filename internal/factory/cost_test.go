package factory

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
)

func round6(usd float64) float64 { return math.Round(usd*1e6) / 1e6 }

func inSession(session string, usd float64) agent.Result {
	return agent.Result{Subtype: "success", SessionID: session, CostUSD: usd}
}

// The runs of task 25bff784, all in the agent's session e3159ea6, each with its total_cost_usd.
func TestEachRunOfASessionCostsWhatItAddsToIt(t *testing.T) {
	r := Report{Rounds: []Round{
		{Number: 1, Agent: inSession("e3159ea6", 0.63), Trial: ptrTo(inSession("e3159ea6", 1.12)), Review: &Review{Agent: inSession("rev-1", 0.4)}},
		{Number: 2, Agent: inSession("e3159ea6", 1.23), Trial: ptrTo(inSession("e3159ea6", 1.44)), Review: &Review{Agent: inSession("rev-2", 0.3)}},
		{Number: 3, Agent: inSession("e3159ea6", 1.55), Trial: ptrTo(inSession("e3159ea6", 1.74)), Review: &Review{Agent: inSession("rev-3", 0.2)}},
	}, Learn: ptrTo(inSession("e3159ea6", 1.80))}
	spent := Spent(&r)
	runs := []struct {
		name string
		res  *agent.Result
		want float64
	}{
		{"implement-1", &r.Rounds[0].Agent, 0.63}, {"verify-1", r.Rounds[0].Trial, 0.49}, {"review-1", &r.Rounds[0].Review.Agent, 0.4},
		{"implement-2", &r.Rounds[1].Agent, 0.11}, {"verify-2", r.Rounds[1].Trial, 0.21}, {"review-2", &r.Rounds[1].Review.Agent, 0.3},
		{"implement-3", &r.Rounds[2].Agent, 0.11}, {"verify-3", r.Rounds[2].Trial, 0.19}, {"review-3", &r.Rounds[2].Review.Agent, 0.2},
		{"learn", r.Learn, 0.06},
	}
	agentTotal := 0.0
	for _, run := range runs {
		got := round6(spent[run.res])
		t.Logf("%-12s total_cost_usd %.2f  costs %.2f", run.name, run.res.CostUSD, got)
		if got != run.want {
			t.Errorf("%s costs $%v, want $%v", run.name, got, run.want)
		}
		if run.res.SessionID == "e3159ea6" {
			agentTotal += got
		}
	}
	if round6(agentTotal) != 1.80 {
		t.Errorf("the agent's session costs $%v in all, want $1.80", round6(agentTotal))
	}
	t.Logf("the agent's session: $%.2f in all", agentTotal)
}

func TestAReviewerStartsItsOwnSessionAndCostsItsWhole(t *testing.T) {
	r := Report{Rounds: []Round{
		{Number: 1, Agent: inSession("s", 1), Review: &Review{Agent: inSession("rev-1", 0.4)}},
		{Number: 2, Agent: inSession("s", 1.5), Review: &Review{Agent: inSession("rev-2", 0.35)}},
	}}
	spent := Spent(&r)
	for i, want := range []float64{0.4, 0.35} {
		a := &r.Rounds[i].Review.Agent
		t.Logf("review-%d total_cost_usd %.2f  costs %.2f", i+1, a.CostUSD, spent[a])
		if spent[a] != want {
			t.Errorf("review %d costs $%v, want $%v", i+1, spent[a], want)
		}
	}
	if spent[&r.Rounds[1].Agent] != 0.5 {
		t.Errorf("round 2's agent costs $%v", spent[&r.Rounds[1].Agent])
	}
}

func TestARunWithoutResultCostsNothingAndOneWithoutSessionWhatItSays(t *testing.T) {
	r := Report{Rounds: []Round{
		{Number: 1, Cut: true, Agent: agent.Result{SessionID: "s"}},
		{Number: 2, Agent: inSession("s", 0.7)},
		{Number: 3, Agent: agent.Result{Subtype: "error_max_turns", SessionID: "s", CostUSD: 0.7}},
		{Number: 4, Agent: agent.Result{Subtype: "success", CostUSD: 0.3}},
		{Number: 5, Agent: agent.Result{Subtype: "success", CostUSD: 0.3}},
	}}
	spent := Spent(&r)
	for i, want := range []float64{0, 0.7, 0, 0.3, 0.3} {
		if got := spent[&r.Rounds[i].Agent]; got != want {
			t.Errorf("round %d costs $%v, want $%v", i+1, got, want)
		}
	}
}

// A report kept before kamar told runs apart is read as it is: its costs are the session's, in order.
func TestAReportOfBeforeIsCorrectedWhenRead(t *testing.T) {
	old := []byte(`{"ID":"25bff784","Rounds":[` +
		`{"Number":1,"Agent":{"SessionID":"e3159ea6","Subtype":"success","CostUSD":0.63},"Tried":true,"Trial":{"SessionID":"e3159ea6","Subtype":"success","CostUSD":1.12},` +
		`"Review":{"summary":"No.","findings":[],"Agent":{"SessionID":"r1","Subtype":"success","CostUSD":0.4}}},` +
		`{"Number":2,"Agent":{"SessionID":"e3159ea6","Subtype":"success","CostUSD":1.23},"Tried":true,"Trial":{"SessionID":"e3159ea6","Subtype":"success","CostUSD":1.44}}],` +
		`"Learn":{"SessionID":"e3159ea6","Subtype":"success","CostUSD":1.8}}`)
	var r Report
	if err := json.Unmarshal(old, &r); err != nil {
		t.Fatal(err)
	}
	spent := Spent(&r)
	sum, kept := 0.0, 0.0
	for _, res := range []*agent.Result{&r.Rounds[0].Agent, r.Rounds[0].Trial, &r.Rounds[1].Agent, r.Rounds[1].Trial, r.Learn} {
		sum += spent[res]
		kept += res.CostUSD
	}
	t.Logf("the agent's runs as kept add up to $%.2f; read as what each adds, $%.2f", kept, sum)
	if round6(sum) != 1.8 || round6(spent[r.Learn]) != 0.36 || spent[&r.Rounds[0].Review.Agent] != 0.4 {
		t.Errorf("read, the agent's runs cost $%v, the learning $%v", sum, spent[r.Learn])
	}
}

// keepsSession is a claude that, like Claude Code going on with --resume, keeps its session and reports what the whole
// session cost: its first call runs out of turns after changing work.txt, its second finishes, and asked for the pull
// request's title and description it gives them.
func keepsSession(t *testing.T) fake {
	t.Helper()
	state := t.TempDir()
	bin := filepath.Join(t.TempDir(), "claude")
	script := `#!/bin/sh
S="` + state + `"
n=$(( $(cat "$S/count" 2>/dev/null || echo 0) + 1 )); echo $n > "$S/count"
` + takePrompt(`"$S/prompt-$n"`) + `
echo '{"type":"system","subtype":"init","session_id":"same"}'
if grep -q "write the pull request's description" "$S/prompt-$n"; then
	echo '{"type":"result","subtype":"success","is_error":false,"result":"TITLE: Add work.txt\nDESCRIPTION\nAdds work.txt.\nEND DESCRIPTION","session_id":"same","num_turns":1,"total_cost_usd":0.8}'
elif [ $n = 1 ]; then echo "stretch" >> work.txt
	echo '{"type":"result","subtype":"error_max_turns","is_error":true,"result":"","session_id":"same","num_turns":5,"total_cost_usd":0.5,"usage":{"input_tokens":10,"output_tokens":100,"cache_creation_input_tokens":1000,"cache_read_input_tokens":20000}}'
else echo "done" >> work.txt && git add work.txt && git commit --quiet -m work
	echo '{"type":"result","subtype":"success","is_error":false,"result":"Did it.","session_id":"same","num_turns":2,"total_cost_usd":0.75,"usage":{"input_tokens":5,"output_tokens":50,"cache_creation_input_tokens":500,"cache_read_input_tokens":10000}}'
fi
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return fake{bin: bin, state: state}
}

func TestGoingOnInTheSameSessionIsNotCountedTwice(t *testing.T) {
	fk := keepsSession(t)
	f := fk.stretchFactory(t, Limits{MaxTurns: 5})
	r, err := f.Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
	if err != nil {
		t.Fatal(err)
	}
	a := r.Rounds[0].Agent
	t.Logf("implement-1 total_cost_usd 0.50, implement-1-2 total_cost_usd 0.75: the round's agent keeps $%.2f and costs $%.2f",
		a.CostUSD, Spent(&r)[&r.Rounds[0].Agent])
	if fk.get(t, "count") != "3\n" || a.CostUSD != 0.75 || Spent(&r)[&r.Rounds[0].Agent] != 0.75 ||
		a.Tokens != (agent.Tokens{Input: 15, Output: 150, CacheWrite: 1500, CacheRead: 30000}) || a.Turns != 7 {
		t.Errorf("the round's agent = %+v, calls = %s", a, fk.get(t, "count"))
	}
}

func ptrTo[T any](v T) *T { return &v }

// A report of before whose implement added up its going on: the continuation kept 0.5+0.75, where the session had
// cost 0.75, and the trial after it 1.00.
func TestAReportOfBeforeThatAddedUpAGoingOnIsCorrectedWhenRead(t *testing.T) {
	old := []byte(`{"ID":"old","Rounds":[` +
		`{"Number":1,"Agent":{"SessionID":"s","Subtype":"success","CostUSD":1.25},"Tried":true,"Trial":{"SessionID":"s","Subtype":"success","CostUSD":1.0}},` +
		`{"Number":2,"Agent":{"SessionID":"s","Subtype":"success","CostUSD":1.5}}],` +
		`"Learn":{"SessionID":"s","Subtype":"success","CostUSD":1.6}}`)
	var r Report
	if err := json.Unmarshal(old, &r); err != nil {
		t.Fatal(err)
	}
	spent := Spent(&r)
	runs := []*agent.Result{&r.Rounds[0].Agent, r.Rounds[0].Trial, &r.Rounds[1].Agent, r.Learn}
	sum := 0.0
	for i, want := range []float64{1.25, 0, 0.25, 0.1} {
		got := round6(spent[runs[i]])
		t.Logf("run %d kept $%.2f, costs $%.2f", i+1, runs[i].CostUSD, got)
		if got != want {
			t.Errorf("run %d costs $%v, want $%v", i+1, got, want)
		}
		sum += got
	}
	t.Logf("in all $%.2f, what the session cost at its end", sum)
	if round6(sum) != 1.6 {
		t.Errorf("the session costs $%v in all, want $1.60", round6(sum))
	}
}
