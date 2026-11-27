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
