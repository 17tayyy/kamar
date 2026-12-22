package factory

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/gates"
)

func TestTheReportSoFarIsHeardAsEachRoundStartsAndEnds(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "verdict-1", "major")
	f := fk.factory(t, true)
	f.Limits.Rounds = 3
	var heard []Report
	r, err := f.Run(context.Background(), Task{Source: source(t), Text: "Add work.txt",
		Gates:    []gates.Gate{{Name: "twice", Command: "test $(wc -l < work.txt) -ge 2"}},
		Progress: func(r Report) { heard = append(heard, r) }})
	if err != nil || !r.Done() || len(r.Rounds) != 3 {
		t.Fatalf("report = %+v, %v", r, err)
	}
	// What kamar's server would keep if the computer died while the third round's agent worked.
	var third *Report
	for i := range heard {
		if l := heard[i].Last(); l.Number == 3 && l.Cut {
			third = &heard[i]
		}
	}
	if third == nil {
		t.Fatalf("no report so far had the third round in flight: %+v", heard)
	}
	one, two := third.Rounds[0], third.Rounds[1]
	if len(third.Rounds) != 3 || one.Number != 1 || one.Cut || len(one.Gates) != 1 || one.Gates[0].OK ||
		two.Number != 2 || two.Cut || len(two.Gates) != 1 || two.Review == nil || two.Review.Approved() || third.Worktree.Dir == "" {
		t.Errorf("the report so far while the third round ran: %+v", third)
	}
	if l := heard[len(heard)-1]; len(l.Rounds) != 3 || l.Last().Cut || l.Last().Review == nil {
		t.Errorf("the last report so far, once the third round ended: %+v", l)
	}
	for _, rd := range r.Rounds {
		if rd.Cut {
			t.Errorf("a round of a run that ended is cut: %+v", rd)
		}
	}
}

func TestOnlyARoundWhoseKamarStoppedIsCut(t *testing.T) {
	for _, c := range []struct {
		name  string
		cause error
		cut   bool
	}{
		{"stopped by the user", errors.New("stopped on request"), false},
		{"its kamar stopped", ErrCut, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			fk := newFake(t)
			fk.set(t, "implementer", `echo '{"type":"system","subtype":"init","session_id":"impl-1"}'; exec sleep 30`)
			f := fk.factory(t, false)
			f.Runner.Grace = 100 * time.Millisecond
			ctx, cancel := context.WithCancelCause(context.Background())
			src := source(t)
			// It stops once its agent has said the session to go on in, however long a loaded computer takes to start it.
			r, err := f.Run(ctx, Task{Source: src, Text: "Add work.txt", Progress: func(Report) {}, OnEvent: func(e agent.Event) {
				if e.Subtype == "init" {
					cancel(c.cause)
				}
			}})
			if err == nil || len(r.Rounds) != 1 || r.Rounds[0].Cut != c.cut {
				t.Fatalf("report = %+v, %v", r, err)
			}
			fk.set(t, "implementer", "true")
			if _, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt", Prior: &r, Reply: "Go on"}); err != nil {
				t.Fatal(err)
			}
			if told := fk.get(t, "prompt-2"); strings.Contains(told, "the kamar running it stopped") != c.cut {
				t.Errorf("going on, the agent was told:\n%s", told)
			}
		})
	}
}

func TestARoundCutWhileItsGatesRunIsLeftCut(t *testing.T) {
	fk := newFake(t)
	f := fk.factory(t, false)
	f.Limits.Rounds = 2
	gating := filepath.Join(fk.state, "gating")
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	go func() {
		for range 400 {
			if _, err := os.Stat(gating); err == nil {
				cancel(ErrCut)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	var last Report
	r, err := f.Run(ctx, Task{Source: source(t), Text: "Add work.txt", Progress: func(r Report) { last = r },
		Gates: []gates.Gate{{Name: "slow", Command: "touch " + gating + " && sleep 30"}}})
	if !errors.Is(err, ErrCut) || len(r.Rounds) != 1 || r.Rounds[0].Number != 1 || !r.Rounds[0].Cut || r.Rounds[0].Gates != nil ||
		r.Rounds[0].Agent.SessionID != "impl-1" {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if len(last.Rounds) != 1 || !last.Rounds[0].Cut {
		t.Errorf("the last report so far = %+v", last)
	}
	if calls := strings.TrimSpace(fk.get(t, "count")); calls != "1" {
		t.Errorf("after the cut, the agent was run %s times", calls)
	}
}
