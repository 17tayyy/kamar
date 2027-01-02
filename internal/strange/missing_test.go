package strange

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/store"
)

func TestAnIssueThatIsMissingOrWasLeftIsNotProposedByAnotherReport(t *testing.T) {
	s, _ := setup(t)
	linearThat(t, func(title string, w http.ResponseWriter) bool {
		if !strings.HasPrefix(title, "look for") {
			w.Write([]byte(`{"errors":[{"message":"no room"}]}`))
			return false
		}
		return true
	})
	p := proposed(t, s, "Expire the cache of the sessions")
	if _, err := s.Decide(context.Background(), p.ID, []int{1}, false); err != nil {
		t.Fatal(err)
	}
	waiting, err := Waiting(s.Store, s.Config.Get())
	if err != nil || len(waiting) != 1 || waiting[0].ID != p.ID {
		t.Fatalf("what waits = %+v, %v", waiting, err)
	}
	reportsIt := func(when string) {
		t.Helper()
		other := doneReport(t, s, `{"ReportOnly":true,"Written":"x","Issues":[{"title":"Expire the cache of the sessions","body":"x"}]}`)
		for _, id := range []string{other.ID, p.Items[0].Target} {
			s.Reported(context.Background(), id)
			if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
				t.Errorf("%s the report of task %s proposes it again: %+v", when, id, ps)
			}
		}
	}
	reportsIt("while it waits")
	if _, err := s.LeaveIssues(context.Background(), p.ID); err != nil {
		t.Fatal(err)
	}
	reportsIt("once the user left it uncreated")
}

func TestLeavingAnIssueThatWasNotCreatedCountsAsTurningItDown(t *testing.T) {
	s, _, created := withDefects(t, "OPS")
	task := ends(t, s, learnedReport(sentIsQueued, agreeSent))
	key := s.LinearKey
	s.LinearKey = nil
	p, _ := pendingOne(t, s)
	if _, err := s.Decide(context.Background(), p.ID, []int{1}, false); err != nil {
		t.Fatal(err)
	}
	s.LinearKey = key
	got, err := s.LeaveIssues(context.Background(), p.ID)
	if err != nil || got.Items[0].Made.State != store.IssueLeft || len(*created) != 0 {
		t.Fatalf("leaving it = %+v, %v, with %v created", got.Items, err, *created)
	}
	waits, it := pendingOne(t, s)
	if it.Kind != store.ItemNote || !it.NoIssue || WaitsForUser(s.Config.Get(), waits) {
		t.Errorf("its note does not go to the reviewer of the notes: %+v", it)
	}
	if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteWaiting || n.Proposal != waits.ID {
		t.Errorf("what came of the note = %+v", n)
	}
	ends(t, s, learnedReport(sentIsQueued, agreeSent))
	ps, _ := s.Store.Proposals("", true, 10)
	for _, p := range ps {
		for _, it := range p.Items {
			if it.Kind == store.ItemIssue {
				t.Errorf("another task proposes the issue the user left: %+v", it)
			}
		}
	}
	if _, err := s.LeaveIssues(context.Background(), p.ID); !errors.Is(err, store.ErrDecided) {
		t.Errorf("leaving it twice: %v", err)
	}
}
