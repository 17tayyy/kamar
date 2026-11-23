package mcp

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/metrics"
	"github.com/17tayyy/kamar/internal/store"
)

func TestATaskSaysWhatCameOfTheNotesItLearned(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	task, _ := st.Add(store.Task{Source: src, Text: "Retry webhooks"})
	st.Start(task.ID)
	r, _ := json.Marshal(factory.Report{Commits: []string{"c"}, Rounds: []factory.Round{{Number: 1}},
		Learned:      []memory.Lesson{{Name: "retry-budget"}, {Name: "i18n-trap"}, {Name: "fresh"}, {Name: "later"}},
		NoteVerdicts: []memory.NoteVerdict{{Name: "fresh", Reason: "trivial", Why: "only here"}},
		NoteReview:   &agent.Result{Subtype: "success", SessionID: "notes", CostUSD: 0.2}})
	st.Finish(task.ID, store.Done, r, "")
	st.SetLearned(task.ID, []store.LearnedNote{
		{Name: "retry-budget", Shelf: "api", Outcome: store.NoteKept, Path: "projects/api/retry-budget.md", Why: "true", Stale: time.Now()},
		{Name: "i18n-trap", Shelf: "api", Outcome: store.NoteDropped, Reason: "ya-en-docs", Why: "CLAUDE.md says it."}})

	s := &Server{Store: st, Config: config.Fixed(config.Config{Repos: []config.Repo{{Source: src}}})}
	var v struct {
		Notes []learnedView `json:"notes"`
		Cost  metrics.Cost  `json:"cost"`
	}
	callOK(t, s, "get_task", `{"id":"`+task.ID+`"}`, &v)
	want := []learnedView{
		{Name: "retry-budget", Shelf: "api", Outcome: "kept", Path: "projects/api/retry-budget.md", Why: "true", Stale: true},
		{Name: "i18n-trap", Shelf: "api", Outcome: "dropped", Reason: "ya-en-docs", Why: "CLAUDE.md says it."},
		{Name: "fresh", Outcome: "dropped", Reason: "trivial", Why: "only here"},
		{Name: "later", Outcome: "proposed"},
	}
	if len(v.Notes) != len(want) {
		t.Fatalf("get_task's notes = %+v", v.Notes)
	}
	for i := range want {
		if v.Notes[i] != want[i] {
			t.Errorf("note %d = %+v, want %+v", i, v.Notes[i], want[i])
		}
	}
	if p := v.Cost.Parts[len(v.Cost.Parts)-1]; p.Part != metrics.PartNotes || p.USD != 0.2 {
		t.Errorf("the reviewer of the notes' cost = %+v", v.Cost.Parts)
	}

	var h struct {
		Notes []learnedView `json:"notes_learned"`
	}
	callOK(t, s, "what_happened", `{"since":"1h"}`, &h)
	if len(h.Notes) != 4 || h.Notes[1].Task != task.ID || h.Notes[1].Reason != "ya-en-docs" {
		t.Errorf("what_happened's notes = %+v", h.Notes)
	}

	var rep metrics.Report
	callOK(t, s, "get_metrics", `{"weeks":1,"tasks":true}`, &rep)
	if all := rep.Summaries[0]; all.NotesKept != 1 || all.NotesStale != 1 || rep.Tasks[0].NotesKept != 1 {
		t.Errorf("trust's notes = kept %d, stale %d", all.NotesKept, all.NotesStale)
	}
}
