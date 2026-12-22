package agent

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The lines are those of a real Claude Code whose agent left a subagent in the background, cut to what kamar reads.
const (
	turn     = `echo '{"type":"system","subtype":"init","session_id":"s"}'; `
	launched = `echo '{"type":"system","subtype":"task_started","task_id":"t1","tool_use_id":"u1","task_type":"local_agent","is_backgrounded":true}'; `
	ended    = `echo '{"type":"system","subtype":"task_notification","task_id":"t1","tool_use_id":"u1","status":"completed"}'; `
	pending  = `echo '{"type":"result","subtype":"success","is_error":false,"result":"pending","session_id":"s","num_turns":4,"total_cost_usd":0.25,"usage":{"input_tokens":8,"output_tokens":300},"structured_output":{"late":"pending"}}'; `
	finished = `echo '{"type":"result","subtype":"success","is_error":false,"result":"finished","session_id":"s","num_turns":3,"total_cost_usd":0.5,"usage":{"input_tokens":6,"output_tokens":100},"structured_output":{"late":"finished"}}'; `
	updated  = `echo '{"type":"system","subtype":"task_updated","task_id":"t1","patch":{"status":"completed"}}'; `
	hangs    = `sleep 30; touch "$(dirname "$0")/ran-out"`
)

func TestARunWaitsForWhatItLeftInTheBackground(t *testing.T) {
	for _, c := range []struct {
		name, body, text string
		waits            bool
	}{
		{"a subagent", turn + launched + pending + `sleep 1; ` + ended + turn + finished + hangs, "finished", true},
		{"a workflow", turn + strings.Replace(launched, "local_agent", "local_workflow", 1) + pending + `sleep 1; ` + ended + turn + finished + hangs, "finished", true},
		{"a subagent that went to the background later", turn + strings.Replace(launched, "true", "false", 1) +
			`echo '{"type":"system","subtype":"task_updated","task_id":"t1","patch":{"is_backgrounded":true}}'; ` +
			pending + `sleep 1; ` + ended + turn + finished + hangs, "finished", true},
		{"a turn that takes longer than kamar lingers", turn + launched + pending + ended + turn + `sleep 1; ` + finished + hangs, "finished", true},
		{"no turn comes of it", turn + launched + pending + ended + hangs, "pending", true},
		{"it is killed", turn + launched + pending + `echo '{"type":"system","subtype":"task_updated","task_id":"t1","patch":{"status":"killed"}}'; ` + hangs, "pending", true},
		{"it ended within the turn", turn + launched + ended + pending + hangs, "pending", false},
		{"it ended within the turn, which was told", turn + launched + updated + ended + pending + hangs, "pending", false},
		{"it ended within the turn, and another comes of it", turn + launched + updated + pending + ended + turn + `sleep 1; ` + finished + hangs, "finished", true},
		{"it ended within the turn, and nothing more is said", turn + launched + updated + pending + hangs, "pending", true},
		{"it ended, and nothing more is said", turn + launched + pending + updated + hangs, "pending", true},
		{"a command, which is not waited for", turn + strings.Replace(launched, "local_agent", "local_bash", 1) + pending + hangs, "pending", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bin, dir := fakeClaude(t, c.body)
			var log bytes.Buffer
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			res, err := Runner{Binary: bin, Linger: 300 * time.Millisecond, Grace: 200 * time.Millisecond}.Run(ctx, Spec{Dir: t.TempDir(), Log: &log})
			if err != nil || res.Text != c.text || string(res.Structured) != `{"late":"`+c.text+`"}` {
				t.Errorf("Run = %+v, %v; want %q", res, err, c.text)
			}
			if c.text == "finished" && (res.Turns != 7 || res.CostUSD != 0.5 || res.Tokens.Input != 14 || res.Tokens.Output != 400) {
				t.Errorf("the turns' results do not add up: %+v", res)
			}
			lines := strings.Split(strings.TrimSpace(log.String()), "\n")
			if last := lines[len(lines)-1]; !strings.Contains(last, `"type":"result"`) && last != Over {
				t.Errorf("the log of a run that ended ends with %s", last)
			}
			if waited := strings.Contains(log.String(), Waits); waited != c.waits {
				t.Errorf("the log says kamar waited: %v\n%s", waited, log.String())
			}
			if ranOut(dir) {
				t.Error("the run went on until it ended by itself")
			}
		})
	}
}

func TestARunThatFailsLeavesItsBackground(t *testing.T) {
	bin, dir := fakeClaude(t, turn+launched+`echo '{"type":"result","subtype":"error_max_turns","is_error":true,"session_id":"s"}'; `+hangs)
	res, err := Runner{Binary: bin, Linger: 200 * time.Millisecond, Grace: 200 * time.Millisecond}.Run(context.Background(), Spec{Dir: t.TempDir()})
	if err != nil || !res.IsError || ranOut(dir) {
		t.Errorf("Run = %+v, %v", res, err)
	}
}

func TestARunCutWhileItWaitsIsNotDone(t *testing.T) {
	bin, dir := fakeClaude(t, turn+launched+pending+hangs)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	res, err := Runner{Binary: bin, Linger: 200 * time.Millisecond, Grace: 200 * time.Millisecond}.Run(ctx, Spec{Dir: t.TempDir()})
	if !errors.Is(err, context.DeadlineExceeded) || res.SessionID != "s" || ranOut(dir) {
		t.Errorf("Run = %+v, %v", res, err)
	}
}

// What the user says, and kamar's answers to what the agent asks for, still reach a run that waits.
func TestARunThatWaitsStillListens(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\nread -r first; " + turn + launched + pending + `read -r said || exit 3; ` + ended + turn + finished + "cat >/dev/null\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	told := false
	inbox := func() []string {
		if told {
			return nil
		}
		told = true
		return []string{"One more thing."}
	}
	res, err := Runner{Binary: bin, Linger: 5 * time.Second}.Run(ctx, Spec{Dir: t.TempDir(), Prompt: "go", Inbox: inbox})
	if err != nil || res.Text != "finished" {
		t.Errorf("Run = %+v, %v", res, err)
	}
}
