package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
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

// A task back in the queue keeps the report of the run that could not go on, and kamar task does not say from it that
// it still needs a human.
func TestATaskBackInTheQueueNeedsNoHuman(t *testing.T) {
	r, err := json.Marshal(factory.Report{NeedsHuman: true, Why: agent.ErrSignedOut.Error()})
	if err != nil {
		t.Fatal(err)
	}
	for state, says := range map[store.State]bool{store.Queued: false, store.Running: false, store.NeedsHuman: true} {
		var out bytes.Buffer
		describe(&out, store.Task{ID: "ab12", Source: "/code/api", Text: "Add w1.txt", State: state, Report: r})
		if got := strings.Contains(out.String(), "needs a human: "+agent.ErrSignedOut.Error()); got != says {
			t.Errorf("%s: says it needs a human = %v, want %v:\n%s", state, got, says, out.String())
		}
	}
}
