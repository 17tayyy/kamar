package mcp

import (
	"context"
	"strings"
	"testing"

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

func TestProposalsAreShortInTheStatusAndDecidedOnlyAsTold(t *testing.T) {
	s, ids := world(t)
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
