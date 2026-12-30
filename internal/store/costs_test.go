package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// spentReport is a report whose runs cost 2 and, in the same session, 2.5 in all, and 0.25 to review.
const spentReport = `{"Rounds":[{"Agent":{"SessionID":"s","Subtype":"success","CostUSD":2}},{"Agent":{"SessionID":"s","Subtype":"success","CostUSD":2.5},"Review":{"Agent":{"CostUSD":0.25}}}]}`

func costsOf(t *testing.T, s *Store) string {
	t.Helper()
	kept, err := many(s.read, `SELECT task, usd FROM task_costs ORDER BY task`, func(row scanner) (string, error) {
		var id string
		var usd sql.NullFloat64
		err := row.Scan(&id, &usd)
		if !usd.Valid {
			return id + "=none", err
		}
		return fmt.Sprintf("%s=%g", id, usd.Float64), err
	})
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprint(kept)
}

func TestWhatATaskCostIsKeptHoweverItEnds(t *testing.T) {
	s, _ := open(t)
	started := func() string {
		task, err := s.Add(Task{Source: "a", Text: "x"})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Start(task.ID); err != nil {
			t.Fatal(err)
		}
		return task.ID
	}
	cost := func(id string) (float64, bool) {
		t.Helper()
		c, err := s.Costs([]string{id, "nope"})
		if err != nil {
			t.Fatal(err)
		}
		usd, ok := c[id]
		return usd, ok
	}
	want := func(id string, usd float64, known bool, what string) {
		t.Helper()
		if got, ok := cost(id); got != usd || ok != known {
			t.Errorf("%s cost %g (%v), not %g (%v)", what, got, ok, usd, known)
		}
	}
	for _, state := range []State{Done, NotDone, NeedsHuman, Failed, Cancelled} {
		id := started()
		if err := s.Finish(id, state, json.RawMessage(spentReport), ""); err != nil {
			t.Fatal(err)
		}
		want(id, 2.75, true, "one that ended "+string(state))
	}
	for _, report := range []string{``, `null`, `{"Rounds":[{"Agent":{"Subtype":"success","CostUSD":0}}]}`, `not json`} {
		id := started()
		if err := s.Finish(id, Done, json.RawMessage(report), ""); err != nil {
			t.Fatal(err)
		}
		want(id, 0, false, "one that said "+report)
	}

	settled := started()
	if err := s.Finish(settled, NeedsHuman, nil, ""); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.Settle(settled, NeedsHuman, json.RawMessage(spentReport)); !ok || err != nil {
		t.Fatal(ok, err)
	}
	want(settled, 2.75, true, "one settled")
	left := started()
	if err := s.Finish(left, Failed, nil, ""); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.Leave(left, Failed, json.RawMessage(spentReport), "look"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	want(left, 2.75, true, "one left to a person")

	gone := started()
	if err := s.Progress(gone, json.RawMessage(spentReport)); err != nil {
		t.Fatal(err)
	}
	want(gone, 0, false, "one that runs")
	if n, err := s.Abandon("kamar stopped", func(int) bool { return false }); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	want(gone, 2.75, true, "one its kamar left running")

	asked := started()
	if err := s.Finish(asked, Waiting, json.RawMessage(spentReport), ""); err != nil {
		t.Fatal(err)
	}
	want(asked, 0, false, "one that waits for an answer")
	if err := s.Drop(asked, Stop{By: StopByUser}); err != nil {
		t.Fatal(err)
	}
	want(asked, 2.75, true, "one dropped as it waited")
	queued := started()
	if err := s.Finish(queued, Waiting, json.RawMessage(spentReport), ""); err != nil {
		t.Fatal(err)
	}
	if err := s.Answer(queued, "go on"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Cancel(queued, Stop{By: StopByUser}); err != nil {
		t.Fatal(err)
	}
	want(queued, 2.75, true, "one cancelled in the queue")

	if err := s.Delete(gone); err != nil {
		t.Fatal(err)
	}
	want(gone, 0, false, "one removed")
}

func TestADatabaseFromBeforeGetsTheCostOfTheTasksThatEnded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kamar.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	var before []migration
	for _, m := range migrations {
		if m.name != "202612240044-create-task-costs" {
			before = append(before, m)
		}
	}
	if err := applyMigrations(db, before); err != nil {
		t.Fatal(err)
	}
	for id, of := range map[string][2]string{"a": {"done", spentReport}, "b": {"failed", spentReport}, "c": {"cancelled", ""}, "d": {"done", "not json"}, "e": {"running", spentReport}, "f": {"backlog", ""}} {
		if _, err := db.Exec(`INSERT INTO tasks (id, source, text, state, report, created_at, finished_at) VALUES (?, 'a', 'x', ?, ?, '2026-12-01T10:00:00Z', '2026-12-01T11:00:00Z')`,
			id, of[0], of[1]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO pulls (repo, number, pull, updated_at) VALUES ('acme/api', 1, '{"number":1,"state":"closed","merged":"2026-12-01T12:00:00+01:00"}', '2026-12-05T10:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := costsOf(t, s), "[a=2.75 b=2.75 c=none d=none]"; got != want {
			t.Errorf("the costs kept are %s, not %s", got, want)
		}
		at := time.Date(2026, 12, 1, 11, 0, 0, 0, time.UTC)
		if pulls, err := s.PullsEnded(at, at.Add(time.Minute)); err != nil || len(pulls) != 1 {
			t.Errorf("the pull requests of then are %v %v", pulls, err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// The queries of the history go by the indexes made for them.
func TestTheHistoryReadsPullRequestsByWhenTheyEnded(t *testing.T) {
	s, _ := open(t)
	for query, index := range map[string]string{
		`SELECT repo FROM pulls WHERE ` + endedAt + ` >= julianday('2026-12-01') AND ` + endedAt + ` <= julianday('2026-12-02')`: "pulls_ended",
		`SELECT repo FROM pulls WHERE task_id != '' AND task_id IN (SELECT value FROM json_each('["a"]'))`:                       "pulls_task",
		`SELECT ` + pullColumns + ` FROM pulls WHERE json_extract(pull, '$.state') = 'open' ORDER BY updated_at DESC`:            "pulls_open",
	} {
		plan, err := many(s.read, `EXPLAIN QUERY PLAN `+query, func(row scanner) (string, error) {
			var a, b, c int
			var detail string
			return detail, row.Scan(&a, &b, &c, &detail)
		})
		if err != nil || !strings.Contains(strings.Join(plan, " "), index) {
			t.Errorf("%s goes by %v, not by %s (%v)", query, plan, index, err)
		}
	}
}
