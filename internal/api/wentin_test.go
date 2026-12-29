package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/store"
)

// afterMerge are tasks whose pull request merged on Monday, which went on after and ended without making it an hour ago,
// by what they went on for.
func (k *kit) afterMerge(source string) map[string]string {
	k.t.Helper()
	merged, last := historyNow.AddDate(0, 0, -1), historyNow.Add(-time.Hour)
	gone := reason.WorktreeGone.With("stat /data/worktrees/x: no such file or directory")
	stamp := func(at time.Time) string { return at.Format(time.RFC3339) }
	out := map[string]string{}
	for i, c := range []struct {
		name  string
		state store.State
		why   string
		went  func(id string)
	}{
		{"kamar", store.Failed, gone, func(id string) { k.replied(id, store.Done, store.ByKamar, 2, stamp(last)) }},
		{"kamar stopped it", store.NeedsHuman, reason.Conflicts.Text("n", 3, "base", "main", "times", 3), func(id string) { k.replied(id, store.Done, store.ByUser, 2, stamp(merged.Add(-time.Hour))) }},
		{"the user", store.Failed, gone, func(id string) { k.replied(id, store.Failed, store.ByUser, 2, stamp(last)) }},
		{"the user as it merged", store.NotDone, reason.NoChanges.Text(), func(id string) { k.replied(id, store.Done, store.ByUser, 2, stamp(merged.Add(-time.Minute))) }},
		{"the user at work", store.Failed, gone, func(id string) {
			k.replied(id, store.Done, store.ByKamar, 2, stamp(last.Add(-time.Minute)))
			k.exec(`INSERT INTO task_messages (task, text, at) VALUES (?, 'the other table', ?)`, id, stamp(last))
		}},
		{"the base may be broken", store.NeedsHuman, reason.BaseBroken.With("main may be broken now", "n", 6, "base", "main"), func(id string) { k.replied(id, store.Done, store.ByKamar, 2, stamp(last)) }},
	} {
		id := fmt.Sprintf("%08d", i+1)
		more := pr(source, i+1)
		more["error"] = c.why
		k.ended(id, c.state, last, more)
		k.closed(source, i+1, id, "kamar", "main", merged)
		c.went(id)
		out[id] = c.name
	}
	return out
}

func TestATryOfKamarsAfterTheMergeDoesNotUndoThatItWentIn(t *testing.T) {
	k := setupHistory(t)
	names := k.afterMerge("acme/web")
	in := map[string]bool{"kamar": true, "kamar stopped it": true}

	board := map[string]boardEnded{}
	for _, c := range k.board("").Ended {
		board[names[c.Task]] = c
	}
	rows := map[string]historyRow{}
	for _, d := range k.history("").Days {
		for _, r := range d.Rows {
			rows[names[r.Task]] = r
		}
	}
	for id, name := range names {
		// One that went in is of yesterday, which the board no longer has.
		if c, on := board[name]; on == in[name] || on && (c.Kind != endedFailed || !c.AfterMerge) {
			t.Errorf("%s: on the board %t, as %q, after the merge %t", name, on, c.Kind, c.AfterMerge)
		}
		r := rows[name]
		want, day := historyFailed, historyNow.Add(-time.Hour)
		if in[name] {
			want, day = historyProduction, historyNow.AddDate(0, 0, -1)
		}
		if r.Kind != want || !r.At.Equal(day) || r.AfterMerge == in[name] || in[name] && r.Why != "" {
			t.Errorf("%s: in the history it is %q of %s, after the merge %t: %s", name, r.Kind, r.At, r.AfterMerge, r.Why)
		}
		code, body := k.do("GET", "/api/work/"+id, "")
		var v struct {
			WentIn bool `json:"went_in"`
		}
		if err := json.Unmarshal([]byte(body), &v); code != http.StatusOK || err != nil || v.WentIn != in[name] {
			t.Errorf("%s: open, it says that it went in %t: %d %v", name, v.WentIn, code, err)
		}
	}
	if n := k.history("").Counts.Failed; n != 4 {
		t.Errorf("the history counts %d that did not work out, not 4", n)
	}
	failed := 0
	for _, r := range k.performance("").Slow {
		if r.Row == slowFailed {
			failed = len(r.Works)
		}
	}
	if failed != 4 {
		t.Errorf("performance counts %d that did not work out, not 4", failed)
	}
}

func TestAScheduledTaskWhosePullRequestMergedWentWellWhateverKamarTriedAfter(t *testing.T) {
	k := setupHistory(t)
	names := k.afterMerge("acme/web")
	how := map[string]string{}
	for id, name := range names {
		sc := k.scheduled(name, config.When{Kind: "week", Days: []string{"mon"}, At: "09:00"}, historyNow)
		k.ran(sc, historyNow.AddDate(0, 0, -1), store.ByTime, id, "")
	}
	for _, sc := range k.auto().Schedules {
		how[sc.Name] = sc.Runs[len(sc.Runs)-1].How
	}
	want := map[string]string{"kamar": howPull, "kamar stopped it": howPull, "the user": howFailed, "the user as it merged": howUnchanged, "the user at work": howFailed,
		"the base may be broken": howFailed}
	if fmt.Sprint(how) != fmt.Sprint(want) {
		t.Errorf("their last time went\n%v\nnot\n%v", how, want)
	}
}

func TestATryOfKamarsAfterTheMergeTellsNothing(t *testing.T) {
	k, ps, now := newsKit(t)
	gone := reason.WorktreeGone.With("stat /data/worktrees/x: no such file or directory")
	for i, by := range []string{store.ByKamar, store.ByUser} {
		id := fmt.Sprintf("000000c%d", i+1)
		more := pr("acme/api", i+80)
		more["error"] = gone
		k.addRaw(id, store.Failed, `{}`, now.Add(-2*time.Minute), more)
		k.closed("acme/api", i+80, id, "kamar", "main", now.Add(-time.Hour))
		k.replied(id, store.Done, by, 2, now.Add(-3*time.Minute).Format(time.RFC3339))
	}
	got := k.look(ps, now.Add(20*time.Second))
	if len(got) != 1 || got[0].Type != config.NoticeFailed || got[0].URL != "/tasks/000000c2" {
		t.Errorf("it told %+v, and not only that what the user asked did not work out", got)
	}
}
