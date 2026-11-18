package factory

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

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
			var once sync.Once
			src := source(t)
			r, err := f.Run(ctx, Task{Source: src, Text: "Add work.txt", Progress: func(Report) {
				once.Do(func() { time.AfterFunc(300*time.Millisecond, func() { cancel(c.cause) }) })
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
