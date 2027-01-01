package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/exetest"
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
	b.Why = ""
	p.Brief, _ = json.Marshal(b)
	out.Reset()
	if showPull(&out, p, nil, nil); strings.Contains(out.String(), "why:") {
		t.Errorf("with a brief that gives no reason, kamar pr says:\n%s", out.String())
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

// The review of a pull request starts with kamar's brief of it, which the same pass writes first.
func TestAPassBriefsAPullRequestBeforeItReviewsIt(t *testing.T) {
	// A GitHub in a folder: nothing here leaves the computer.
	hub := t.TempDir()
	was := config.GitHubNow()
	config.UseGitHub(config.GitHub{Web: "file://" + hub, API: "http://127.0.0.1:1"})
	t.Cleanup(func() { config.UseGitHub(was) })
	src := filepath.Join(hub, "acme", "api.git")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", src, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "--quiet", "--initial-branch=main")
	git("commit", "--quiet", "--allow-empty", "-m", "start")
	git("commit", "--quiet", "--allow-empty", "-m", "pages")
	head := git("rev-parse", "HEAD")
	git("update-ref", "refs/pull/8/head", head)
	git("reset", "--quiet", "--hard", "HEAD~1")
	at := time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch path := r.URL.Path; {
		case path == "/repos/acme/api":
			fmt.Fprint(w, `{"private":true,"visibility":"private"}`)
		case path == "/repos/acme/api/pulls":
			fmt.Fprintf(w, `[{"number":8,"title":"Pages","user":{"login":"bob"},"state":"open","head":{"ref":"b8","sha":%q},"base":{"ref":"main"},"created_at":%q,"updated_at":%q}]`, head, at, at)
		case path == "/repos/acme/api/pulls/8":
			fmt.Fprintf(w, `{"state":"open","mergeable":null,"head":{"sha":%q}}`, head)
		case strings.HasSuffix(path, "/check-runs"):
			fmt.Fprint(w, `{"total_count":0,"check_runs":[]}`)
		case strings.HasSuffix(path, "/status"):
			fmt.Fprint(w, `{"total_count":0,"statuses":[]}`)
		default:
			fmt.Fprint(w, `[]`)
		}
	}))
	defer api.Close()
	bin := filepath.Join(t.TempDir(), "claude")
	exetest.Write(t, bin, `#!/bin/sh
cat > /dev/null
echo '{"type":"result","subtype":"success","is_error":false,"result":"x","session_id":"b","num_turns":1,"structured_output":{"summary":"It adds pages.","why":"Because.","changes":[],"decisions":[],"risks":[],"check":[],"beyond":"","mixed":""}}'
`)
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SetServerSlots(1); err != nil {
		t.Fatal(err)
	}
	var said []string
	say := func(s string) { said = append(said, s) }
	w := &watch.Watcher{Store: st, Say: say, Factory: factory.Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: bin}},
		Config: config.Fixed(config.Config{Repos: []config.Repo{{Source: src, Project: "Acme"}}, Projects: []config.Project{{Name: "Acme", ReviewsOf: []string{"bob"}}}}),
		GitHub: func(context.Context, string) (github.Repo, github.Client, error) {
			return github.Repo{Owner: "acme", Name: "api"}, github.Client{Token: "tok", API: api.URL}, nil
		}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	wake := make(chan struct{}, 1)
	wake <- struct{}{}
	passes := 0
	watchEvery(ctx, w, time.Hour, func() string { return "" }, st, say, wake, nil, func(context.Context) {
		if passes++; passes == 2 {
			cancel()
		}
	})
	open, err := st.OpenPullReviews()
	if err != nil || len(open) != 1 {
		t.Fatalf("after a pass the reviews are %+v, %v: %q", open, err, said)
	}
	var ask factory.PullAsk
	if err := json.Unmarshal(open[0].Ask, &ask); err != nil || !strings.Contains(ask.Brief, "It adds pages.") {
		t.Errorf("the review starts with the brief %q, %v: %q", ask.Brief, err, said)
	}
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

