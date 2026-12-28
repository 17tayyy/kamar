package api

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/store"
)

func finished(t *testing.T, st *store.Store, text string, state store.State, r factory.Report, why string) store.Task {
	t.Helper()
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	task := ended(t, st, text, store.Done, `{}`)
	if err := st.Finish(task.ID, state, data, why); err != nil {
		t.Fatal(err)
	}
	return task
}

func TestATaskWithNoPullRequestStaysOnTheBoardUntilItIsSettled(t *testing.T) {
	k := setup(t)
	k.pair()
	st := k.s.Store
	failed := reason.Publishing.With("github: 502")
	pull := finished(t, st, "GitHub failed", store.Done, factory.Report{}, failed)
	pushed := factory.Report{}
	why := reason.Publishing.With("pushing kamar/x: refused")
	pushed.MarkUnpushed(why)
	branch := finished(t, st, "Not pushed", store.NeedsHuman, pushed, why)
	fine := finished(t, st, "Fine", store.Done, factory.Report{}, "")
	text := finished(t, st, "Only its text", store.Done, factory.Report{}, reason.UpdatingPull.With("github: 502"))
	other := finished(t, st, "Did not work out", store.NeedsHuman, factory.Report{Why: "x"}, "x")

	read := func() map[string]boardEnded {
		t.Helper()
		code, body := k.do("GET", "/api/board", "")
		var v boardView
		if err := json.Unmarshal([]byte(body), &v); code != http.StatusOK || err != nil {
			t.Fatalf("board = %d %s", code, body)
		}
		out := map[string]boardEnded{}
		for _, c := range v.Ended {
			out[c.Task] = c
		}
		return out
	}
	on := read()
	for id, lacks := range map[string]string{pull.ID: "pull", branch.ID: "branch", fine.ID: "", text.ID: "", other.ID: ""} {
		if on[id].Lacks != lacks {
			t.Errorf("%s lacks %q, not %q", on[id].Title, on[id].Lacks, lacks)
		}
	}
	if c := on[pull.ID]; c.Kind != endedFailed || c.Why != failed {
		t.Errorf("the one GitHub failed for is %+v", c)
	}
	if on[fine.ID].Kind != endedDone || on[text.ID].Kind != endedDone {
		t.Errorf("done ones are %q and %q", on[fine.ID].Kind, on[text.ID].Kind)
	}

	now := k.s.Now
	k.s.Now = func() time.Time { return time.Now().Add(72 * time.Hour) }
	on = read()
	if _, there := on[pull.ID]; !there {
		t.Error("days later, the one with no pull request left on its own")
	}
	if _, there := on[fine.ID]; there {
		t.Error("days later, one that is done is still there")
	}
	k.s.Now = now

	for _, id := range []string{pull.ID, branch.ID} {
		if code, body := k.do("POST", "/api/tasks/"+id+"/leave", "{}"); code != http.StatusOK {
			t.Fatalf("leave = %d %s", code, body)
		}
	}
	if on = read(); on[pull.ID].Task != "" || on[branch.ID].Task != "" {
		t.Error("left as they are, they are still on the board")
	}
	if _, err := st.Get(pull.ID); err != nil {
		t.Errorf("leaving it removed the task: %v", err)
	}
	if code, _ := k.do("POST", "/api/tasks/"+fine.ID+"/leave", "{}"); code != http.StatusConflict {
		t.Errorf("leaving one that lacks nothing = %d", code)
	}
}

func TestTheFrameHasWhatKamarStoppedButTheGuards(t *testing.T) {
	k := setup(t)
	k.pair()
	st := k.s.Store
	for _, kind := range []string{store.AlertGuard, store.AlertNotesReviewer, store.AlertSecretLeak} {
		if err := st.RaiseAlert(store.Alert{Key: kind + ":x", Kind: kind, Fix: "retry", Why: "x", Times: 3, Since: time.Now(), At: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	v := k.frame()
	if len(v.Alerts) != 2 || v.Waiting != 0 || v.Paused {
		t.Fatalf("alerts %+v, waiting %d", v.Alerts, v.Waiting)
	}
	if code, body := k.do("POST", "/api/alerts/retry", `{"key":"secret_leak:x"}`); code != http.StatusOK {
		t.Fatalf("retry = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/queue", `{"paused":true}`); code != http.StatusOK {
		t.Fatalf("pause = %d %s", code, body)
	}
	if v = k.frame(); len(v.Alerts) != 1 || v.Alerts[0].Kind != store.AlertNotesReviewer || !v.Paused {
		t.Errorf("after seeing one and pausing: %+v, paused %v", v.Alerts, v.Paused)
	}
}
