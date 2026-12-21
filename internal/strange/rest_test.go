package strange

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/store"
)

// cutDouble stands for a claude whose runs of the reviewer run out of turns before their answer: once told to close,
// in the session it had, it answers what answer-close holds, or runs out again while there is none. With a file error it
// ends in an error instead.
const cutDouble = `#!/bin/sh
S="{{state}}"
n=$(( $(cat "$S/count" 2>/dev/null || echo 0) + 1 )); echo $n > "$S/count"
cat > "$S/prompt-$n"; printf '%s\n' "$@" > "$S/args-$n"
printf '%s\n' '{"type":"system","subtype":"init","session_id":"s'$n'"}'
if [ -f "$S/limit" ]; then
  cat "$S/limit"
  printf '%s\n' '{"type":"result","subtype":"success","is_error":true,"api_error_status":429,"api_error":"usage_limit_reached","result":"limit","session_id":"s'$n'"}'
elif [ -f "$S/error" ]; then
  printf '%s\n' '{"type":"result","subtype":"error_during_execution","is_error":true,"session_id":"s'$n'"}'
elif grep -q "Your run was cut" "$S/prompt-$n" && [ -f "$S/answer-close" ]; then
  printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"result":"ok","session_id":"s1","structured_output":'"$(cat "$S/answer-close")"'}'
else
  printf '%s\n' '{"type":"result","subtype":"error_max_turns","is_error":true,"num_turns":70,"session_id":"s'$n'"}'
fi
`

