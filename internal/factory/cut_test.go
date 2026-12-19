package factory

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/store"
)

// The decision kamar has a cut task wait on, which the store writes without knowing the factory, is one the factory
// reads: good, with options the user's choice acts on; as the factory's own decisions, it asks nothing of the agent's,
// so that the agent hears the user's choice as how to go on, not as an answer.
func TestTheDecisionOfACutTaskIsOneTheFactoryReads(t *testing.T) {
	s, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	cut := func(task store.Task, report string) Report {
		t.Helper()
		if got, ok, err := s.ClaimFor("laptop", "dev-laptop"); err != nil || !ok || got.ID != task.ID {
			t.Fatalf("the laptop claimed %+v, %v, %v", got, ok, err)
		}
		if err := s.Progress(task.ID, json.RawMessage(report)); err != nil {
			t.Fatal(err)
		}
		if n, err := s.Lapse(-time.Second); n != 1 || err != nil {
			t.Fatalf("Lapse = %d, %v", n, err)
		}
		got, _ := s.Get(task.ID)
		var r Report
		if err := json.Unmarshal(got.Report, &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	for _, tc := range []struct {
		name, report string
		times        int
		do           []string
	}{
		{"cut twice in a round", `{"Worktree":{"Dir":"/w/x"},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"},"Cut":true}]}`, 2,
			[]string{DoGoOn, DoLook, DoCancel}},
		{"cut before its agent started", `{"Worktree":{"Dir":"/w/y"}}`, 1, []string{DoLook, DoCancel}},
		{"cut with its worktree gone", `{"Worktree":{"Dir":"/w/z"},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"},"Cut":true}],` +
			`"Lost":"its worktree, /w/z, is gone from the computer that ran it"}`, 2, []string{DoLook, DoCancel}},
	} {
		task, _ := s.Add(store.Task{Source: "/code/api", Text: tc.name, Machine: "laptop"})
		var r Report
		for range tc.times {
			r = cut(task, tc.report)
		}
		if !r.NeedsHuman || r.Decision == nil {
			t.Fatalf("%s: the task waits with %+v", tc.name, r)
		}
		var do []string
		for _, o := range r.Decision.Options {
			do = append(do, o.Do)
		}
		if err := r.Decision.Valid(); err != nil || r.Question != "" || !slices.Equal(do, tc.do) {
			t.Errorf("%s: the decision %+v, %v", tc.name, *r.Decision, err)
		}
		if tc.do[0] == DoGoOn && !strings.HasPrefix(r.Decision.Chosen(1, ""), "The user chose: Go on where it was\n\n"+store.CutGoOn) {
			t.Errorf("%s: going on, its agent hears %q", tc.name, r.Decision.Chosen(1, ""))
		}
	}
}
