package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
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
	showPull(&out, p, nil, &watch.Waiting{Base: "main", Behind: 6})
	for _, want := range []string{
		"conflicts with main, and waits for its turn to catch up, behind #6\n",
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

func TestAPullSaysThatTheComputerItsTurnWaitsForIsOff(t *testing.T) {
	var out strings.Builder
	showPull(&out, store.Pull{Repo: "o/api", Pull: github.Pull{Number: 7, State: "open"}}, nil, &watch.Waiting{Base: "main", Behind: 6, Computer: "desk"})
	if want := "conflicts with main, and waits for its turn to catch up, behind #6: desk, where its task goes on, is off\n"; !strings.Contains(out.String(), want) {
		t.Errorf("it says %q, not %q", out.String(), want)
	}
}

func TestEachPassOfTheWatchAnswersTheDecisionsThatWait(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cfg, err := config.Open("")
	if err != nil {
		t.Fatal(err)
	}
	w := &watch.Watcher{Store: st, Config: cfg, Say: func(string) {}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	wake := make(chan struct{}, 1)
	passes := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		watchEvery(ctx, w, time.Hour, func() string { return "" }, st, func(string) {}, wake, nil, func(context.Context) { passes <- struct{}{} })
	}()
	pass := func(which string) {
		select {
		case <-passes:
		case <-time.After(10 * time.Second):
			t.Fatalf("the %s pass did not answer the decisions that wait", which)
		}
	}
	pass("first")
	wake <- struct{}{}
	pass("next")
	cancel()
	<-done
}

func TestDecideEveryAnswersUntilItEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	n := 0
	decideEvery(ctx, time.Millisecond, func(context.Context) {
		if n++; n == 3 {
			cancel()
		}
	})
	if n != 3 {
		t.Errorf("it decided %d times", n)
	}
}