// clock is a time the tests move by hand, which the reviewer's goroutine reads too.
type clock struct {
	mu sync.Mutex
	at time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

// cutReviewer is a Strange whose reviewer runs out of turns, with n changes to the brain waiting for it, the notes in
// their order.
func cutReviewer(t *testing.T, n int) (*Strange, string, *clock, []string) {
	t.Helper()
	s, state := librarianFixture(t, config.Config{})
	if err := os.WriteFile(s.Runner.Binary, []byte(strings.ReplaceAll(cutDouble, "{{state}}", state)), 0o755); err != nil {
		t.Fatal(err)
	}
	c := &clock{at: s.clock()}
	s.now = c.now
	var paths []string
	for i := range n {
		name := fmt.Sprintf("limit-%02d", i)
		p, content := "projects/acme/"+name+".md", strings.ReplaceAll(reviewNote, "queue-limits", name)
		putNote(t, s.Store, p, content)
		f, _ := s.Store.BrainFile(p)
		if _, err := s.Store.Propose(store.Proposal{Why: "a fix", Items: []store.Item{{Kind: store.ItemNote, Path: p, Sha: f.Sha,
			Note: strings.Replace(content, "100", "200", 1), Task: "200"}}}); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	return s, state, c, paths
}

func ran(state string) int {
	data, _ := os.ReadFile(filepath.Join(state, "count"))
	n, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	return n
}

func TestAReviewerThatRunsOutOfTurnsWaitsLongerEachTimeAndThenStopsWithAnAlert(t *testing.T) {
	s, state, c, paths := cutReviewer(t, reviewBatch)
	ctx := context.Background()
	start := c.now()
	// tries are the minutes at which it ran in the hours from now on, looking every minute as KeepReviewed does.
	tries := func(hours int) []int {
		var at []int
		from := c.now()
		for range hours * 60 {
			before := ran(state)
			_, err := s.ReviewWaiting(ctx, reviewBatch)
			if after := ran(state); after != before {
				if err == nil || !strings.Contains(err.Error(), "the agent gave no answer") {
					t.Errorf("a run cut twice ended with %v", err)
				}
				if after != before+2 {
					t.Errorf("a try took %d runs, not the one cut and the one to close it", after-before)
				}
				at = append(at, int(c.now().Sub(from).Minutes()))
			}
			c.add(time.Minute)
		}
		return at
	}
	got := tries(24)
	t.Logf("in a day of failures it tried at minutes %v", got)
	// The whole batch first, and then three of its changes, each alone until it is dropped at its third run.
	if !slices.Equal(got, []int{0, 10, 30, 70, 71, 81, 101, 102, 112, 132}) {
		t.Fatalf("it tried at minutes %v, not 10, 20 and 40 after the one before with each change", got)
	}
	a, err := s.Store.AlertOf(ReviewerAlert)
	if err != nil || a == nil {
		t.Fatalf("it stopped with no alert: %v", err)
	}
	t.Logf("the alert: %+v", *a)
	if a.Kind != store.AlertNotesReviewer || a.Times != 10 || !a.Since.Equal(start) || a.Fix != "retry" ||
		!strings.Contains(a.Why, "could judge none of the last changes") || !strings.Contains(a.Why, "gave no answer, on "+paths[2]+" (proposal ") {
		t.Errorf("the alert = %+v", a)
	}
	for _, p := range paths[:3] {
		dropped(t, s, p)
	}
	if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 2 {
		t.Fatalf("%d changes wait, not the 2 it had not tried alone: %+v", len(ps), ps)
	}

	// The user has it try again: it does at once, from nothing.
	s.Store.ClearAlert(ReviewerAlert)
	if got := tries(1); !slices.Equal(got, []int{0, 10, 30, 31, 41}) {
		t.Errorf("told to try again, it tried at minutes %v", got)
	}
}

func TestAReviewerThatAnswersForgetsItsFailures(t *testing.T) {
	s, state, c, _ := cutReviewer(t, 4)
	ctx := context.Background()
	fail := func(after time.Duration) {
		t.Helper()
		c.add(after)
		if _, err := s.ReviewWaiting(ctx, 1); err == nil {
			t.Fatal("it did not run, or did not fail")
		}
	}
	broken := filepath.Join(state, "error")
	os.WriteFile(broken, nil, 0o644)
	fail(0)
	fail(10 * time.Minute)
	fail(20 * time.Minute)
	os.Remove(broken)
	say(t, state, "close", map[string]any{"verdicts": []map[string]any{{"n": 1, "keep": true, "why": "ok"}}})
	c.add(40 * time.Minute)
	if n, err := s.ReviewWaiting(ctx, 1); n != 1 || err != nil {
		t.Fatalf("ReviewWaiting = %d, %v", n, err)
	}
	if a, _ := s.Store.AlertOf(ReviewerAlert); a != nil {
		t.Errorf("one that answered raised %+v", a)
	}
	os.WriteFile(broken, nil, 0o644)
	fail(0)
	before := ran(state)
	c.add(9 * time.Minute)
	s.ReviewWaiting(ctx, 1)
	if ran(state) != before {
		t.Error("it did not wait after a failure")
	}
	fail(time.Minute)
	if a, _ := s.Store.AlertOf(ReviewerAlert); a != nil {
		t.Errorf("the failures before it answered still count: %+v", a)
	}
}

func TestKeepReviewedDoesNotRunAgainAtOnceAfterAFailure(t *testing.T) {
	s, state, c, _ := cutReviewer(t, 1)
	var mu sync.Mutex
	looks := 0
	s.Held = func() string { mu.Lock(); defer mu.Unlock(); looks++; return "" }
	looked := func() int { mu.Lock(); defer mu.Unlock(); return looks }
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() { defer close(ended); s.KeepReviewed(ctx, 0, time.Millisecond) }()
	defer func() { cancel(); <-ended }()
	until := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); !ok(); time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal(what)
			}
		}
	}
	for _, runs := range []int{2, 4} {
		until("the reviewer did not run", func() bool { return ran(state) == runs })
		from := looked()
		s.reviewSoon()
		until("the reviewer stopped looking", func() bool { return looked() > from+50 })
		if got := ran(state); got != runs {
			t.Fatalf("it ran %d times, not %d, while it had to wait", got, runs)
		}
		c.add(restFirst)
	}
}

