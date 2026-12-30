package mcp

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

// reviewedWorld is a kamar whose project reviews the pull requests of bob, with #30 of theirs open.
func reviewedWorld(t *testing.T) *Server {
	t.Helper()
	s, _ := world(t)
	rp := config.Repo{Source: "https://github.com/acme/api.git", Project: "Acme"}
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{rp}, Projects: []config.Project{{Name: "Acme", ReviewsOf: []string{"bob"}}}})
	pull := github.Pull{Number: 30, Title: "Pages", Author: "bob", State: "open", Head: "b30", HeadSHA: "abc", Base: "main", Updated: time.Now()}
	if err := s.Store.SavePull(store.Pull{Repo: "acme/api", Pull: pull}); err != nil {
		t.Fatal(err)
	}
	return s
}

func endReview(t *testing.T, s *Server, v factory.PullReview) {
	t.Helper()
	task, err := s.Store.AddPullReview(store.Task{Source: "https://github.com/acme/api.git", Text: "Review"},
		store.PullReview{Repo: "acme/api", Number: 30, SHA: v.SHA, Base: v.Base, Ask: json.RawMessage(`{}`)}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Store.Start(task.ID); err != nil {
		t.Fatal(err)
	}
	var running []taskLine
	callOK(t, s, "list_tasks", `{"state":"running"}`, &running)
	if i := slices.IndexFunc(running, func(l taskLine) bool { return l.ID == task.ID }); i < 0 || running[i].Reviews != "acme/api#30" || running[i].WantsPR {
		t.Errorf("the review does not show among the tasks at work as one: %+v", running)
	}
	data, _ := json.Marshal(factory.Report{PullReview: &v})
	if err := s.Store.Finish(task.ID, store.Done, data, ""); err != nil {
		t.Fatal(err)
	}
}

func TestGetPullGivesTheReviewWhole(t *testing.T) {
	s := reviewedWorld(t)
	var none pullView
	callOK(t, s, "get_pull", `{"repo":"acme/api","number":30}`, &none)
	if none.Review != nil {
		t.Errorf("a pull request nobody looked at has the review %+v", none.Review)
	}
	minor := factory.PullFinding{Finding: factory.Finding{File: "pager.go", Line: 4, Severity: "minor", Problem: "a typo", Fix: "mend it"}, Checked: "read it"}
	for _, verdict := range []string{factory.PullMerge, factory.PullChange, factory.PullClose} {
		full := factory.PullReview{SHA: "abc", Base: "main", Verdict: verdict, Summary: "It pages.", Findings: []factory.PullFinding{minor},
			Comment: "Please mend the typo.", Deploy: "Run the migration", Unchecked: []string{"the app"},
			Decisions: []factory.PullDecision{{Question: "Keep the old pages?", Options: []factory.PullOption{{Label: "Yes", Effect: "Both stay"}, {Label: "No"}}, Recommended: 1}},
			Ran:       []factory.PullRan{{Command: "go test ./...", Result: "ok"}}}
		endReview(t, s, full)
		var v pullView
		callOK(t, s, "get_pull", `{"repo":"acme/api","number":30}`, &v)
		if v.Review == nil || v.Review.State != watch.ReviewedNow || !v.Review.Current || v.Review.Review == nil {
			t.Fatalf("the review is %+v", v.Review)
		}
		want, _ := json.Marshal(full)
		if got, _ := json.Marshal(v.Review.Review); string(got) != string(want) {
			t.Errorf("get_pull gives\n%s\nand not\n%s", got, want)
		}
	}
	// With new commits, the review it has is of an earlier one.
	p, _ := s.Store.GetPull("acme/api", 30)
	p.Pull.HeadSHA = "def"
	if err := s.Store.SavePull(p); err != nil {
		t.Fatal(err)
	}
	var v pullView
	callOK(t, s, "get_pull", `{"repo":"acme/api","number":30}`, &v)
	if v.Review.State == watch.ReviewedNow || v.Review.Current || v.Review.Review == nil {
		t.Errorf("the review of an earlier commit stands as %+v", v.Review)
	}
}

func TestReviewPullAsksForTheReviewOfAChosenPersonsPullRequest(t *testing.T) {
	s := reviewedWorld(t)
	woken := 0
	s.WakeWatcher = func() { woken++ }
	var got struct{ Review watch.ReviewNow }
	callOK(t, s, "review_pull", `{"repo":"acme/api","number":30}`, &got)
	kept, _, err := s.Store.PullReviewStateOf("acme/api", 30)
	if err != nil || kept.Asked.IsZero() || !got.Review.Asked || got.Review.State != watch.ReviewQueued || woken != 1 {
		t.Errorf("asked by hand, its review is %+v, kept as %+v, %v", got.Review, kept, err)
	}
	for number, why := range map[string]string{"7": "task", "6": "not open"} {
		if text, failed := call(t, s, "review_pull", `{"repo":"acme/api","number":`+number+`}`); !failed || !strings.Contains(text, why) {
			t.Errorf("asking for the review of #%s says %q", number, text)
		}
	}
	s.Config = config.Fixed(config.Config{Repos: s.Config.Get().Repos})
	if text, failed := call(t, s, "review_pull", `{"repo":"acme/api","number":30}`); !failed || !strings.Contains(text, "bob") {
		t.Errorf("asking for the review of someone nobody chose says %q", text)
	}
}

func TestEditRepoChoosesWhosePullRequestsKamarReviews(t *testing.T) {
	s := reviewedWorld(t)
	var got struct{ Before, After repoSettings }
	callOK(t, s, "edit_repo", `{"repo":"acme/api","reviews_of":["ada","@bob","Ada"]}`, &got)
	if !slices.Equal(got.Before.ReviewsOf, []string{"bob"}) || !slices.Equal(got.After.ReviewsOf, []string{"ada", "bob"}) {
		t.Errorf("the people went from %q to %q", got.Before.ReviewsOf, got.After.ReviewsOf)
	}
	if text, failed := call(t, s, "edit_repo", `{"repo":"acme/api","reviews_of":["dependabot[bot]"]}`); !failed {
		t.Errorf("a bot can be chosen: %s", text)
	}
	if people := s.Config.Get().ProjectNamed("Acme").ReviewsOf; !slices.Equal(people, []string{"ada", "bob"}) {
		t.Errorf("kamar.yaml has %q", people)
	}
	callOK(t, s, "edit_repo", `{"repo":"acme/api","reviews_of":[]}`, &got)
	if len(got.After.ReviewsOf) != 0 {
		t.Errorf("nobody chosen, the people are %q", got.After.ReviewsOf)
	}
}
