package factory

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/gates"
)

// budgetAt is what a prompt says of the run's limits: its time, when it is cut on this computer's clock, and its
// turns, if any.
var budgetAt = regexp.MustCompile(`This run is cut after ([^,]+), until (.+?) on this computer's clock(?: or (\d+) turns, whichever comes first)?\.`)

// hasBudget checks that a prompt tells its run it is cut after limit, at a minute between from and to plus limit on
// this computer's clock, and after turns when they are bounded.
func hasBudget(t *testing.T, what, prompt string, limit time.Duration, turns int, from, to time.Time) {
	t.Helper()
	m := budgetAt.FindStringSubmatch(prompt)
	if m == nil {
		t.Errorf("%s was not told its limits:\n%s", what, prompt)
		return
	}
	if m[1] != spell(limit) {
		t.Errorf("%s was told it has %s, not %s", what, m[1], spell(limit))
	}
	var ends []string
	for at := from.Add(limit).Truncate(time.Minute); !at.After(to.Add(limit)); at = at.Add(time.Minute) {
		ends = append(ends, clock(at))
	}
	if !slices.Contains(ends, m[2]) {
		t.Errorf("%s was told it ends at %s, not at one of %q", what, m[2], ends)
	}
	if got := 0; m[3] != "" {
		got, _ = strconv.Atoi(m[3])
		if got != turns {
			t.Errorf("%s was told it has %d turns, not %d", what, got, turns)
		}
	} else if turns > 0 {
		t.Errorf("%s was not told it has %d turns", what, turns)
	}
}

func TestEachRunOfATaskIsToldItsLimits(t *testing.T) {
	for _, limit := range []time.Duration{7 * time.Minute, 95 * time.Minute} {
		t.Run(spell(limit), func(t *testing.T) {
			fk := newFake(t)
			fk.set(t, "implementer", "S=\""+fk.state+"\"\n"+trialImplementer)
			fk.set(t, "says-1", `Did it.\nVerified: not run, the trial comes.`)
			fk.set(t, "says-2", trialMaps)
			fk.set(t, "says-5", trialMaps)
			fk.set(t, "verdict-1", "major")
			fk.set(t, "verdict-2", "minor")
			f := fk.factory(t, true)
			f.Limits = Limits{Agent: limit, MaxTurns: 9}
			from := time.Now()
			r, err := f.Run(context.Background(), Task{Source: source(t), Text: todoTask, Verify: "open the pager",
				Gates: []gates.Gate{{Name: "file", Command: "test -f work.txt"}}})
			to := time.Now()
			if err != nil || !r.Done() || len(r.Rounds) != 3 || !r.Rounds[2].Minors {
				t.Fatalf("report = %+v, %v", r, err)
			}
			// The round, its trial, its review; the fix, its trial, its review; the minors, their review.
			for n, what := range []string{"the implementer", "the trial", "the reviewer", "the fix", "the fix's trial",
				"the fix's reviewer", "the minors", "the minors' reviewer"} {
				hasBudget(t, what, fk.get(t, "prompt-"+strconv.Itoa(n+1)), limit, 9, from, to)
			}
			for _, n := range []string{"1", "4", "7"} {
				if p := fk.get(t, "prompt-"+n); !strings.Contains(p, "so that what works is committed before the run is cut") {
					t.Errorf("run %s was not told to commit what works before it is cut:\n%s", n, p)
				}
			}
			if p := fk.get(t, "prompt-2"); !strings.Contains(p, "be quick") || !strings.Contains(p, "so that what works is committed") {
				t.Errorf("the trial was not told to be quick and commit what works:\n%s", p)
			}
			if p := fk.get(t, "prompt-3"); !strings.Contains(p, "give your verdict before the run is cut") {
				t.Errorf("the reviewer was not told what to do with its time:\n%s", p)
			}
			if p := fk.get(t, "prompt-9"); strings.Contains(p, "This run is cut after") {
				t.Errorf("the pull request's description was told limits it is not asked about:\n%s", p)
			}
		})
	}
}