func TestAReviewerCutBeforeItsLastChangeGivesTheVerdictsItReached(t *testing.T) {
	s, state, _, paths := cutReviewer(t, reviewBatch)
	ctx := context.Background()
	say(t, state, "close", map[string]any{"verdicts": []map[string]any{
		{"n": 1, "keep": true, "why": "200 in queue.go"},
		{"n": 2, "keep": false, "reason": "falsa", "why": "still 100"},
	}})
	if n, err := s.ReviewWaiting(ctx, reviewBatch); n != reviewBatch || err != nil {
		t.Fatalf("ReviewWaiting = %d, %v", n, err)
	}
	if ps, _ := s.Store.Proposals("", true, 10); len(ps) != reviewBatch-2 {
		t.Errorf("%d changes wait, not the %d it did not get to", len(ps), reviewBatch-2)
	}
	for i, text := range []string{"200", "100", "100"} {
		if f, _ := s.Store.BrainFile(paths[i]); !strings.Contains(string(f.Content), "takes "+text+" jobs") {
			t.Errorf("%s reads:\n%s", paths[i], f.Content)
		}
	}
	first, args := readFile(t, state, "prompt-1"), readFile(t, state, "args-1")
	turns := strconv.Itoa(keepReviewTurns(reviewBatch))
	if !strings.Contains(first, "cut after "+turns+" turns or 15 minutes") || !strings.Contains(args, "--max-turns\n"+turns+"\n") {
		t.Errorf("the run was not told its turns:\n%s\n%s", first, args)
	}
	if args := readFile(t, state, "args-2"); !strings.Contains(args, "--resume\ns1\n") || !strings.Contains(args, "--tools\n\n") ||
		!strings.Contains(args, "--json-schema\n") {
		t.Errorf("it was closed with:\n%s", args)
	}

	// What it did not get to goes on the next pass, with no wait.
	if n, err := s.ReviewWaiting(ctx, reviewBatch); n != reviewBatch-2 || err != nil {
		t.Fatalf("the next pass: ReviewWaiting = %d, %v", n, err)
	}
	next := readFile(t, state, "prompt-3")
	for i, p := range paths {
		if strings.Contains(next, "The note at "+p) != (i >= 2) {
			t.Errorf("the next pass was not given just what was left, by %s:\n%s", p, next)
		}
	}
}

func TestTheChangesOfARunThatFailedGoAfterTheOthers(t *testing.T) {
	s, state, c, paths := cutReviewer(t, 3)
	ctx := context.Background()
	if _, err := s.ReviewWaiting(ctx, 1); err == nil {
		t.Fatal("it did not fail")
	}
	say(t, state, "close", map[string]any{"verdicts": []map[string]any{{"n": 1, "keep": true, "why": "ok"}}})
	c.add(restFirst)
	for i, p := range []string{paths[1], paths[2], paths[0]} {
		if n, err := s.ReviewWaiting(ctx, 1); n != 1 || err != nil {
			t.Fatalf("ReviewWaiting = %d, %v", n, err)
		}
		if got := readFile(t, state, "prompt-"+strconv.Itoa(3+2*i)); !strings.Contains(got, "The note at "+p) {
			t.Errorf("pass %d was not given %s:\n%s", i+2, p, got)
		}
	}
}

