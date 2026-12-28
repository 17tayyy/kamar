package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

var farewell = factory.Decision{Question: "Should the farewell say adiós or hasta luego?", Context: "Both fit.",
	Options:     []factory.Option{{Label: "adiós", Effect: "Short."}, {Label: "hasta luego", Effect: "Friendlier."}},
	Recommended: 1}

var reviewerStop = factory.Decision{Question: "The reviewer still finds problems after 2 rounds. How does the task go on?",
	Options: []factory.Option{
		{Label: "Another round with what the reviewer asks", Effect: "The agent fixes it.", Do: factory.DoGoOn, Say: "Do another round.\n\n- [major] a.go:1: the problem"},
		{Label: "Open the PR as it is", Effect: "kamar opens it.", Do: factory.DoPublish},
		{Label: "I'll look at it myself", Effect: "It waits.", Do: factory.DoLook},
		{Label: "Cancel the task", Effect: "It ends.", Do: factory.DoCancel},
	}, Recommended: 1}

// waitingOn adds a task that ended in state with its agent's session and worktree, waiting on d.
func waitingOn(t *testing.T, s *Server, state store.State, d factory.Decision, why string) string {
	t.Helper()
	task, err := s.Store.Add(store.Task{Source: src, Text: "Say goodbye"})
	if err != nil {
		t.Fatal(err)
	}
	s.Store.Start(task.ID)
	r := factory.Report{Decision: &d, Worktree: repo.Worktree{Dir: "/w/" + task.ID, Branch: "kamar/" + task.ID},
		Rounds: []factory.Round{{Number: 1, Agent: agent.Result{Text: "Two fit.", SessionID: "s-" + task.ID}}}}
	if state == store.Waiting {
		r.Question = d.Text()
	} else {
		r.NeedsHuman, r.Why = true, why
	}
	report, _ := json.Marshal(r)
	if err := s.Store.Finish(task.ID, state, report, ""); err != nil {
		t.Fatal(err)
	}
	return task.ID
}

func TestATaskShowsTheDecisionItWaitsOn(t *testing.T) {
	s, _ := world(t)
	asks := waitingOn(t, s, store.Waiting, farewell, "")
	stuck := waitingOn(t, s, store.NeedsHuman, reviewerStop, "the reviewer still finds problems after 2 rounds")

	var st statusView
	callOK(t, s, "status", `{}`, &st)
	if len(st.Waiting) != 1 || st.Waiting[0].ID != asks || st.Waiting[0].Decision == nil {
		t.Fatalf("waiting = %+v", st.Waiting)
	}
	d := st.Waiting[0].Decision
	if d.Question != farewell.Question || d.Recommended != 1 || len(d.Options) != 2 || d.Options[1] != (optionView{Option: 2, Label: "hasta luego", Effect: "Friendlier."}) {
		t.Errorf("the decision in the status = %+v", d)
	}
	if st.Waiting[0].Question == "" {
		t.Error("the question in words is gone")
	}
	found := false
	for _, l := range st.Ended {
		if l.ID == stuck {
			found = l.Decision != nil && len(l.Decision.Options) == 4 && l.Decision.Options[0].Label == "Another round with what the reviewer asks"
		}
	}
	if !found {
		t.Errorf("the task that needs a person has no decision in the status: %+v", st.Ended)
	}

	var v taskView
	callOK(t, s, "get_task", `{"id":"`+stuck+`"}`, &v)
	if v.Decision == nil || v.Decision.Recommended != 1 || len(v.Decision.Options) != 4 {
		t.Errorf("get_task's decision = %+v", v.Decision)
	}
	raw, _ := call(t, s, "get_task", `{"id":"`+stuck+`","short":true}`)
	if !strings.Contains(raw, `"decision":`) || strings.Contains(raw, "Do another round") {
		t.Errorf("get_task short:\n%s", raw)
	}
}

func TestAnsweringAnOptionReachesTheAgent(t *testing.T) {
	s, _ := world(t)
	id := waitingOn(t, s, store.Waiting, farewell, "")
	var out map[string]any
	callOK(t, s, "answer_task", `{"id":"`+id+`","option":2,"note":"Keep it lower case."}`, &out)
	if out["state"] != string(store.Queued) || out["chose"] != "hasta luego" {
		t.Errorf("answer_task = %+v", out)
	}
	got, _ := s.Store.Get(id)
	if got.State != store.Queued || got.Reply != "The user chose: hasta luego\n\nThe user adds: Keep it lower case." {
		t.Errorf("the task is %s with %q", got.State, got.Reply)
	}

	id = waitingOn(t, s, store.Waiting, farewell, "")
	callOK(t, s, "answer_task", `{"id":"`+id+`","option":1}`, &out)
	if got, _ := s.Store.Get(id); got.Reply != "The user chose: adiós" {
		t.Errorf("without a note the agent hears %q", got.Reply)
	}

	id = waitingOn(t, s, store.Waiting, farewell, "")
	callOK(t, s, "answer_task", `{"id":"`+id+`","answer":"Neither: say chao."}`, &out)
	if got, _ := s.Store.Get(id); got.State != store.Queued || got.Reply != "Neither: say chao." {
		t.Errorf("in words the agent hears %q", got.Reply)
	}
}

