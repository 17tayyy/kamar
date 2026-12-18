package main

import (
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/store"
)

// A proposal the reviewer of the notes settled says what came of each item, not that another replaced it.
func TestOutcomesOfAProposalTheReviewerSettled(t *testing.T) {
	var b strings.Builder
	outcomes(&b, store.Proposal{ID: "p1", State: store.Superseded, Items: []store.Item{
		{Kind: store.ItemNote, Kept: true, Outcome: "wrote the note projects/demo/a.md"},
		{Kind: store.ItemNote, Outcome: "dropped by the reviewer of the notes: trivial: says nothing new"},
	}})
	got := b.String()
	for _, want := range []string{"1. wrote the note projects/demo/a.md", "2. dropped by the reviewer of the notes: trivial"} {
		if !strings.Contains(got, want) {
			t.Errorf("outcomes = %q, want %q in it", got, want)
		}
	}
	if strings.Contains(got, "replaced by") {
		t.Errorf("outcomes = %q, says it was replaced", got)
	}

	b.Reset()
	outcomes(&b, store.Proposal{ID: "p2", State: store.Superseded, ReplacedBy: "p3"})
	if got := b.String(); got != "replaced by p3, which carries its items\n" {
		t.Errorf("outcomes of a replaced proposal = %q", got)
	}
}