// cutsAt has only the runs with a change to a note whose name matches the pattern names run out of turns, before they
// judge any other.
func cutsAt(t *testing.T, s *Strange, state, names string) {
	t.Helper()
	double := strings.Replace(strings.ReplaceAll(cutDouble, "{{state}}", state), `elif grep -q "Your run was cut"`,
		`elif grep -q "<change n=" "$S/prompt-$n" && ! grep -qE '`+names+`' "$S/prompt-$n"; then
  printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"result":"ok","session_id":"s1","structured_output":'"$(cat "$S/answer-review")"'}'
elif grep -q "Your run was cut"`, 1)
	if err := os.WriteFile(s.Runner.Binary, []byte(double), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestAChangeTheReviewerCannotFinishKeepsNoOtherFromItsVerdict(t *testing.T) {
	s, state, c, paths := cutReviewer(t, reviewBatch+1)
	ctx := context.Background()
	cutsAt(t, s, state, "limit-00")
	approving(t, state)
	for range 24 * 60 {
		s.ReviewWaiting(ctx, reviewBatch)
		c.add(time.Minute)
	}
	if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
		t.Errorf("%d changes still wait: %+v", len(ps), ps)
	}
	dropped(t, s, paths[0])
	for _, p := range paths[1:] {
		if f, _ := s.Store.BrainFile(p); !strings.Contains(string(f.Content), "takes 200 jobs") {
			t.Errorf("%s was not written:\n%s", p, f.Content)
		}
	}
	if a, _ := s.Store.AlertOf(ReviewerAlert); a != nil {
		t.Errorf("the one it cannot finish left the alert %+v", a)
	}
	t.Logf("%d changes, one the reviewer cannot finish: %d runs in a day, none waits", len(paths), ran(state))
}

// dropped checks that the change to the note at p was dropped as one the reviewer could not judge.
func dropped(t *testing.T, s *Strange, p string) {
	t.Helper()
	all, err := s.Store.Proposals("", false, 100)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(all, func(q store.Proposal) bool { return q.Items[0].Path == p })
	if i < 0 {
		t.Fatalf("no proposal changes %s", p)
	}
	it := all[i].Items[0]
	t.Logf("%s, proposal %s: %s", p, all[i].State, it.Outcome)
	if all[i].State == store.Pending || it.Kept || !strings.Contains(it.Outcome, "it could not judge it in 3 runs of its own") {
		t.Errorf("the change to %s ended %s, %+v", p, all[i].State, it)
	}
	if f, _ := s.Store.BrainFile(p); !strings.Contains(string(f.Content), "takes 100 jobs") {
		t.Errorf("%s was written:\n%s", p, f.Content)
	}
}

func TestAChangeAloneThatGetsNoVerdictIsDroppedAndTheReviewerGoesOn(t *testing.T) {
	s, state, c, paths := cutReviewer(t, 1)
	ctx := context.Background()
	for i, wait := range []time.Duration{0, 10 * time.Minute, 20 * time.Minute} {
		c.add(wait)
		if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 1 {
			t.Fatalf("after %d runs it no longer waits", i)
		}
		if n, err := s.ReviewWaiting(ctx, reviewBatch); n != 1 || err == nil {
			t.Fatalf("run %d: ReviewWaiting = %d, %v", i+1, n, err)
		}
	}
	if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
		t.Fatalf("it still waits: %+v", ps)
	}
	dropped(t, s, paths[0])
	if a, _ := s.Store.AlertOf(ReviewerAlert); a != nil {
		t.Errorf("it left the user the alert %+v", a)
	}

	// The next change is judged at once, as the one the reviewer waited for is gone.
	f, _ := s.Store.BrainFile(paths[0])
	other := strings.Replace(string(f.Content), "100", "300", 1)
	if _, err := s.Store.Propose(store.Proposal{Why: "a fix", Items: []store.Item{{Kind: store.ItemNote, Path: f.Path, Sha: f.Sha, Note: other, Task: "300"}}}); err != nil {
		t.Fatal(err)
	}
	say(t, state, "close", map[string]any{"verdicts": []map[string]any{{"n": 1, "keep": true, "why": "ok"}}})
	if n, err := s.ReviewWaiting(ctx, reviewBatch); n != 1 || err != nil {
		t.Fatalf("the next change: ReviewWaiting = %d, %v", n, err)
	}
	if f, _ := s.Store.BrainFile(paths[0]); !strings.Contains(string(f.Content), "takes 300 jobs") {
		t.Errorf("the next change was not written:\n%s", f.Content)
	}
}

func TestTwoChangesTheReviewerCannotJudgeAreDroppedWithNoAlert(t *testing.T) {
	s, state, c, paths := cutReviewer(t, 2)
	ctx := context.Background()
	var alone []string
	for range 24 * 60 {
		before := ran(state)
		s.ReviewWaiting(ctx, reviewBatch)
		if ran(state) != before {
			prompt := readFile(t, state, "prompt-"+strconv.Itoa(before+1))
			on := slices.DeleteFunc(slices.Clone(paths), func(p string) bool { return !strings.Contains(prompt, "The note at "+p) })
			alone = append(alone, strings.Join(on, "+"))
		}
		c.add(time.Minute)
	}
	t.Logf("the changes of each run: %v", alone)
	if a, b := paths[0], paths[1]; !slices.Equal(alone, []string{a + "+" + b, a, a, a, b, b, b}) {
		t.Errorf("the runs were on %v, not on both and then on each until it was dropped", alone)
	}
	for _, p := range paths {
		dropped(t, s, p)
	}
	if a, _ := s.Store.AlertOf(ReviewerAlert); a != nil {
		t.Errorf("they left the user the alert %+v", a)
	}
}

