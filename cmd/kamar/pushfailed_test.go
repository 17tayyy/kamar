package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/store"
)

// A task whose branch kamar could not push needs a person, and kamar watch and kamar task say so, with why, not that it
// is done.
func TestATaskWhoseBranchWasNotPushedSaysSo(t *testing.T) {
	why := "updating its pull request: pushing kamar/ab12: git push to https://github.com/acme/api.git: exit status 1: ! [rejected] kamar/ab12 -> kamar/ab12 (stale info)"
	approved := true
	line := newsLine(watched{ID: "ab12", State: string(store.NeedsHuman), Repo: "acme/api", Task: "Add w1.txt", WantsPR: true,
		PR: "https://github.com/acme/api/pull/9", Why: why, GatesPassed: &approved})
	if want := "kamar task ab12 needs a person (acme/api): " + why; line != want {
		t.Errorf("kamar watch says\n%s\nnot\n%s", line, want)
	}
	var out bytes.Buffer
	report(&out, factory.Report{Rounds: []factory.Round{{}}, Commits: []string{"add w1.txt"}, NeedsHuman: true, Why: why})
	if !strings.Contains(out.String(), "needs a human: "+why) || strings.Contains(out.String(), "\ndone\n") {
		t.Errorf("kamar task says:\n%s", out.String())
	}
}

func TestAReportWhoseReviewerDidNotFinishIsNeitherApprovedNorDone(t *testing.T) {
	var out strings.Builder
	report(&out, factory.Report{Rounds: []factory.Round{{Review: &factory.Review{}}}, Commits: []string{"add w1.txt"}})
	if s := out.String(); !strings.Contains(s, "review: no verdict: the reviewer did not finish") || !strings.HasSuffix(s, "not done: the reviewer did not finish\n") {
		t.Errorf("the report says:\n%s", s)
	}
}
