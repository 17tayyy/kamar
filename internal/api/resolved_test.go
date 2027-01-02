package api

import (
	"net/http"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

func TestTheBoardHasWhatTheUserSettledToday(t *testing.T) {
	k := setupHistory(t)
	st := k.s.Store
	now := historyNow.Add(7 * time.Hour)
	k.at(now)
	ago := func(hours int) time.Time { return now.Add(-time.Duration(hours) * time.Hour) }
	stamp := func(at time.Time) string { return at.UTC().Format(time.RFC3339) }

	// Merged by a person, merged by kamar alone, and merged yesterday.
	for i, at := range []time.Time{ago(1), ago(2), ago(20)} {
		id := []string{"00000001", "00000002", "00000003"}[i]
		k.ended(id, store.Done, at.Add(-time.Hour), pr("acme/api", 11+i))
		k.closed("acme/api", 11+i, id, "ann", "main", at)
	}
	if err := st.SetFlag(watch.MergedAlone+"00000002", "acme/api#12"); err != nil {
		t.Fatal(err)
	}
	// One that asked and one that failed go on by the user, another by kamar, and one was told twice.
	reply := func(task string, after store.State, by string, at time.Time) {
		k.exec(`INSERT INTO task_replies (task, after, by, at) VALUES (?, ?, ?, ?)`, task, after, by, stamp(at))
	}
	for _, id := range []string{"00000004", "00000005", "00000006"} {
		k.addRaw(id, store.Running, "", ago(6), nil)
	}
	reply("00000004", store.Waiting, store.ByUser, ago(3))
	reply("00000005", store.Failed, store.ByUser, ago(5))
	reply("00000005", store.Done, store.ByUser, ago(4))
	reply("00000006", store.Failed, store.ByKamar, ago(3))
	// A proposal approved and another dropped, and one for the brain, which the user does not see.
	for i, items := range [][]store.Item{
		{{Kind: store.ItemTask, Repo: "acme/api", Source: listSource, Task: "Fix it"}},
		{{Kind: store.ItemIssue, Repo: "acme/api", Title: "Slow search"}},
		{{Kind: store.ItemNote, Shelf: "backend", Note: "x"}},
	} {
		p, err := st.Propose(store.Proposal{Why: "w", Items: items})
		if err != nil {
			t.Fatal(err)
		}
		state := []store.ProposalState{store.Approved, store.Rejected, store.Approved}[i]
		k.exec(`UPDATE proposals SET state = ?, decided_at = ? WHERE id = ?`, state, stamp(ago(7+i)), p.ID)
	}

	// Two that did not make it left as they are, one of them before it ended so again, and two dropped, one of which asked.
	for i, id := range []string{"00000007", "00000008"} {
		k.ended(id, store.Failed, ago(12+i), nil)
		if err := st.SetFlag(leftFlag+id, stamp(ago(12))); err != nil {
			t.Fatal(err)
		}
		k.exec(`UPDATE flags SET updated_at = ? WHERE name = ?`, stamp(ago(9)), leftFlag+id)
	}
	for i, report := range []string{`{"Question": "Which one?"}`, `{}`} {
		id := []string{"00000009", "00000010"}[i]
		k.ended(id, store.Cancelled, ago(10), nil)
		k.exec(`UPDATE tasks SET report = ?, stopped = ? WHERE id = ?`, report, `{"by": "user", "at": "`+stamp(ago(10))+`"}`, id)
	}

	v := k.board("")
	got := titles(v.Resolved, func(r boardResolved) string { return r.Title + ":" + r.How })
	if want := "Pull 11:merged, Do number 4:answered, Do number 5:changes, Fix it:approved, Slow search:dropped, Do number 7:left, Do number 9:dropped"; got != want {
		t.Fatalf("what the user settled is\n%s\nnot\n%s", got, want)
	}
	if r := v.Resolved[0]; r.Task != "00000001" || r.Pull != "acme/api#11" || r.Project != "api" || !r.At.Equal(ago(1)) {
		t.Errorf("the one merged is %+v", r)
	}
}

func TestATaskThatDidNotMakeItIsLeftSoUntilItEndsSoAgain(t *testing.T) {
	k := setupHistory(t)
	k.pair()
	for i, state := range []store.State{store.Failed, store.NotDone, store.NeedsHuman} {
		k.ended([]string{"00000001", "00000002", "00000003"}[i], state, historyNow.AddDate(0, 0, -3).Add(time.Duration(i)*time.Hour), nil)
	}
	left := func() string {
		return titles(k.board("").Ended, func(c boardEnded) string { return c.Task[7:] })
	}
	for _, id := range []string{"00000001", "00000002"} {
		if code, body := k.do("POST", "/api/tasks/"+id+"/leave", "{}"); code != http.StatusOK {
			t.Fatalf("leaving %s = %d %s", id, code, body)
		}
	}
	if got := left(); got != "3" {
		t.Fatalf("with two left as they are, the board has %s", got)
	}
	// It went on and did not make it again, which is news.
	k.exec(`UPDATE tasks SET finished_at = ? WHERE id = ?`, historyNow.Add(-time.Hour).UTC().Format(time.RFC3339), "00000002")
	if got := left(); got != "2, 3" {
		t.Errorf("once one ends so again, the board has %s", got)
	}
}
