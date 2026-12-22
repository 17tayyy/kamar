package mcp

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/store"
)

// A task that needs a person because kamar could not push its branch says so, for the web to offer to push it again.
func TestATaskWhoseBranchWasNotPushedSaysSo(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s := &Server{Store: st, Config: config.Fixed(config.Config{Repos: []config.Repo{{Source: src}}})}
	for _, unpushed := range []bool{true, false} {
		task, _ := st.Add(store.Task{Source: src, Text: "Retry webhooks"})
		st.Start(task.ID)
		r := factory.Report{Commits: []string{"c"}, Rounds: []factory.Round{{Number: 1}}}
		code := reason.Publishing
		if unpushed {
			r.MarkUnpushed("publishing: pushing kamar/x: refused")
		} else {
			r.NeedsHuman, r.Why = true, "the reviewer changed files"
			code = reason.ReviewerChangedFiles
		}
		data, _ := json.Marshal(r)
		st.Finish(task.ID, store.NeedsHuman, data, r.Why)
		var v struct {
			Unpushed bool        `json:"unpushed"`
			WhyCode  reason.Code `json:"why_code"`
		}
		callOK(t, s, "get_task", `{"id":"`+task.ID+`"}`, &v)
		if v.Unpushed != unpushed {
			t.Errorf("a task whose push failed %v says unpushed %v", unpushed, v.Unpushed)
		}
		if v.WhyCode != code {
			t.Errorf("a task that ended as %q has the code %q, not %q", r.Why, v.WhyCode, code)
		}
	}
}

// A task whose push failed and that the user cancelled has no branch to push again: it no longer says unpushed, and
// its page offers to try it again instead.
func TestACancelledTaskWhoseBranchWasNotPushedNoLongerSaysSo(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s := &Server{Store: st, Config: config.Fixed(config.Config{Repos: []config.Repo{{Source: src}}})}
	task, _ := st.Add(store.Task{Source: src, Text: "Retry webhooks"})
	st.Start(task.ID)
	r := factory.Report{Commits: []string{"c"}, Rounds: []factory.Round{{Number: 1}}}
	r.MarkUnpushed("publishing: pushing kamar/x: refused")
	data, _ := json.Marshal(r)
	st.Finish(task.ID, store.NeedsHuman, data, r.Why)
	var cancelled map[string]any
	callOK(t, s, "cancel_task", `{"id":"`+task.ID+`"}`, &cancelled)
	var v struct {
		State    string `json:"state"`
		Unpushed bool   `json:"unpushed"`
	}
	callOK(t, s, "get_task", `{"id":"`+task.ID+`"}`, &v)
	if v.State != string(store.Cancelled) || v.Unpushed {
		t.Errorf("a task whose push failed, cancelled, = %+v", v)
	}
}
