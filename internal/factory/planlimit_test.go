package factory

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/repo"
)

// limitFake is a claude in front of fake that the plan's limit stops as Claude Code does, on the n-th run of a kind that
// state/cut-<kind> says: work, trial, review or learn. Such a run prints the rejected rate limit event and the 429
// result, with the plan freeing at state/frees, in seconds since the epoch. A run told that the plan freed goes on
// with the prompt of the run that was stopped. Every run keeps its arguments and prompt, by its number, in state.
type limitFake struct {
	fake
	state string
}

func newLimitFake(t *testing.T) limitFake {
	t.Helper()
	inner := newFake(t)
	state := t.TempDir()
	bin := filepath.Join(t.TempDir(), "claude")
	script := `#!/bin/sh
W="` + state + `"
n=$(( $(cat "$W/calls" 2>/dev/null || echo 0) + 1 )); echo $n > "$W/calls"
for a in "$@"; do if [ "$kamar_prev" = --settings ] && [ -f "$a" ]; then cat "$a"; echo; else printf '%s\n' "$a"; fi; kamar_prev=$a; done > "$W/args-$n"
` + takePrompt(`"$W/prompt-$n"`) + `
session=""; prev=""; for a in "$@"; do if [ "$prev" = "--resume" ]; then session=$a; fi; prev=$a; done
if grep -q "usage limit stopped your last run" "$W/prompt-$n"; then
	echo $n >> "$W/resumed"
	exec "` + inner.bin + `" "$@" < "$W/prompt-$(cat "$W/last-cut")"
fi
kind=work
case " $* " in *" --json-schema "*) kind=review ;; esac
if grep -q "Now try it end to end" "$W/prompt-$n"; then kind=trial; fi
if grep -q "The work is over" "$W/prompt-$n"; then kind=learn; fi
k=$(( $(cat "$W/seen-$kind" 2>/dev/null || echo 0) + 1 )); echo $k > "$W/seen-$kind"
if [ "$(cat "$W/cut-$kind" 2>/dev/null)" = "$k" ]; then
	echo $n > "$W/last-cut"; echo "$kind $n" >> "$W/cuts"
	[ -n "$session" ] || session="cut-$n"
	at=$(cat "$W/frees")
	echo '{"type":"system","subtype":"init","session_id":"'$session'"}'
	echo '{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","resetsAt":'$at',"rateLimitType":"five_hour","unifiedWindows":{"five_hour":{"utilization":1,"resetsAt":'$at',"status":"rejected","surpassedThreshold":1},"seven_day":{"utilization":0.2,"resetsAt":'$at',"status":"allowed"}}},"session_id":"'$session'"}'
	echo '{"type":"assistant","message":{"model":"<synthetic>","role":"assistant","content":[{"type":"text","text":"You'"'"'ve hit your 5-hour limit · resets 3pm (Europe/Madrid)"}]},"session_id":"'$session'"}'
	echo '{"type":"result","subtype":"success","is_error":true,"num_turns":1,"total_cost_usd":0,"terminal_reason":"api_error","api_error_status":429,"api_error_type":"rate_limit_error","api_error":"usage_limit_reached","result":"You'"'"'ve hit your 5-hour limit · resets 3pm (Europe/Madrid)","session_id":"'$session'"}'
	exit 0
fi
exec "` + inner.bin + `" "$@" < "$W/prompt-$n"
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	lf := limitFake{fake: fake{bin: bin, state: inner.state}, state: state}
	lf.at(t, time.Now().Add(2*time.Hour))
	return lf
}

func (lf limitFake) cut(t *testing.T, kind string, nth int) {
	t.Helper()
	lf.put(t, "cut-"+kind, strconv.Itoa(nth))
}

func (lf limitFake) at(t *testing.T, frees time.Time) {
	t.Helper()
	lf.put(t, "frees", strconv.FormatInt(frees.Unix(), 10))
}

func (lf limitFake) put(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(lf.state, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (lf limitFake) read(name string) string {
	data, _ := os.ReadFile(filepath.Join(lf.state, name))
	return strings.TrimSpace(string(data))
}

func (lf limitFake) calls() int {
	n, _ := strconv.Atoi(lf.read("calls"))
	return n
}

// planWaits is what a task heard while the plan's limit held it: each wait, with the runs made when it began, and the
// reports and usages it sent meanwhile.
type planWaits struct {
	until   []time.Time
	calls   []int
	waiting []time.Time
	usage   []agent.Usage
	// monotonic says a wait was for a time on the monotonic clock, which may run ahead of the plan's.
	monotonic bool
}

// wire has f wait for the plan without a timer, keeping what it heard, and t tell of it.
func (w *planWaits) wire(lf limitFake, f *Factory, t *Task) {
	f.WaitPlan = func(ctx context.Context, until time.Time) error {
		if until != until.Round(0) {
			w.monotonic = true
		}
		w.until, w.calls = append(w.until, until), append(w.calls, lf.calls())
		return nil
	}
	t.Progress = func(r Report) { w.waiting = append(w.waiting, r.PlanWait) }
	t.OnLimit = func(u agent.Usage) { w.usage = append(w.usage, u) }
}

// heard says the task waited once, for the plan freeing at frees, with the run the limit stopped the last one made, and
// told that it waited and that it no longer did.
func (w *planWaits) heard(t *testing.T, lf limitFake, frees time.Time) {
	t.Helper()
	if w.monotonic {
		t.Error("the task waited for a time on the monotonic clock")
	}
	cut := lf.read("last-cut")
	if len(w.until) != 1 || !w.until[0].Equal(frees) || strconv.Itoa(w.calls[0]) != cut {
		t.Errorf("waits = %v after runs %v; the plan frees at %v and run %s was stopped", w.until, w.calls, frees, cut)
	}
	var said, cleared bool
	for _, at := range w.waiting {
		said = said || at.Equal(frees)
		cleared = cleared || (said && at.IsZero())
	}
	if !said || !cleared {
		t.Errorf("the task did not say it waits for the plan, and then that it goes on: %v", w.waiting)
	}
	if len(w.usage) != 1 || w.usage[0].Status != "rejected" || w.usage[0].FiveHour.Utilization != 1 || !w.usage[0].FiveHour.ResetsAt.Equal(frees) {
		t.Errorf("usage heard = %+v", w.usage)
	}
}

// resumed says the run after the one the limit stopped went on in its session, told the plan freed.
func (lf limitFake) resumed(t *testing.T, session string) {
	t.Helper()
	cut, _ := strconv.Atoi(lf.read("last-cut"))
	if got := lf.read("resumed"); got != strconv.Itoa(cut+1) {
		t.Fatalf("the runs told the plan freed are %q, not the one after run %d", got, cut)
	}
	if args := lf.read("args-" + strconv.Itoa(cut+1)); !strings.Contains(args, "--resume\n"+session+"\n") {
		t.Errorf("the run that went on did not resume session %s:\n%s", session, args)
	}
}

func frees() time.Time { return time.Now().Add(90 * time.Minute).Truncate(time.Second) }

func TestAnAgentThePlansLimitStopsWaitsAndGoesOnInItsRound(t *testing.T) {
	lf := newLimitFake(t)
	at := frees()
	lf.at(t, at)
	lf.cut(t, "work", 1)
	f := lf.factory(t, true)
	task := Task{Source: source(t), Text: "Add work.txt", Gates: []gates.Gate{{Name: "file", Command: "test -f work.txt"}}}
	var w planWaits
	w.wire(lf, &f, &task)
	r, err := f.Run(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Done() || len(r.Rounds) != 1 || r.Rounds[0].Agent.IsError || r.Rounds[0].Agent.Limited || r.Rounds[0].Agent.Usage.Status == "rejected" || r.Why != "" {
		t.Fatalf("report = %+v", r)
	}
	w.heard(t, lf, at)
	lf.resumed(t, "cut-1")
	// The cut run, the one that goes on, the reviewer, and the pull request's title and description.
	if lf.calls() != 4 || !r.PlanWait.IsZero() {
		t.Errorf("runs = %d, plan wait = %v", lf.calls(), r.PlanWait)
	}
	log, _ := os.ReadFile(r.Rounds[0].Log)
	if !strings.Contains(string(log), `"type":"kamar_plan"`) || !strings.HasSuffix(r.Rounds[0].Log, "implement-1.jsonl") {
		t.Errorf("the round's log %s does not say it waited:\n%s", r.Rounds[0].Log, log)
	}
}

func TestTheMinorRoundThePlansLimitStopsIsNotFollowedByAnotherAtOnce(t *testing.T) {
	t.Parallel()
	lf := newLimitFake(t)
	at := frees()
	lf.at(t, at)
	lf.set(t, "verdict-1", "minor")
	lf.cut(t, "work", 2)
	f := lf.factory(t, true)
	task := Task{Source: source(t), Text: "Add work.txt"}
	var w planWaits
	w.wire(lf, &f, &task)
	r, err := f.Run(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Done() || len(r.Rounds) != 2 || !r.Rounds[1].Minors || r.Rounds[1].Agent.IsError {
		t.Fatalf("report = %+v", r)
	}
	w.heard(t, lf, at)
	lf.resumed(t, "impl-1")
	if lf.read("cuts") != "work 3" {
		t.Errorf("cuts = %q", lf.read("cuts"))
	}
}

func TestATrialThePlansLimitStopsGoesOn(t *testing.T) {
	lf := newLimitFake(t)
	at := frees()
	lf.at(t, at)
	lf.set(t, "implementer", `if ! grep -q "Now try it end to end" "`+lf.fake.state+`/prompt-$(cat "`+lf.fake.state+`/count")"; then echo change >> work.txt && git add work.txt && git commit --quiet -m work; fi`)
	lf.cut(t, "trial", 1)
	f := lf.factory(t, true)
	task := Task{Source: source(t), Text: "Add work.txt", Verify: "cat work.txt"}
	var w planWaits
	w.wire(lf, &f, &task)
	r, err := f.Run(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	rd := r.Rounds[0]
	if !r.Done() || len(r.Rounds) != 1 || !rd.Tried || rd.Trial == nil || rd.Trial.IsError || strings.HasPrefix(rd.Verified, "not run") {
		t.Fatalf("report = %+v", r)
	}
	w.heard(t, lf, at)
	lf.resumed(t, "impl-1")
}

func TestAReviewerThePlansLimitStopsGoesOn(t *testing.T) {
	lf := newLimitFake(t)
	at := frees()
	lf.at(t, at)
	lf.cut(t, "review", 1)
	f := lf.factory(t, true)
	task := Task{Source: source(t), Text: "Add work.txt"}
	var w planWaits
	w.wire(lf, &f, &task)
	r, err := f.Run(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Done() || r.NeedsHuman || len(r.Rounds) != 1 || r.Rounds[0].Review == nil || r.Rounds[0].Review.Invalid != "" || !r.Rounds[0].Review.Approved() {
		t.Fatalf("report = %+v, review = %+v", r, r.Rounds[0].Review)
	}
	w.heard(t, lf, at)
	lf.resumed(t, "cut-2")
	if args := lf.read("args-3"); !strings.Contains(args, "--json-schema") {
		t.Errorf("the reviewer went on without its schema:\n%s", args)
	}
}

func TestLearningThePlansLimitStopsGoesOn(t *testing.T) {
	lf := newLimitFake(t)
	at := frees()
	lf.at(t, at)
	lf.set(t, "learned", `{"notes":[{"name":"n","description":"d","kind":"pitfall","body":"b"}]}`)
	lf.cut(t, "learn", 1)
	f := lf.factory(t, true)
	f.Learn = func() bool { return true }
	task := Task{Source: source(t), Text: "Add work.txt"}
	var w planWaits
	w.wire(lf, &f, &task)
	r, err := f.Run(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Done() || len(r.Learned) != 1 || r.Learn == nil || r.Learn.IsError {
		t.Fatalf("report = %+v", r)
	}
	w.heard(t, lf, at)
	lf.resumed(t, "impl-1")
}

func TestWhenThePlanFreesIsReadFromWhatTheAgentWasToldWhenNoEventSaysIt(t *testing.T) {
	lf := newLimitFake(t)
	lf.put(t, "frees", "0")
	lf.cut(t, "work", 1)
	f := lf.factory(t, true)
	task := Task{Source: source(t), Text: "Add work.txt"}
	var w planWaits
	w.wire(lf, &f, &task)
	r, err := f.Run(context.Background(), task)
	if err != nil || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	madrid, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Skip(err)
	}
	if len(w.until) != 1 || w.until[0].In(madrid).Format("15:04") != "15:00" || !w.until[0].After(time.Now()) {
		t.Errorf("waits = %v", w.until)
	}
}

func TestATaskCutWhileItWaitsForThePlanKeepsItsRoundToGoOn(t *testing.T) {
	lf := newLimitFake(t)
	lf.cut(t, "work", 1)
	f := lf.factory(t, true)
	ctx, cut := context.WithCancelCause(context.Background())
	f.WaitPlan = func(ctx context.Context, until time.Time) error {
		cut(ErrCut)
		<-ctx.Done()
		return context.Cause(ctx)
	}
	r, err := f.Run(ctx, Task{Source: source(t), Text: "Add work.txt"})
	if !errors.Is(err, ErrCut) || len(r.Rounds) != 1 || !r.Rounds[0].Cut || r.Rounds[0].Agent.SessionID != "cut-1" || !r.PlanWait.IsZero() {
		t.Fatalf("report = %+v, err = %v", r, err)
	}
	if lf.calls() != 1 {
		t.Errorf("runs = %d", lf.calls())
	}
}

func TestADetectionThePlansLimitStopsDoesNotWait(t *testing.T) {
	lf := newLimitFake(t)
	lf.cut(t, "work", 1)
	f := lf.factory(t, false)
	f.WaitPlan = func(context.Context, time.Time) error {
		t.Error("a run outside a task waited for the plan")
		return nil
	}
	res, _, err := f.run(context.Background(), Task{}, "x", "detect", agent.Spec{Prompt: "hi"}, repo.Worktree{Dir: t.TempDir()})
	if err != nil || !res.Limited {
		t.Errorf("res = %+v, err = %v", res, err)
	}
}

func TestWaitingForThePlanEndsOnceItsTimeComes(t *testing.T) {
	until := time.Now().Add(300 * time.Millisecond)
	if err := (Factory{}).waitPlan(context.Background(), until, nil); err != nil || time.Now().Before(until) {
		t.Errorf("err = %v, now %v, until %v", err, time.Now(), until)
	}
	ctx, cancel := context.WithCancelCause(context.Background())
	cancel(ErrCut)
	if err := (Factory{}).waitPlan(ctx, time.Now().Add(time.Hour), nil); !errors.Is(err, ErrCut) {
		t.Errorf("a wait cut short = %v", err)
	}
	moved := make(chan struct{})
	close(moved)
	if err := (Factory{}).waitPlan(context.Background(), time.Now().Add(time.Hour), moved); err != nil {
		t.Errorf("a wait the tasks' account ended = %v", err)
	}
}

func TestTheQueueHearsAFullWindowUntilTheTaskTriesAgain(t *testing.T) {
	until := time.Now().Add(time.Minute).Truncate(time.Second)
	week := agent.Window{Utilization: 0.3, ResetsAt: time.Now().Add(48 * time.Hour)}
	u := fullUntil(agent.Usage{Status: "rejected", FiveHour: agent.Window{Utilization: 1, Status: "rejected"}, SevenDay: week}, until)
	if !u.FiveHour.ResetsAt.Equal(until) || u.SevenDay != week {
		t.Errorf("usage = %+v", u)
	}
	if u := fullUntil(agent.Usage{}, until); u.Status != "rejected" || u.FiveHour.Utilization != 1 || !u.FiveHour.ResetsAt.Equal(until) {
		t.Errorf("a usage that says nothing = %+v", u)
	}
	frees := time.Now().Add(time.Hour)
	if u := fullUntil(agent.Usage{Status: "rejected", FiveHour: agent.Window{Utilization: 1, Status: "rejected", ResetsAt: frees}}, until); !u.FiveHour.ResetsAt.Equal(frees) {
		t.Errorf("a time the plan said = %+v", u)
	}
}
