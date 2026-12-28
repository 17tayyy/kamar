package mcp

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
)

func learnedNote(t *testing.T, name, desc, body string) store.Item {
	t.Helper()
	shelf, content, err := memory.Lesson{Name: name, Description: desc, Kind: "pitfall", Body: body, Everywhere: true, Sources: []string{"file:api/" + name + ".go"}}.Note("")
	if err != nil {
		t.Fatal(err)
	}
	return store.Item{Kind: store.ItemNote, Shelf: shelf, Note: string(content), Task: name + ": " + desc}
}

// leavesNotes has the server's kamar.yaml leave what kamar proposes for the brain to the user.
func leavesNotes(s *Server) {
	c, no := s.Config.Get(), false
	c.ReviewNotes = &no
	s.Config = config.Fixed(c)
}

func TestWhatWaitsForTheReviewerOfTheNotesDoesNotWaitForTheUser(t *testing.T) {
	s, ids := world(t)
	st := &strange.Strange{Store: s.Store, Config: s.Config}
	s.Decide = st.Decide
	issue, err := s.Store.Propose(store.Proposal{Why: "What a report proposes", Items: []store.Item{{Kind: store.ItemIssue, Target: ids["done"], Title: "Cap the retries"}}})
	if err != nil {
		t.Fatal(err)
	}
	var brain store.Proposal
	for i := range 60 {
		name := fmt.Sprintf("trap-%d", i)
		if brain, err = s.Store.Propose(store.Proposal{Why: "A fix", Items: []store.Item{learnedNote(t, name, "A trap", "Mind it.")}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tool := range []string{"status", "what_happened"} {
		for _, args := range []string{`"whole":true`, `"whole":false`} {
			if tool == "what_happened" {
				args += `,"since":"1h"`
			}
			var v struct {
				Proposals []proposalLine `json:"proposals_waiting"`
			}
			callOK(t, s, tool, "{"+args+"}", &v)
			if len(v.Proposals) != 1 || v.Proposals[0].ID != issue.ID {
				t.Errorf("%s {%s} says these wait for the user: %+v", tool, args, v.Proposals)
			}
		}
	}

	// It can still be decided by hand.
	var got proposalView
	callOK(t, s, "decide_proposal", `{"id":"`+brain.ID+`","decision":"approve"}`, &got)
	if got.State != "approved" || !strings.HasPrefix(got.Items[0].Outcome, "wrote the note ") {
		t.Errorf("decided by hand = %+v", got)
	}

	leavesNotes(s)
	var v statusView
	callOK(t, s, "status", `{}`, &v)
	if len(v.Proposals) != 50 {
		t.Errorf("with review_notes off %d wait for the user, not the latest 50", len(v.Proposals))
	}
}

func TestProposalsAreShortInTheStatusAndDecidedOnlyAsTold(t *testing.T) {
	s, ids := world(t)
	leavesNotes(s)
	st := &strange.Strange{Store: s.Store, Config: s.Config}
	s.Decide = st.Decide
	items := []store.Item{
		learnedNote(t, "retry-budget", "Retries share one budget", "BODY-OF-RETRY "+strings.Repeat("x", 3000)),
		learnedNote(t, "no-mocks", "The user wants no mocks", "BODY-OF-MOCKS"),
	}
	p, err := s.Store.ReplacePending(store.Proposal{Task: ids["done"], Why: "What task learned", Items: items}, nil)
	if err != nil {
		t.Fatal(err)
	}

	text, _ := call(t, s, "status", `{}`)
	if strings.Contains(text, "BODY-OF") || strings.Contains(text, "scope: global") {
		t.Errorf("status carries the text of the notes:\n%s", text)
	}
	var v statusView
	callOK(t, s, "status", `{}`, &v)
	if len(v.Proposals) != 1 || v.Proposals[0].ID != p.ID || v.Proposals[0].Task != ids["done"] || len(v.Proposals[0].Items) != 2 {
		t.Fatalf("proposals waiting = %+v", v.Proposals)
	}
	if it := v.Proposals[0].Items[1]; it.N != 2 || it.Name != "no-mocks" || it.Description != "" || it.Shelf != "me" {
		t.Errorf("a note in short = %+v", it)
	}
	var all statusView
	callOK(t, s, "status", `{"whole":true}`, &all)
	if it := all.Proposals[0].Items[1]; it.N != 2 || it.Name != "no-mocks" || it.Description != "The user wants no mocks" || it.Shelf != "me" {
		t.Errorf("a note in the status whole = %+v", it)
	}

	var whole proposalView
	callOK(t, s, "get_proposal", `{"id":"`+p.ID[:5]+`"}`, &whole)
	if whole.State != "pending" || len(whole.Items) != 2 || !strings.Contains(whole.Items[0].Note, "BODY-OF-RETRY") {
		t.Errorf("get_proposal = %+v", whole)
	}

	if text, failed := call(t, s, "decide_proposal", `{"id":"`+p.ID+`","decision":"reject","items":[1]}`); !failed {
		t.Errorf("rejecting some items: %s", text)
	}
	var decided proposalView
	callOK(t, s, "decide_proposal", `{"id":"`+p.ID+`","decision":"approve","items":[2]}`, &decided)
	if decided.State != "approved" || decided.Items[0].Kept || !decided.Items[1].Kept || !strings.Contains(decided.Items[1].Outcome, "wrote the note") {
		t.Errorf("decided = %+v", decided)
	}
	if _, err := s.Store.BrainFile("me/no-mocks.md"); err != nil {
		t.Errorf("the approved note is not in the brain: %v", err)
	}
	if _, err := s.Store.BrainFile("me/retry-budget.md"); err == nil {
		t.Error("a note the user did not approve is in the brain")
	}
	if text, failed := call(t, s, "decide_proposal", `{"id":"`+p.ID+`","decision":"reject"}`); !failed || !strings.Contains(text, "already decided") {
		t.Errorf("deciding twice: %s", text)
	}
	v = statusView{}
	callOK(t, s, "status", `{}`, &v)
	if len(v.Proposals) != 0 {
		t.Errorf("a decided proposal still waits: %+v", v.Proposals)
	}
	if _, err := st.Decide(context.Background(), p.ID, nil, false); err == nil {
		t.Error("decided a proposal twice")
	}
}

func TestAnIssueShowsTheNoteThatGoesWithIt(t *testing.T) {
	s, ids := world(t)
	note := learnedNote(t, "sent-is-queued", "A message marked sent was only queued", "BODY-OF-SENT")
	p, err := s.Store.Propose(store.Proposal{Why: "A defect", Items: []store.Item{{Kind: store.ItemIssue, Target: ids["done"], Title: "Mark a message sent once it is",
		Body: "It is marked when it is queued.", Team: "OPS", Shelf: note.Shelf, Note: note.Note}}})
	if err != nil {
		t.Fatal(err)
	}
	for whole, says := range map[string]string{"false": "", "true": "A message marked sent was only queued"} {
		var v statusView
		callOK(t, s, "status", `{"whole":`+whole+`}`, &v)
		if len(v.Proposals) != 1 {
			t.Fatalf("proposals waiting = %+v", v.Proposals)
		}
		it := v.Proposals[0].Items[0]
		if it.Kind != store.ItemIssue || it.Title != "Mark a message sent once it is" || it.Team != "OPS" || it.WithNote == nil ||
			*it.WithNote != (withNote{Name: "sent-is-queued", Description: says, Shelf: "me"}) {
			t.Errorf("status whole=%s shows the issue as %+v, with the note %+v", whole, it, it.WithNote)
		}
	}
	if text, _ := call(t, s, "status", `{"whole":true}`); strings.Contains(text, "BODY-OF-SENT") {
		t.Errorf("status carries the text of the note:\n%s", text)
	}
	var got proposalView
	callOK(t, s, "get_proposal", `{"id":"`+p.ID+`"}`, &got)
	if it := got.Items[0]; it.Title != "Mark a message sent once it is" || it.Body != "It is marked when it is queued." || !strings.Contains(it.Note, "BODY-OF-SENT") {
		t.Errorf("get_proposal shows %+v", it)
	}
}

func TestTheOneProposalOfATaskShowsTheUserOnlyWhatTheyDecide(t *testing.T) {
	s, ids := world(t)
	note := learnedNote(t, "sent-is-queued", "A message marked sent was only queued", "BODY-OF-SENT")
	p, err := s.Store.ReplacePending(store.Proposal{Task: ids["done"], Why: "What task learned", Items: []store.Item{
		{Kind: store.ItemIssue, Target: ids["done"], Title: "Mark a message sent once it is", Team: "OPS", Shelf: note.Shelf, Note: note.Note},
		{Kind: store.ItemTask, Target: ids["done"], Task: "A lint that fails on a bare retry"},
		learnedNote(t, "retry-budget", "Retries share one budget", "BODY-OF-RETRY")}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var v statusView
	callOK(t, s, "status", `{}`, &v)
	if len(v.Proposals) != 1 || len(v.Proposals[0].Items) != 2 || v.Proposals[0].Items[0].WithNote == nil || v.Proposals[0].Items[1].N != 2 {
		t.Errorf("status shows what waits as %+v", v.Proposals)
	}
	var got proposalView
	callOK(t, s, "get_proposal", `{"id":"`+p.ID+`"}`, &got)
	if len(got.Items) != 3 || !strings.Contains(got.Items[0].Note, "BODY-OF-SENT") || !strings.Contains(got.Items[2].Note, "BODY-OF-RETRY") {
		t.Errorf("get_proposal shows %+v", got.Items)
	}
	if got.Items[0].ForReviewer || got.Items[1].ForReviewer || !got.Items[2].ForReviewer {
		t.Errorf("get_proposal does not mark the reviewer's note alone: %+v", got.Items)
	}
	s.Decide = (&strange.Strange{Store: s.Store, Config: s.Config}).Decide
	if text, failed := call(t, s, "decide_proposal", `{"id":"`+p.ID+`","decision":"approve","items":[3]}`); !failed || !strings.Contains(text, "its reviewer settles") {
		t.Errorf("approving only the reviewer's note: %s", text)
	}
	leavesNotes(s)
	callOK(t, s, "status", `{}`, &v)
	if len(v.Proposals) != 1 || len(v.Proposals[0].Items) != 3 {
		t.Errorf("with review_notes off status shows what waits as %+v", v.Proposals)
	}
}