func TestAFailureTheDayAfterAChangeWasDroppedRaisesNoAlert(t *testing.T) {
	s, _, c, paths := cutReviewer(t, 1)
	ctx := context.Background()
	for range 24 * 60 {
		s.ReviewWaiting(ctx, reviewBatch)
		c.add(time.Minute)
	}
	dropped(t, s, paths[0])
	f, _ := s.Store.BrainFile(paths[0])
	if _, err := s.Store.Propose(store.Proposal{Why: "a fix", Items: []store.Item{{Kind: store.ItemNote, Path: f.Path, Sha: f.Sha,
		Note: strings.Replace(string(f.Content), "100", "300", 1), Task: "300"}}}); err != nil {
		t.Fatal(err)
	}
	if n, err := s.ReviewWaiting(ctx, reviewBatch); n != 1 || err == nil {
		t.Fatalf("the next day: ReviewWaiting = %d, %v", n, err)
	}
	if a, _ := s.Store.AlertOf(ReviewerAlert); a != nil {
		t.Errorf("one failure the day after raised %+v", a)
	}
}

func TestAVerdictBetweenTheDroppedChangesKeepsTheAlertAway(t *testing.T) {
	s, state, c, paths := cutReviewer(t, reviewBatch)
	cutsAt(t, s, state, "limit-0[0134]")
	approving(t, state)
	for range 24 * 60 {
		s.ReviewWaiting(context.Background(), reviewBatch)
		c.add(time.Minute)
	}
	for i, p := range paths {
		if i != 2 {
			dropped(t, s, p)
		}
	}
	if f, _ := s.Store.BrainFile(paths[2]); !strings.Contains(string(f.Content), "takes 200 jobs") {
		t.Errorf("%s was not written:\n%s", paths[2], f.Content)
	}
	if a, _ := s.Store.AlertOf(ReviewerAlert); a != nil {
		t.Errorf("four dropped, with a verdict after the second, left the alert %+v", a)
	}
}

func TestAnAgentThatEndsInAnErrorDropsNoChangeAndLeavesAnAlert(t *testing.T) {
	s, state, c, _ := cutReviewer(t, 1)
	os.WriteFile(filepath.Join(state, "error"), nil, 0o644)
	for range 24 * 60 {
		s.ReviewWaiting(context.Background(), reviewBatch)
		c.add(time.Minute)
	}
	if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 1 {
		t.Errorf("%d changes wait, not the one it never read", len(ps))
	}
	if a, _ := s.Store.AlertOf(ReviewerAlert); a == nil || a.Times != 4 || !strings.Contains(a.Why, "ended in an error") {
		t.Errorf("the alert = %+v", a)
	}
}

func TestARunThePlanStopsIsNoFailureOfTheReviewer(t *testing.T) {
	s, state, c, _ := cutReviewer(t, 1)
	os.WriteFile(filepath.Join(state, "limit"), nil, 0o644)
	for range 10 {
		s.ReviewWaiting(context.Background(), 1)
		c.add(restFirst)
	}
	if n := ran(state); n != 10 {
		t.Errorf("it ran %d times, not once each %s", n, restFirst)
	}
	if a, _ := s.Store.AlertOf(ReviewerAlert); a != nil {
		t.Errorf("the plan's limit raised %+v", a)
	}
}

