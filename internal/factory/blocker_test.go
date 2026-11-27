package factory

import (
	"strings"
	"testing"
)

func TestTheFirstBlockerSaysWhereAndWhatInALine(t *testing.T) {
	got, ok := firstBlocker([]Finding{
		{File: "a.go", Line: 3, Severity: "minor", Problem: "a name"},
		{File: "b.go", Line: 9, Severity: "major", Problem: "the map is nil\nwhen it is read"},
	})
	if !ok || got != "b.go:9 the map is nil when it is read" {
		t.Errorf("firstBlocker = %q, %v", got, ok)
	}
	if got, ok := firstBlocker([]Finding{{File: "c.go", Severity: "blocker", Problem: strings.Repeat("x", 300)}}); !ok || len([]rune(got)) != len("c.go ")+161 {
		t.Errorf("a long problem = %q", got)
	}
	if _, ok := firstBlocker([]Finding{{File: "a.go", Severity: "minor", Problem: "x"}}); ok {
		t.Error("a minor finding blocks")
	}
}

func TestWhatARoundLacksSaysTheFirstAndHowManyMore(t *testing.T) {
	if got := lacking([]string{"point 2:\n  no file proves it", "point 3"}); got != ": point 2: no file proves it (and 1 more)" {
		t.Errorf("lacking = %q", got)
	}
	if got := lacking([]string{"point 1"}); got != ": point 1" {
		t.Errorf("one = %q", got)
	}
	if got := lacking(nil); got != "" {
		t.Errorf("nothing = %q", got)
	}
}
