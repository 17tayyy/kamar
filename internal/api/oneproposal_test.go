package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/store"
)

func TestTheOneProposalOfATaskListsOnlyWhatTheUserDecides(t *testing.T) {
	k := setup(t)
	k.pair()
	task, err := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Retry the messages"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := k.s.Store.ReplacePending(store.Proposal{Task: task.ID, Why: "w", Items: []store.Item{
		{Kind: store.ItemIssue, Target: task.ID, Title: "Mark a message sent once it is", Team: "OPS"},
		{Kind: store.ItemNote, Shelf: "me", Task: "retry-budget: Retries share one budget", Note: "BODY-OF-RETRY"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if code, body := k.do("GET", "/api/proposals", ""); code != http.StatusOK || !strings.Contains(body, "Mark a message sent") || strings.Contains(body, "BODY-OF-RETRY") {
		t.Errorf("proposals = %d %s", code, body)
	}
	if code, body := k.do("GET", "/api/proposals?all=1", ""); code != http.StatusOK || !strings.Contains(body, "BODY-OF-RETRY") {
		t.Errorf("all the proposals = %d %s", code, body)
	}
	if n := k.s.notesWaiting(); n != 0 {
		t.Errorf("%d notes wait for the user", n)
	}
	if h := proposalNews(k.s.forUser(p)); h.Count != 1 {
		t.Errorf("the notice says %d items wait", h.Count)
	}
}
