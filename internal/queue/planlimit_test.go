package queue

import (
	"context"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/store"
)

// limitedOnce is an agent the plan's limit stops the first time it runs, as Claude Code says so, with the plan freeing
// at frees; it works as body says from then on.
func limitedOnce(t *testing.T, frees time.Time, body string) string {
	t.Helper()
	at := strconv.FormatInt(frees.Unix(), 10)
	mark := filepath.Join(t.TempDir(), "cut")
	return `if [ ! -f "` + mark + `" ]; then
	touch "` + mark + `"
	echo '{"type":"system","subtype":"init","session_id":"s"}'
	echo '{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","resetsAt":` + at + `,"unifiedWindows":{"five_hour":{"utilization":1,"resetsAt":` + at + `,"status":"rejected"},"seven_day":{"utilization":0.2,"resetsAt":` + at + `,"status":"allowed"}}},"session_id":"s"}'
	echo '{"type":"result","subtype":"success","is_error":true,"num_turns":1,"api_error_status":429,"api_error":"usage_limit_reached","result":"You have hit your 5-hour limit","session_id":"s"}'
	exit 0
fi
` + body
}

func TestTheQueueHearsOfThePlansLimitAtOnceAndWhatGoesAfterTheTaskWaitsWithIt(t *testing.T) {
	frees := time.Now().Add(2 * time.Hour).Truncate(time.Second)
	s, f := setup(t, limitedOnce(t, frees, "echo hi > done.txt"))
	set := config.Autostart{On: true}
	a := &Autostart{Store: s, Agents: 2, Pause: plan.Limits{FiveHour: 0.9, SevenDay: 0.9}, Settings: func() config.Autostart { return set }}
	task, _ := s.Add(store.Task{Source: source(t), Text: "Add done.txt"})
	after := backlogTask(t, s, "after it", store.Auto, task.ID)
	if err := s.Start(task.ID); err != nil {
		t.Fatal(err)
	}
	waited := false
	f.WaitPlan = func(ctx context.Context, until time.Time) error {
		waited = true
		if !until.Equal(frees) {
			t.Errorf("the task waits until %v, not %v", until, frees)
		}
		if u, _, err := s.Usage(); err != nil || u.Status != "rejected" || u.FiveHour.Utilization != 1 {
			t.Errorf("the store does not know the plan is full while the task waits: %+v, %v", u, err)
		}
		w := &Worker{Exec: Exec{Store: s}, Pause: plan.Limits{FiveHour: 0.9}}
		if held, _ := w.paused(); !held.Equal(frees) {
			t.Errorf("the queue holds until %v while the plan is full until %v", held, frees)
		}
		look := pass(t, a, time.Now())
		if got := stateOf(t, s, after.ID); got.Start != store.Auto || got.Demoted != nil || look.Tasks[0].Waits != WaitsAfter {
			t.Errorf("the task after the one that waits for the plan = %+v, waiting for %q", got, look.Tasks[0].Waits)
		}
		if got := stateOf(t, s, task.ID); got.State != store.Running {
			t.Errorf("the task that waits for the plan is %s", got.State)
		}
		return nil
	}
	r, err := Exec{Store: s, Factory: f}.Run(context.Background(), task, nil)
	if err != nil || !waited {
		t.Fatalf("report = %+v, err = %v, waited = %v", r, err, waited)
	}
	if got := stateOf(t, s, task.ID); got.State != store.Done {
		t.Errorf("the task ended %s: %s", got.State, got.Error)
	}
	pass(t, a, time.Now())
	if got := stateOf(t, s, after.ID); got.Demoted != nil || got.Start != store.Auto {
		t.Errorf("the task after it went back to manual: %+v", got.Demoted)
	}
}
