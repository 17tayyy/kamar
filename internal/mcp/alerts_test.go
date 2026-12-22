package mcp

import (
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
)

func TestAnotherProjectCannotTryAgainTheCheckOfAPullRequestOfThisOne(t *testing.T) {
	s, _ := world(t)
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{
		{Source: src, Base: "main", Project: "Acme"},
		{Source: "/code/web", Project: "Web"},
	}})
	now := time.Now().UTC()
	for _, a := range []store.Alert{
		{Key: "merge_check:acme/api#7", Kind: store.AlertMergeCheck, Name: "acme/api#7", Repo: "acme/api", Fix: "retry", Why: "setup failed", Times: 3, Since: now, At: now},
		{Key: "no_computer:acme/api#8", Kind: store.AlertNoComputer, Name: "acme/api#8", Repo: "acme/api", Machine: "old-desk", Fix: "computer", Times: 1, Since: now, At: now},
	} {
		if err := s.Store.RaiseAlert(a); err != nil {
			t.Fatal(err)
		}
	}
	s.Project = "Web"
	for _, key := range []string{"merge_check:acme/api#7", "no_computer:acme/api#8"} {
		if text, failed := call(t, s, "retry_alert", `{"key":"`+key+`"}`); !failed || !strings.Contains(text, "no alert") {
			t.Errorf("the Web project tried %s again: %s", key, text)
		}
		if a, err := s.Store.AlertOf(key); err != nil || a == nil {
			t.Errorf("the Web project cleared %s: %v, %v", key, a, err)
		}
	}
	s.Project = "Acme"
	for _, key := range []string{"merge_check:acme/api#7", "no_computer:acme/api#8"} {
		if text, failed := call(t, s, "retry_alert", `{"key":"`+key+`"}`); failed {
			t.Errorf("the Acme project could not try %s again: %s", key, text)
		}
		if a, err := s.Store.AlertOf(key); err != nil || a != nil {
			t.Errorf("%s after Acme tried it again: %v, %v", key, a, err)
		}
	}
}

func TestAProjectHearsTheReviewerOfTheNotesStoppedWithoutTheNotesItNames(t *testing.T) {
	s, _ := world(t)
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: src, Base: "main", Project: "Acme"}}})
	now := time.Now().UTC()
	if err := s.Store.RaiseAlert(store.Alert{Key: store.AlertNotesReviewer, Kind: store.AlertNotesReviewer, Name: "the reviewer of the notes",
		Fix: "retry", Why: "the agent gave no verdict, on me/salary.md (proposal 1a2b3c4d)", Times: 4, Since: now, At: now}); err != nil {
		t.Fatal(err)
	}
	for project, names := range map[string]bool{"": true, "Acme": false} {
		s.Project = project
		text, failed := call(t, s, "status", `{}`)
		if failed || !strings.Contains(text, store.AlertNotesReviewer) || strings.Contains(text, "me/salary.md") != names {
			t.Errorf("status for the project %q names the note: %v, not %v:\n%s", project, !names, names, text)
		}
	}
}
