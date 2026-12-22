package store

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/github"
)

func TestPullsAndTheirBriefs(t *testing.T) {
	s, _ := open(t)
	now := time.Now().UTC().Truncate(time.Second)
	live := github.Pull{Number: 3, Title: "Fix the pager", State: "open", HeadSHA: "h1", Updated: now}
	merged := github.Pull{Number: 2, Title: "Retry webhooks", State: "closed", MergeCommit: "m2", Merged: &now, Updated: now.Add(-time.Hour)}
	if err := s.SavePull(Pull{Repo: "acme/api", Pull: live, Files: []github.File{{Path: "pager.go"}}, TaskID: "ab12"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SavePull(Pull{Repo: "acme/api", Pull: merged}); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetPull("acme/api", 3)
	if err != nil || got.Pull.Title != "Fix the pager" || got.TaskID != "ab12" || len(got.Files) != 1 || !got.Stale() {
		t.Fatalf("GetPull = %+v, %v", got, err)
	}
	if err := s.SetBrief("acme/api", 3, "h1", json.RawMessage(`{"summary":"x"}`)); err != nil {
		t.Fatal(err)
	}
	live.HeadSHA, live.Title = "h1", "Fix the pager, again"
	s.SavePull(Pull{Repo: "acme/api", Pull: live})
	got, _ = s.GetPull("acme/api", 3)
	if got.Stale() || string(got.Brief) != `{"summary":"x"}` || got.Pull.Title != "Fix the pager, again" {
		t.Errorf("saving a pull request again lost its brief: %+v", got)
	}
	live.HeadSHA = "h2"
	s.SavePull(Pull{Repo: "acme/api", Pull: live})
	if got, _ := s.GetPull("acme/api", 3); !got.Stale() {
		t.Error("a brief of an older commit is not stale")
	}
	if all, _ := s.Pulls("", false, 10); len(all) != 2 || all[0].Pull.Number != 3 {
		t.Errorf("Pulls = %+v", all)
	}
	if opened, _ := s.Pulls("acme/api", true, 10); len(opened) != 1 || opened[0].Pull.Number != 3 {
		t.Errorf("open Pulls = %+v", opened)
	}
	if _, err := s.GetPull("acme/api", 9); !errors.Is(err, ErrNotFound) {
		t.Errorf("an unknown pull request: %v", err)
	}
	if err := s.SetBrief("acme/api", 9, "x", nil); err == nil {
		t.Error("a brief was kept for an unknown pull request")
	}
}

func TestReleasesAndSyncs(t *testing.T) {
	s, _ := open(t)
	at := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	s.SaveRelease(Release{Repo: "acme/api", Name: "v1.2.0", SHA: "s2", At: at, Pulls: []int{2, 5}})
	s.SaveRelease(Release{Repo: "acme/api", Name: "v1.1.0", SHA: "s1", At: at.Add(-24 * time.Hour)})
	rs, err := s.Releases("acme/api", 10)
	if err != nil || len(rs) != 2 || rs[0].Name != "v1.2.0" || len(rs[0].Pulls) != 2 || rs[1].Pulls == nil {
		t.Errorf("Releases = %+v, %v", rs, err)
	}
	if got, _ := s.Synced("acme/api"); !got.IsZero() {
		t.Errorf("a repository never synced was synced at %v", got)
	}
	s.SetSynced("acme/api", at)
	if got, _ := s.Synced("acme/api"); !got.Equal(at) {
		t.Errorf("Synced = %v", got)
	}
}

func TestThePullRequestsToDecideAreTheOpenOnesAndThoseWithAnAnswerToPost(t *testing.T) {
	s, _ := open(t)
	for i, state := range []string{"open", "closed", "closed", "closed"} {
		must(t, s.SavePull(Pull{Repo: "o/r", Pull: github.Pull{Number: i + 1, State: state}}))
	}
	must(t, s.AnswerPull(PullAnswer{Repo: "o/r", Number: 3, ID: "d1", Choice: AnswerTalk, Draft: "Why this way?"}))
	must(t, s.AnswerPull(PullAnswer{Repo: "o/r", Number: 4, ID: "d1", Choice: AnswerTalk}))
	got, err := s.PullsToDecide()
	var numbers []int
	for _, p := range got {
		numbers = append(numbers, p.Pull.Number)
	}
	slices.Sort(numbers)
	if err != nil || !slices.Equal(numbers, []int{1, 3}) {
		t.Errorf("to decide = %v, %v", numbers, err)
	}
}