func TestTheReviewerGoesOnWithAnotherAccountAfterThePlanStoppedOne(t *testing.T) {
	s, state, c, paths := cutReviewer(t, 3)
	ctx := context.Background()
	// The week of the account it runs with is spent, and starts again in five days.
	week := c.now().Add(5 * 24 * time.Hour).Unix()
	event := fmt.Sprintf(`{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","resetsAt":%d,"rateLimitType":"seven_day",`+
		`"unifiedWindows":{"seven_day":{"utilization":1,"resetsAt":%d,"status":"rejected"}}}}`+"\n", week, week)
	if err := os.WriteFile(filepath.Join(state, "limit"), []byte(event), 0o644); err != nil {
		t.Fatal(err)
	}
	spent := true
	s.Held = func() string {
		if !spent {
			return ""
		}
		u, _, err := s.Store.Usage()
		if err != nil {
			t.Error(err)
		}
		_, why := plan.Limits{FiveHour: 0.9, SevenDay: 0.9}.Wait(u, c.now())
		return why
	}
	if _, err := s.ReviewWaiting(ctx, reviewBatch); !errors.Is(err, errPlanFull) {
		t.Fatalf("the plan stopped it with %v", err)
	}
	for range 24 * 60 {
		c.add(time.Minute)
		s.ReviewWaiting(ctx, reviewBatch)
	}
	if n := ran(state); n != 1 {
		t.Errorf("with the week spent it ran %d times", n)
	}

	// The tasks of the server go to another account, with room.
	spent = false
	os.Remove(filepath.Join(state, "limit"))
	verdicts := []map[string]any{}
	for i := range paths {
		verdicts = append(verdicts, map[string]any{"n": i + 1, "keep": true, "why": "ok"})
	}
	say(t, state, "close", map[string]any{"verdicts": verdicts})
	if n, err := s.ReviewWaiting(ctx, reviewBatch); n != len(paths) || err != nil {
		t.Errorf("with room in another account ReviewWaiting = %d, %v, not the %d changes in one run", n, err, len(paths))
	}
	if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
		t.Errorf("%d changes still wait", len(ps))
	}
}

func TestAReviewerThatAnswersWithNoVerdictStopsWithAnAlert(t *testing.T) {
	s, state, c, _ := cutReviewer(t, 43)
	say(t, state, "close", map[string]any{"verdicts": []map[string]any{}})
	for range 24 * 60 {
		s.ReviewWaiting(context.Background(), reviewBatch)
		c.add(time.Minute)
	}
	// Each try is the run and the one that closes it.
	if n := ran(state); n != 8 {
		t.Errorf("it ran %d times in a day", n)
	}
	a, _ := s.Store.AlertOf(ReviewerAlert)
	if a == nil || a.Times != 4 || !strings.Contains(a.Why, "gave no verdict") {
		t.Fatalf("the alert = %+v", a)
	}
	t.Logf("43 changes, no verdict on any: %d runs in a day, alert %q", ran(state), a.Why)
}

func TestTurningTheReviewerOffClearsItsAlert(t *testing.T) {
	off := false
	s, _ := librarianFixture(t, config.Config{ReviewNotes: &off})
	s.Store.RaiseAlert(store.Alert{Key: ReviewerAlert, Kind: store.AlertNotesReviewer, Times: 4})
	if n, err := s.ReviewWaiting(context.Background(), 1); n != 0 || err != nil {
		t.Fatalf("ReviewWaiting = %d, %v", n, err)
	}
	if a, _ := s.Store.AlertOf(ReviewerAlert); a != nil {
		t.Errorf("with the reviewer off its alert stays: %+v", a)
	}
}

func TestOnlyARunThatMayStillAnswerIsClosed(t *testing.T) {
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	for _, c := range []struct {
		what string
		ctx  context.Context
		res  agent.Result
		err  error
		want bool
	}{
		{"out of turns", context.Background(), agent.Result{SessionID: "s", Subtype: "error_max_turns", IsError: true}, nil, true},
		{"out of time", context.Background(), agent.Result{SessionID: "s"}, context.DeadlineExceeded, true},
		{"ended without its answer", context.Background(), agent.Result{SessionID: "s", Subtype: "success"}, nil, true},
		{"answered", context.Background(), agent.Result{SessionID: "s", Subtype: "success", Structured: []byte("{}")}, nil, false},
		{"with no session", context.Background(), agent.Result{Subtype: "error_max_turns", IsError: true}, nil, false},
		{"stopped by the plan", context.Background(), agent.Result{SessionID: "s", IsError: true, Limited: true}, nil, false},
		{"failed", context.Background(), agent.Result{SessionID: "s", Subtype: "error_during_execution", IsError: true}, nil, false},
		{"not started", context.Background(), agent.Result{}, errors.New("no claude"), false},
		{"with kamar stopping", stopped, agent.Result{SessionID: "s"}, context.Canceled, false},
	} {
		if got := cutShort(c.ctx, c.res, c.err); got != c.want {
			t.Errorf("a run %s: cutShort = %v", c.what, got)
		}
	}
}
