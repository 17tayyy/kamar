package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
)

func TestAPullShowsWhatChangedSinceItsBriefBefore(t *testing.T) {
	b := factory.Brief{Summary: "Retries webhooks.", Why: "ENG-1.", SHA: "bbbbbbbbbb", Before: "aaaaaaaaaa", Since: "It stops after five tries.",
		Changes:  []factory.BriefChange{{Area: "webhooks", What: "retry", Files: []string{"retry.go"}}},
		Risks:    []factory.BriefRisk{{Level: "high", Area: "webhooks", What: "Duplicates.", New: true}, {Level: "low", What: "A log line."}},
		Resolved: []factory.BriefResolved{{BriefRisk: factory.BriefRisk{Level: "high", What: "It retries forever."}, How: "It stops after five."}},
		Error:    "the briefer stopped: error_max_turns"}
	data, _ := json.Marshal(b)
	p := store.Pull{Repo: "o/api", Pull: github.Pull{Number: 7, Title: "Retry", State: "open", HeadSHA: "cccccccccc"}, Brief: data, BriefSHA: "cccccccccc"}
	var out strings.Builder
	showPull(&out, p, nil)
	for _, want := range []string{
		"the brief of the latest commit failed: the briefer stopped: error_max_turns; this one read bbbbbbb",
		"since the brief of aaaaaaa: It stops after five tries.",
		"webhooks: retry (retry.go)",
		"[high, new] webhooks: Duplicates.",
		"[low] A log line.",
		"resolved since the brief of aaaaaaa:\n  - [high] It retries forever.\n    It stops after five.",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("kamar pr lacks %q:\n%s", want, out.String())
		}
	}
	out.Reset()
	listPull(&out, p, nil)
	if !strings.Contains(out.String(), "since the brief of aaaaaaa: 1 new risk, 1 resolved") {
		t.Errorf("kamar prs says:\n%s", out.String())
	}
}
