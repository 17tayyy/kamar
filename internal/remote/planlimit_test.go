package remote

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/exetest"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

func TestAComputerTellsTheServerOfThePlansLimitAtOnceAndWaitsForThePlan(t *testing.T) {
	s, st, url, token := server(t)
	s.Config = config.Fixed(config.Config{})
	src := t.TempDir()
	git(t, src, "init", "--quiet", "--initial-branch=main")
	os.WriteFile(filepath.Join(src, "README.md"), []byte("hi\n"), 0o644)
	git(t, src, "add", ".")
	git(t, src, "commit", "--quiet", "-m", "init")
	frees := time.Now().Add(3 * time.Hour).Truncate(time.Second)
	at := strconv.FormatInt(frees.Unix(), 10)
	state := t.TempDir()
	bin := filepath.Join(t.TempDir(), "claude")
	exetest.Write(t, bin, `#!/bin/sh
case " $* " in *" --input-format stream-json "*) IFS= read -r _ ;; *) cat > /dev/null ;; esac
if [ ! -f "`+state+`/cut" ]; then
	touch "`+state+`/cut"
	echo '{"type":"system","subtype":"init","session_id":"s1"}'
	echo '{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","resetsAt":`+at+`,"unifiedWindows":{"five_hour":{"utilization":1,"resetsAt":`+at+`,"status":"rejected"}}},"session_id":"s1"}'
	echo '{"type":"result","subtype":"success","is_error":true,"api_error_status":429,"api_error":"usage_limit_reached","result":"You have hit your 5-hour limit","session_id":"s1"}'
	exit 0
fi
for a in "$@"; do if [ "$kamar_prev" = --settings ] && [ -f "$a" ]; then cat "$a"; echo; else printf '%s\n' "$a"; fi; kamar_prev=$a; done > "`+state+`/resumed"
echo made > made.txt
echo '{"type":"result","subtype":"success","is_error":false,"result":"Done.","session_id":"s1","num_turns":1}'
`)
	desk, _ := st.Add(store.Task{Source: src, Text: "Make a file", Machine: "desk"})

	type seen struct {
		usage   agent.Usage
		state   store.State
		waiting time.Time
	}
	heard := make(chan seen, 1)
	wait := func(ctx context.Context, until time.Time) error {
		var got seen
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			got.usage, _, _ = st.Usage()
			task, _ := st.Get(desk.ID)
			got.state = task.State
			var r factory.Report
			if json.Unmarshal(task.Report, &r) == nil {
				got.waiting = r.PlanWait
			}
			if got.usage.Status == "rejected" && !got.waiting.IsZero() {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		heard <- got
		return nil
	}
	w := &Worker{
		Client:  Client{Server: url, Token: token},
		Machine: "desk",
		Slots:   1,
		Exec: queue.Exec{Factory: factory.Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: bin}, WaitPlan: wait,
			Identity: repo.Identity{Name: "Kamar", Email: "kamar@example.com"}}},
		LogEvery: 50 * time.Millisecond,
		Wait:     time.Second,
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	var got store.Task
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if got, _ = st.Get(desk.ID); got.State != store.Queued && got.State != store.Running {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	<-done
	select {
	case h := <-heard:
		if h.usage.Status != "rejected" || h.usage.FiveHour.Utilization != 1 || !h.usage.FiveHour.ResetsAt.Equal(frees) {
			t.Errorf("while the computer's task waited, the server had the plan's usage as %+v", h.usage)
		}
		if h.state != store.Running || !h.waiting.Equal(frees) {
			t.Errorf("while it waited, the server had the task %s, waiting for the plan until %v", h.state, h.waiting)
		}
	default:
		t.Fatal("the computer's task never waited for the plan")
	}
	if got.State != store.Done {
		t.Fatalf("the computer's task ended %s: %s", got.State, got.Error)
	}
	if args, _ := os.ReadFile(filepath.Join(state, "resumed")); !strings.Contains(string(args), "--resume\ns1\n") {
		t.Errorf("the run did not go on in its session:\n%s", args)
	}
}