func TestWhatTheUserPicksIsKeptAsWhatTheyAsked(t *testing.T) {
	s, _ := world(t)
	for _, tc := range []struct {
		state    store.State
		decision factory.Decision
		note     string
		want     string
	}{
		{store.Waiting, farewell, "", "adiós"},
		{store.Waiting, farewell, `Keep it lower case.\nAll of it.`, "Keep it lower case."},
		{store.NeedsHuman, reviewerStop, "", "Another round with what the reviewer asks"},
		{store.NeedsHuman, reviewerStop, "Mind the tests.", "Mind the tests."},
	} {
		id := waitingOn(t, s, tc.state, tc.decision, "")
		var out map[string]any
		callOK(t, s, "answer_task", `{"id":"`+id+`","option":1,"note":"`+tc.note+`"}`, &out)
		got, _ := s.Store.Get(id)
		report, _ := json.Marshal(factory.Report{Rounds: []factory.Round{{Number: 1}, {Number: 2, Told: got.Reply}}})
		if err := s.Store.Start(id); err != nil {
			t.Fatal(err)
		}
		if err := s.Store.Finish(id, store.Done, report, ""); err != nil {
			t.Fatal(err)
		}
		m, err := s.Store.Measures([]string{id})
		if err != nil {
			t.Fatal(err)
		}
		if rounds := m[id].Rounds; len(rounds) != 2 || rounds[1].Why != store.WhyUser || rounds[1].Said != tc.want {
			t.Errorf("picking %q with the note %q is kept as %+v, not %q", tc.decision.Options[0].Label, tc.note, rounds, tc.want)
		}
	}
}

func TestAnsweringAnOptionThatDoesNotFit(t *testing.T) {
	s, ids := world(t)
	id := waitingOn(t, s, store.Waiting, farewell, "")
	for _, tc := range []struct{ args, says string }{
		{`{"id":"` + id + `","option":3}`, "has 2 options"},
		{`{"id":"` + id + `","option":5}`, "from 1 to 4"},
		{`{"id":"` + id + `","option":1,"answer":"adiós"}`, "not both"},
		{`{"id":"` + id + `","note":"lower case"}`, "a note goes with an option"},
		{`{"id":"` + id + `"}`, "say in answer"},
		{`{"id":"` + ids["done"] + `","option":1}`, "waits on no decision"},
	} {
		text, failed := call(t, s, "answer_task", tc.args)
		if !failed || !strings.Contains(text, tc.says) {
			t.Errorf("%s: %s", tc.args, text)
		}
	}
	if got, _ := s.Store.Get(id); got.State != store.Waiting {
		t.Errorf("a refused answer moved the task to %s", got.State)
	}
}

func TestTheOptionsOfAStopDoWhatTheySay(t *testing.T) {
	s, _ := world(t)
	var published []string
	s.Publish = func(_ context.Context, t store.Task) (github.Opened, error) {
		published = append(published, t.ID)
		return github.Opened{Number: 9, URL: "https://github.com/acme/api/pull/9"}, nil
	}
	why := "the reviewer still finds problems after 2 rounds"

	again := waitingOn(t, s, store.NeedsHuman, reviewerStop, why)
	var out map[string]any
	callOK(t, s, "answer_task", `{"id":"`+again+`","option":1,"note":"Mind the tests."}`, &out)
	got, _ := s.Store.Get(again)
	if got.State != store.Queued || got.Reply != "The user chose: Another round with what the reviewer asks\n\nDo another round.\n\n- [major] a.go:1: the problem\n\nThe user adds: Mind the tests." {
		t.Errorf("another round: %s with %q", got.State, got.Reply)
	}

	pr := waitingOn(t, s, store.NeedsHuman, reviewerStop, why)
	callOK(t, s, "answer_task", `{"id":"`+pr+`","option":2}`, &out)
	if len(published) != 1 || published[0] != pr || out["url"] != "https://github.com/acme/api/pull/9" {
		t.Errorf("opening the PR: %v, %+v", published, out)
	}
	if text, failed := call(t, s, "answer_task", `{"id":"`+pr+`","option":2,"note":"now"}`); !failed || !strings.Contains(text, "a note would reach nobody") {
		t.Errorf("a note with no agent to hear it: %s", text)
	}

	look := waitingOn(t, s, store.NeedsHuman, reviewerStop, why)
	callOK(t, s, "answer_task", `{"id":"`+look+`","option":3}`, &out)
	if got, _ := s.Store.Get(look); got.State != store.NeedsHuman || !strings.Contains(out["resume"].(string), "claude --resume s-"+look) {
		t.Errorf("looking at it: %s, %+v", got.State, out)
	}

	cancel := waitingOn(t, s, store.NeedsHuman, reviewerStop, why)
	callOK(t, s, "answer_task", `{"id":"`+cancel+`","option":4}`, &out)
	if got, _ := s.Store.Get(cancel); got.State != store.Cancelled || out["state"] != string(store.Cancelled) {
		t.Errorf("cancelling: %s, %+v", got.State, out)
	}
	if got, _ := s.Store.Get(cancel); got.Stopped == nil || got.Stopped.Reason != "" {
		t.Errorf("cancelling in the decision keeps the option as a reason: %+v", got.Stopped)
	}
	if text, failed := call(t, s, "answer_task", `{"id":"`+cancel+`","option":1}`); !failed || !strings.Contains(text, "no longer waits") {
		t.Errorf("choosing again once cancelled: %s", text)
	}
}

