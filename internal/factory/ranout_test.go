package factory

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/repo"
)

// stretches is a claude that implements as state/plan-<n> says for its n-th call: "turns" changes work.txt and runs
// out of turns, "idle" runs out of turns without changing anything, "slow" changes work.txt and works until it is
// cut, and anything else, or no plan, commits a change and finishes.
func stretches(t *testing.T) fake {
	t.Helper()
	state := t.TempDir()
	bin := filepath.Join(t.TempDir(), "claude")
	script := `#!/bin/sh
S="` + state + `"
n=$(( $(cat "$S/count" 2>/dev/null || echo 0) + 1 )); echo $n > "$S/count"
` + takePrompt(`"$S/prompt-$n"`) + `; for a in "$@"; do if [ "$kamar_prev" = --settings ] && [ -f "$a" ]; then cat "$a"; echo; else printf '%s\n' "$a"; fi; kamar_prev=$a; done > "$S/args-$n"
echo '{"type":"system","subtype":"init","session_id":"impl-'$n'"}'
if grep -q "write the pull request's description" "$S/prompt-$n"; then
	echo '{"type":"result","subtype":"success","is_error":false,"result":"TITLE: Add work.txt\nDESCRIPTION\nAdds work.txt.\nEND DESCRIPTION","session_id":"impl-'$n'","num_turns":1}'
	exit 0
fi
case $(cat "$S/plan-$n" 2>/dev/null) in
turns) echo "stretch $n" >> work.txt
	echo '{"type":"result","subtype":"error_max_turns","is_error":true,"result":"","session_id":"impl-'$n'","num_turns":5,"total_cost_usd":0.5,"usage":{"input_tokens":10,"output_tokens":100,"cache_creation_input_tokens":1000,"cache_read_input_tokens":20000}}' ;;
idle) echo '{"type":"result","subtype":"error_max_turns","is_error":true,"result":"","session_id":"impl-'$n'","num_turns":5,"total_cost_usd":0.5}' ;;
slow) echo "stretch $n" >> work.txt; sleep 30 ;;
*) echo "done $n" >> work.txt && git add work.txt && git commit --quiet -m "work $n"
	echo '{"type":"result","subtype":"success","is_error":false,"result":"Did it.","session_id":"impl-'$n'","num_turns":2,"total_cost_usd":0.25,"usage":{"input_tokens":5,"output_tokens":50,"cache_creation_input_tokens":500,"cache_read_input_tokens":10000}}' ;;
esac
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return fake{bin: bin, state: state}
}

func (f fake) stretchFactory(t *testing.T, limits Limits) Factory {
	return Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: f.bin, Grace: 300 * time.Millisecond}, Limits: limits,
		Identity: repo.Identity{Name: "Ada", Email: "ada@example.com"}}
}

func TestAnAgentThatRunsOutOfTurnsWhileChangingGoesOn(t *testing.T) {
	fk := stretches(t)
	fk.set(t, "plan-1", "turns")
	f := fk.stretchFactory(t, Limits{MaxTurns: 5})
	r, err := f.Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
	if err != nil {
		t.Fatal(err)
	}
	// The agent, going on, and the pull request's title and description.
	if !r.Done() || len(r.Rounds) != 1 || fk.get(t, "count") != "3\n" {
		t.Fatalf("report = %+v, calls = %s", r, fk.get(t, "count"))
	}
	if a := r.Rounds[0].Agent; a.Turns != 7 || a.CostUSD != 0.75 || a.IsError ||
		a.Tokens != (agent.Tokens{Input: 15, Output: 150, CacheWrite: 1500, CacheRead: 30000}) {
		t.Errorf("the round's agent = %+v", a)
	}
	if args := fk.get(t, "args-2"); !strings.Contains(args, "--resume\nimpl-1\n") || !strings.Contains(args, "--max-turns\n5\n") {
		t.Errorf("going on ran with:\n%s", args)
	}
	if p := fk.get(t, "prompt-2"); !strings.Contains(p, "You ran out of turns") || !strings.Contains(p, "kamar/"+r.ID) {
		t.Errorf("going on, the agent was told:\n%s", p)
	}
	for _, name := range []string{"implement-1", "implement-1-2"} {
		if _, err := os.Stat(filepath.Join(f.Data, "runs", r.ID, name+".jsonl")); err != nil {
			t.Errorf("no log of %s: %v", name, err)
		}
	}
}

func TestAnAgentThatChangesNothingDoesNotGoOn(t *testing.T) {
	for name, plans := range map[string][]string{
		"from the start":      {"idle"},
		"after going on":      {"turns", "idle"},
		"three times at most": {"turns", "turns", "turns", "turns"},
	} {
		t.Run(name, func(t *testing.T) {
			fk := stretches(t)
			for i, p := range plans {
				fk.set(t, "plan-"+string(rune('1'+i)), p)
			}
			r, err := fk.stretchFactory(t, Limits{MaxTurns: 5}).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
			if err != nil {
				t.Fatal(err)
			}
			if r.Done() || !strings.HasPrefix(r.Why, "the agent stopped: error_max_turns, in round ") {
				t.Errorf("report = %+v", r)
			}
			if got := strings.TrimSpace(fk.get(t, "count")); got != string(rune('0'+len(plans))) {
				t.Errorf("claude ran %s times, not %d", got, len(plans))
			}
		})
	}
}

func TestAnAgentThatRunsOutOfTimeGoesOnInItsSession(t *testing.T) {
	fk := stretches(t)
	fk.set(t, "plan-1", "slow")
	r, err := fk.stretchFactory(t, Limits{Agent: time.Second}).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
	if err != nil {
		t.Fatal(err)
	}
	// The agent, going on, and the pull request's title and description.
	if !r.Done() || fk.get(t, "count") != "3\n" {
		t.Fatalf("report = %+v", r)
	}
	if args := fk.get(t, "args-1"); strings.Contains(args, "--max-turns") {
		t.Errorf("the agent had a turn limit:\n%s", args)
	}
	if args := fk.get(t, "args-2"); !strings.Contains(args, "--resume\nimpl-1\n") {
		t.Errorf("going on ran with:\n%s", args)
	}
	if p := fk.get(t, "prompt-2"); !strings.Contains(p, "You ran out of time") {
		t.Errorf("going on, the agent was told:\n%s", p)
	}
}

func TestATaskStoppedWhileItsAgentWorksDoesNotGoOn(t *testing.T) {
	fk := stretches(t)
	fk.set(t, "plan-1", "slow")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Stopped once its agent works.
	go func() {
		for ctx.Err() == nil {
			if data, _ := os.ReadFile(filepath.Join(fk.state, "count")); string(data) == "1\n" {
				cancel()
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	_, err := fk.stretchFactory(t, Limits{}).Run(ctx, Task{Source: source(t), Text: "Add work.txt"})
	if err == nil || fk.get(t, "count") != "1\n" {
		t.Errorf("err = %v, calls = %s", err, fk.get(t, "count"))
	}
}