// A brief loses its risks once its commit is approved, also while the plan or an update keeps kamar's agents from starting.
func TestAPassTakesTheRisksOffWhatWasApprovedWhileNoAgentCanStart(t *testing.T) {
	for name, held := range map[string]struct {
		plan   string
		update bool
	}{"the plan is held": {plan: "the plan has 2 % left"}, "kamar updates itself": {update: true}} {
		t.Run(name, func(t *testing.T) {
			st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			task, err := st.Add(store.Task{Source: "/src/api", Text: "Retry", WantsPR: true})
			if err != nil {
				t.Fatal(err)
			}
			report, _ := json.Marshal(factory.Report{ID: task.ID, Rounds: []factory.Round{{Number: 1, Review: &factory.Review{Summary: "Right.", Head: "abc"}}}})
			if err := errors.Join(st.Start(task.ID), st.Finish(task.ID, store.Done, report, "")); err != nil {
				t.Fatal(err)
			}
			brief, _ := json.Marshal(factory.Brief{SHA: "abc", Summary: "Retries webhooks.", Review: factory.BriefUnapproved,
				Risks: []factory.BriefRisk{{Level: "high", What: "Duplicates."}}, Check: []string{"the backoff"}})
			p := store.Pull{Repo: "acme/api", TaskID: task.ID, Pull: github.Pull{Number: 7, Title: "Retry", State: "open", HeadSHA: "abc"}}
			if err := errors.Join(st.SavePull(p), st.SetBrief("acme/api", 7, "abc", brief)); err != nil {
				t.Fatal(err)
			}
			if held.update {
				if err := st.HoldServer("an update"); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			wake := make(chan struct{}, 1)
			wake <- struct{}{}
			passes := 0
			watchEvery(ctx, &watch.Watcher{Store: st, Config: config.Fixed(config.Config{}), Say: func(string) {}}, time.Hour,
				func() string { return held.plan }, st, func(string) {}, wake, nil, func(context.Context) {
					if passes++; passes == 2 {
						cancel()
					}
				})
			got, err := st.GetPull("acme/api", 7)
			var b factory.Brief
			if err != nil || json.Unmarshal(got.Brief, &b) != nil || !b.Approved() || len(b.Risks) != 0 || len(b.Check) != 0 || b.Summary == "" {
				t.Errorf("after a pass the brief is %s, %v", got.Brief, err)
			}
		})
	}
}

// A pull request kamar's reviewer approved has nothing to say of risks in the terminal, and still who touches its files.
func TestTheTerminalTellsNoRisksOfWhatKamarsReviewerApproved(t *testing.T) {
	b := factory.Brief{Summary: "Retries webhooks.", Before: "aaaaaaaaaa", Since: "It stops after five tries.", SHA: "bbbbbbbbbb",
		Risks: []factory.BriefRisk{{Level: "high", What: "Duplicates.", New: true}}, Check: []string{"the backoff"},
		Resolved: []factory.BriefResolved{{BriefRisk: factory.BriefRisk{Level: "high", What: "It retries forever."}}}}
	told := func() string {
		data, _ := json.Marshal(b)
		p := store.Pull{Repo: "o/api", Pull: github.Pull{Number: 7, Title: "Retry", State: "open", HeadSHA: "bbbbbbbbbb"}, Brief: data, BriefSHA: "bbbbbbbbbb"}
		var out strings.Builder
		listPull(&out, p, []int{8})
		showPull(&out, p, []int{8}, nil)
		return out.String()
	}
	says := []string{"high risk: Duplicates.", "1 new risk, 1 resolved", "\nrisks:", "look closely at", "It retries forever."}
	for _, want := range says {
		if got := told(); !strings.Contains(got, want) {
			t.Errorf("one nobody approved lacks %q:\n%s", want, got)
		}
	}
	b.Settle()
	got := told()
	for _, not := range append(says, "risk", "resolved") {
		if strings.Contains(got, not) {
			t.Errorf("one approved says %q:\n%s", not, got)
		}
	}
	if !strings.Contains(got, "touches the same files as #8") || !strings.Contains(got, "Retries webhooks.") {
		t.Errorf("one approved says:\n%s", got)
	}
}

// Until it is written again, the brief of a commit its reviewer no longer approves does not pass for one of an older commit.
func TestTheTerminalSaysWhenABriefIsToBeWrittenAgain(t *testing.T) {
	data, _ := json.Marshal(factory.Brief{Summary: "Retries webhooks.", SHA: "bbbbbbbbbb", Review: factory.BriefApproved})
	p := store.Pull{Repo: "o/api", Pull: github.Pull{Number: 7, Title: "Retry", State: "open", HeadSHA: "bbbbbbbbbb"}, Brief: data}
	var list, show strings.Builder
	listPull(&list, p, nil)
	showPull(&show, p, nil, nil)
	for _, got := range []string{list.String(), show.String()} {
		if !strings.Contains(got, "no longer approves") || strings.Contains(got, "older commit") {
			t.Errorf("it says:\n%s", got)
		}
	}
}