func TestTheRoundAfterTheUsersAnswerIsToldItsLimits(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "says-1", `Started on it.\nQUESTION FOR THE USER\nShould work.txt keep one line or many?`)
	f := fk.factory(t, false)
	f.Limits = Limits{Agent: 12 * time.Minute}
	task := Task{Source: source(t), Text: "Add work.txt", Gates: []gates.Gate{{Name: "file", Command: "test -f work.txt"}}}
	r, err := f.Run(context.Background(), task)
	if err != nil || r.Question == "" {
		t.Fatalf("report = %+v, %v", r, err)
	}
	task.Prior, task.Reply = &r, "Many lines."
	from := time.Now()
	if r, err = f.Run(context.Background(), task); err != nil || !r.Done() {
		t.Fatalf("after the answer: %+v, %v", r, err)
	}
	p := fk.get(t, "prompt-2")
	if !strings.Contains(p, "The user answered your question") {
		t.Fatalf("the second run is not the answer's:\n%s", p)
	}
	hasBudget(t, "the round after the answer", p, 12*time.Minute, 0, from, time.Now())
}

func TestAnAgentThatGoesOnIsToldItsLimitsAgain(t *testing.T) {
	fk := stretches(t)
	fk.set(t, "plan-1", "turns")
	from := time.Now()
	r, err := fk.stretchFactory(t, Limits{Agent: 20 * time.Minute, MaxTurns: 5}).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
	if err != nil || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	p := fk.get(t, "prompt-2")
	if !strings.Contains(p, "You ran out of turns") {
		t.Fatalf("the second run is not the one going on:\n%s", p)
	}
	hasBudget(t, "going on", p, 20*time.Minute, 5, from, time.Now())
	if !strings.Contains(p, "so that what works is committed before the run is cut") {
		t.Errorf("going on, the agent was not told to commit what works:\n%s", p)
	}
}

func TestThePlannerIsToldItsLimits(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "verdict-1", "none")
	f := fk.factory(t, false)
	f.Limits = Limits{Agent: 4 * time.Minute, MaxTurns: 9}
	from := time.Now()
	if _, err := f.Run(t.Context(), Task{Source: source(t), Text: "Fix it\n\nFixes ENG-1", Plan: true}); err != nil {
		t.Fatal(err)
	}
	// The planner's own turns cut it, not the factory's.
	p := fk.get(t, "prompt-1")
	hasBudget(t, "the planner", p, 4*time.Minute, planTurns, from, time.Now())
	if !strings.Contains(p, "give your verdict before the run is cut") {
		t.Errorf("the planner was not told what to do with its time:\n%s", p)
	}
}

func TestALimitIsSpelledAsAPersonSaysIt(t *testing.T) {
	for d, want := range map[time.Duration]string{
		time.Minute: "1 minute", 30 * time.Minute: "30 minutes", time.Hour: "1 hour", 2 * time.Hour: "2 hours",
		90 * time.Minute: "1 hour 30 minutes", 61 * time.Minute: "1 hour 1 minute", 90 * time.Second: "1m30s",
	} {
		if got := spell(d); got != want {
			t.Errorf("spell(%s) = %q, want %q", d, got, want)
		}
	}
}

func TestOnlyTheRunsOfATaskAreToldTheirLimits(t *testing.T) {
	until := time.Now().Add(time.Hour)
	for _, phase := range []string{"learn", "describe", "notes", "brief", "detect"} {
		if line := budgetLine(phase, time.Hour, until, 3); line != "" {
			t.Errorf("%s was told %q", phase, line)
		}
	}
	if line := budgetLine("implement", time.Hour, until, 0); !strings.Contains(line, "cut after 1 hour, until "+until.Format("15:04")) ||
		strings.Contains(line, "turns") {
		t.Errorf("without bounded turns, an implementer is told %q", line)
	}
}