func TestADecisionSaysWhenItsAgentCannotGoOn(t *testing.T) {
	s, _ := world(t)
	can := waitingOn(t, s, store.NeedsHuman, reviewerStop, "the reviewer still finds problems after 2 rounds")
	task, _ := s.Store.Add(store.Task{Source: src, Text: "Say goodbye"})
	s.Store.Start(task.ID)
	report, _ := json.Marshal(factory.Report{Decision: &reviewerStop, NeedsHuman: true, Lost: "the computer that ran it was removed"})
	if err := s.Store.Finish(task.ID, store.NeedsHuman, report, ""); err != nil {
		t.Fatal(err)
	}

	var st statusView
	callOK(t, s, "status", `{}`, &st)
	got := map[string]bool{}
	for _, l := range st.Ended {
		if l.Decision != nil {
			got[l.ID] = l.Decision.NoAgent
		}
	}
	if no, ok := got[can]; !ok || no {
		t.Errorf("a task whose agent can go on: no_agent %v, in the status %v", no, ok)
	}
	if no, ok := got[task.ID]; !ok || !no {
		t.Errorf("a task whose agent is lost: no_agent %v, in the status %v", no, ok)
	}
}

func TestATasksReviewNamesTheDecisionsItWasJudgedAgainst(t *testing.T) {
	s, _ := world(t)
	task, _ := s.Store.Add(store.Task{Source: src, Text: "Greet twice"})
	s.Store.Start(task.ID)
	r := factory.Report{Rounds: []factory.Round{{Number: 1, Review: &factory.Review{Summary: "Fine.", Decisions: []string{"greetings-stay-lowercase"}}}}}
	raw, _ := json.Marshal(r)
	s.Store.Finish(task.ID, store.Done, raw, "")
	var out struct {
		Rounds []struct {
			Review struct {
				Decisions []string `json:"decisions"`
			} `json:"review"`
		} `json:"rounds"`
	}
	callOK(t, s, "get_task", `{"id":"`+task.ID+`"}`, &out)
	if len(out.Rounds) != 1 || strings.Join(out.Rounds[0].Review.Decisions, ",") != "greetings-stay-lowercase" {
		t.Errorf("get_task = %+v", out)
	}
}

func TestATaskWhoseLastRoundChangedNothingSaysWhichReviewStands(t *testing.T) {
	s, _ := world(t)
	review := &factory.Review{Findings: []factory.Finding{{File: "a.go", Severity: "major", Problem: "a nil map"}}}
	for _, c := range []struct {
		last factory.Round
		want int
	}{{factory.Round{Number: 2}, 1}, {factory.Round{Number: 2, Review: review}, 0}} {
		task, _ := s.Store.Add(store.Task{Source: src, Text: "Greet twice"})
		s.Store.Start(task.ID)
		report, _ := json.Marshal(factory.Report{NeedsHuman: true, Rounds: []factory.Round{{Number: 1, Review: review}, c.last}})
		s.Store.Finish(task.ID, store.NeedsHuman, report, "")
		var out struct {
			JudgedRound int `json:"judged_round"`
		}
		callOK(t, s, "get_task", `{"id":"`+task.ID+`"}`, &out)
		if out.JudgedRound != c.want {
			t.Errorf("with the last round %+v, the round judged is %d, not %d", c.last, out.JudgedRound, c.want)
		}
		var short struct {
			Verdict struct {
				Findings []factory.Finding `json:"findings"`
			} `json:"verdict"`
			Review *struct {
				Approved bool `json:"approved"`
			} `json:"review"`
		}
		callOK(t, s, "get_task", `{"id":"`+task.ID+`","short":true}`, &short)
		if len(short.Verdict.Findings) != 1 || short.Review == nil || short.Review.Approved {
			t.Errorf("with the last round %+v, its line and its short view say %+v", c.last, short)
		}
		var list []struct {
			ID     string `json:"id"`
			Review *struct {
				Approved bool `json:"approved"`
			} `json:"review"`
		}
		callOK(t, s, "list_tasks", `{}`, &list)
		if len(list) == 0 || list[0].ID != task.ID || list[0].Review == nil || list[0].Review.Approved {
			t.Errorf("with the last round %+v, the list says %+v", c.last, list)
		}
	}
}
