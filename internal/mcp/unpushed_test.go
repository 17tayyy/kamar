package mcp

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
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
		if unpushed {
			r.MarkUnpushed("publishing: pushing kamar/x: refused")
		} else {
			r.NeedsHuman, r.Why = true, "the reviewer changed files"
		}
		data, _ := json.Marshal(r)
		st.Finish(task.ID, store.NeedsHuman, data, r.Why)
		var v struct {
			Unpushed bool `json:"unpushed"`
		}
		callOK(t, s, "get_task", `{"id":"`+task.ID+`"}`, &v)
		if v.Unpushed != unpushed {
			t.Errorf("a task whose push failed %v says unpushed %v", unpushed, v.Unpushed)
		}
	}
}
