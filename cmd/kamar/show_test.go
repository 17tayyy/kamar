package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/factory"
)

func TestTheReportSaysWhenAReviewReadOnlyWhatChangedSinceAnApproval(t *testing.T) {
	var out bytes.Buffer
	r := factory.Report{Rounds: []factory.Round{
		{Number: 1, Tried: true, Verified: "summed by hand.", Review: &factory.Review{Summary: "Does it."}},
		{Number: 2, Kept: 1, Review: &factory.Review{Summary: "Only a test changed.", Since: "1234567890"}},
	}}
	report(&out, r)
	want := "  review: approved. Only a test changed.\n    it read only what changed since 1234567, which was approved before\n" +
		"    nothing that may run changed since: the trial of round 1 stands\n"
	if got := out.String(); !strings.Contains(got, want) || strings.Count(got, "it read only") != 1 {
		t.Errorf("the report:\n%s", got)
	}
	// Where the repository does not say how to try its changes, there is no trial to stand.
	out.Reset()
	r.Rounds[0].Tried = false
	report(&out, r)
	if got := out.String(); !strings.Contains(got, "it read only what changed since 1234567") || strings.Contains(got, "the trial of round") {
		t.Errorf("the report of a change nobody tried:\n%s", got)
	}
}
