package store

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/reason"
)

func reviewing(t *testing.T, s *Store) Task {
	t.Helper()
	task, err := s.AddPullReview(Task{Source: "/code/api", Text: "Review of acme/api#8", Machine: AnyMachine},
		PullReview{Repo: "acme/api", Number: 8, SHA: "abc", Base: "main", Ask: json.RawMessage(`{"number":8}`)}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func TestATaskThatReviewsAPullRequestLeavesTheTasksWithWhatCameOfIt(t *testing.T) {
	for name, c := range map[string]struct {
		end       func(s *Store, id string) error
		state, in string
	}{
		"done": {func(s *Store, id string) error {
			return s.Finish(id, Done, json.RawMessage(`{"PullReview":{"verdict":"merge"}}`), "")
		}, ReviewDone, "merge"},
		"failed": {func(s *Store, id string) error {
			return s.Finish(id, Failed, json.RawMessage(`{}`), "it broke")
		}, ReviewFailed, "it broke"},
		"stopped": {func(s *Store, id string) error {
			if _, err := s.Cancel(id, Stop{By: StopByUser}); err != nil {
				return err
			}
			return s.Finish(id, Cancelled, json.RawMessage(`{}`), "stopped")
		}, ReviewStopped, "stopped"},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := open(t)
			id := reviewing(t, s).ID
			must(t, s.Start(id))
			if got, err := s.Get(id); err != nil || got.Reviews != "acme/api#8" {
				t.Fatalf("the task reviews %q: %v", got.Reviews, err)
			}
			must(t, c.end(s, id))
			if left, err := s.List(10); err != nil || len(left) != 0 {
				t.Errorf("the tasks still have it: %+v, %v", left, err)
			}
			r, err := s.PullReviewOfTask(id)
			if err != nil || r.State != c.state || !strings.Contains(string(r.Result)+r.Why, c.in) || r.Ended.IsZero() {
				t.Errorf("the review is %+v, %v", r, err)
			}
		})
	}
}

func TestAReviewItsComputerCutStartsAnewAndCancelledInTheQueueIsStopped(t *testing.T) {
	s, _ := open(t)
	id := reviewing(t, s).ID
	must(t, s.Finish(id, Cancelled, json.RawMessage(`{}`), "")) // Nobody runs it: nothing to requeue.
	id = reviewing(t, s).ID
	if _, err := s.Cancel(id, Stop{By: StopByKamar}); err != nil {
		t.Fatal(err)
	}
	if r, err := s.PullReviewOfTask(id); err != nil || r.State != ReviewStopped {
		t.Errorf("cancelled in the queue, the review is %+v, %v", r, err)
	}
	id = reviewing(t, s).ID
	_, err := s.db.Exec(`UPDATE tasks SET state = 'running', worker = 'w', machine = 'desk', ran_on = 'desk', lease = ? WHERE id = ?`, stamp(time.Now()), id)
	must(t, err)
	must(t, s.Finish(id, Cancelled, json.RawMessage(`{"ID":"x"}`), reason.WorkerStopped.Text()))
	if got, err := s.Get(id); err != nil || got.State != Queued || got.Reviews == "" {
		t.Errorf("cut by its computer, its task is %+v, %v", got, err)
	}
	if r, _ := s.PullReviewOfTask(id); r.State != ReviewOpen {
		t.Errorf("cut by its computer, the review is %+v", r)
	}
}
