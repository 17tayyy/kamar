package strange

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/memory/note"
	"github.com/17tayyy/kamar/internal/store"
)

func TestTheDecisionsOfAProjectReachItsTasksWithLearningOff(t *testing.T) {
	s, _ := setup(t)
	no := false
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: apiSource}}, Learn: &no, ReviewNotes: &no})
	s.Store.PutBrain("remotes.yaml", []byte("acme/api:\n  project: api\n"), "", "pc", "push")
	s.Store.PutBrain("projects/api/deploy.md", []byte(deployNote), "", "pc", "push")
	s.Store.PutBrain("projects/api/retry.md", []byte(strings.Replace(deployNote, "kind: decision", "kind: pitfall", 1)), "", "pc", "push")
	task, _ := s.Store.Add(store.Task{Source: apiSource, Text: "Retry webhooks"})
	got := s.DecisionsFor(context.Background(), task)
	if len(got) != 1 || got["projects/api/deploy.md"] != deployNote {
		t.Errorf("the decisions of the task = %v", got)
	}
	if notes := s.DecisionNotes(context.Background(), "acme/api"); len(notes) != 1 || notes[0].Name != "deploy" {
		t.Errorf("the decisions of a pull request's repository = %+v", notes)
	}
}

func TestADecisionOfAPullRequestRewritesTheNoteOfItsName(t *testing.T) {
	s, _ := setup(t)
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: apiSource}}, Strange: config.Strange{Language: "es"}})
	s.Store.PutBrain("remotes.yaml", []byte("acme/api:\n  project: api\n"), "", "pc", "push")
	s.Store.PutBrain("projects/api/deploy.md", []byte(deployNote), "", "pc", "push")
	p := store.Pull{Repo: "acme/api", Pull: github.Pull{Number: 3, Title: "Deploy", URL: "https://github.com/acme/api/pull/3"}, Files: []github.File{{Path: "deploy.sh"}}}
	id, err := s.ProposeDecision(context.Background(), Decided{Pull: p, Kept: "Deploy on tags", Rejected: "deploy on every push"})
	if err != nil {
		t.Fatal(err)
	}
	pr, _ := s.Store.GetProposal(id)
	if len(pr.Items) != 1 || pr.Items[0].Path != "" || pr.Items[0].Shelf != "api" || !strings.Contains(pr.Why, "acme/api#3") {
		t.Fatalf("the proposal = %+v", pr)
	}
	n, err := note.Parse([]byte(pr.Items[0].Note))
	if err != nil || n.Name != "deploy-on-tags" || n.Scope != "project:api" || strings.Join(n.AppliesTo, ",") != "deploy.sh" || !strings.Contains(n.Body, "Descartado: deploy on every push") {
		t.Errorf("the note = %+v %v", n, err)
	}

	id, err = s.ProposeDecision(context.Background(), Decided{Pull: p, Subject: "The greeting is in uppercase.", Kept: "lowercase, as now", Rejected: "The greeting is in uppercase.", Changed: true})
	pr, _ = s.Store.GetProposal(id)
	if n, err := note.Parse([]byte(pr.Items[0].Note)); err != nil || n.Name != "the-greeting-is-in-uppercase" || n.Description != "lowercase, as now, en vez de: The greeting is in uppercase." {
		t.Errorf("the note of a decision changed = %+v %v", n, err)
	}

	id, err = s.ProposeDecision(context.Background(), Decided{Pull: p, Kept: "deploy", Rejected: "x"})
	if pr, _ := s.Store.GetProposal(id); err != nil || len(pr.Items) != 1 || pr.Items[0].Path != "projects/api/deploy.md" || pr.Items[0].Sha == "" {
		t.Errorf("a decision named as a note the shelf has = %+v %v", pr.Items, err)
	}
}

func TestADecisionThatKeepsToTheBrainsConfirmsItsNote(t *testing.T) {
	s, _ := setup(t)
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: apiSource}}})
	s.Store.PutBrain("remotes.yaml", []byte("acme/api:\n  project: api\n"), "", "pc", "push")
	s.Store.PutBrain("projects/api/deploy.md", []byte(deployNote), "", "pc", "push")
	cites := &memory.DecisionNote{Path: "projects/api/deploy.md", Name: "deploy", Description: "Deploys on tags"}
	p := store.Pull{Repo: "acme/api", Pull: github.Pull{Number: 3, Title: "Deploy", URL: "https://github.com/acme/api/pull/3"}}
	id, err := s.ProposeDecision(context.Background(), Decided{Pull: p, Subject: "It deploys on tags.", Kept: "It deploys on tags.", Rejected: "on every push", Cites: cites, Why: "Tags are reviewed."})
	if err != nil {
		t.Fatal(err)
	}
	pr, _ := s.Store.GetProposal(id)
	n, err := note.Parse([]byte(pr.Items[0].Note))
	if len(pr.Items) != 1 || pr.Items[0].Path != "projects/api/deploy.md" || err != nil || n.Description != "Deploys on tags" ||
		!slices.Contains(n.Sources, "https://github.com/acme/api/pull/3") || !strings.Contains(n.Body, "Tags.") || !strings.Contains(n.Body, "Tags are reviewed.") {
		t.Errorf("the confirmed note = %+v %+v %v", pr.Items, n, err)
	}
}
