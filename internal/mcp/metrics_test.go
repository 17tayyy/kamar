package mcp

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/metrics"
	"github.com/17tayyy/kamar/internal/store"
)

func TestMetricsSayWhatPartOfTheWorkWentWithoutAPerson(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	passed := []gates.Outcome{{Gate: gates.Gate{Name: "test"}, OK: true}}
	approved := &factory.Review{Summary: "Fine."}
	run := func(text string, state store.State, failure string, rounds ...factory.Round) string {
		task, err := st.Add(store.Task{Source: src, Text: text, WantsPR: true})
		if err != nil {
			t.Fatal(err)
		}
		st.Start(task.ID)
		r, _ := json.Marshal(factory.Report{Rounds: rounds, Commits: []string{"c"}})
		st.Finish(task.ID, state, r, failure)
		return task.ID
	}
	costed := *approved
	costed.Agent = agent.Result{Subtype: "success", CostUSD: 0.5, Tokens: agent.Tokens{Input: 1, Output: 2, CacheWrite: 3, CacheRead: 4}}
	alone := run("Alone", store.Done, "", factory.Round{Number: 1, Gates: passed, Review: &costed,
		Agent: agent.Result{Subtype: "success", CostUSD: 1.5, Tokens: agent.Tokens{Input: 10, Output: 20, CacheWrite: 30, CacheRead: 40}}})
	st.SetPR(alone, 7, "https://github.com/acme/api/pull/7")
	merged := time.Now().Add(time.Hour)
	st.SavePull(store.Pull{Repo: "acme/api", TaskID: alone, Pull: github.Pull{Number: 7, State: "closed", URL: "https://github.com/acme/api/pull/7", Merged: &merged}})

	asked := run("Asked", store.Waiting, "", factory.Round{Number: 1, Asked: "Which table?"})
	if err := st.Answer(asked, "The new one"); err != nil {
		t.Fatal(err)
	}
	st.Start(asked)
	r, _ := json.Marshal(factory.Report{Commits: []string{"c"}, Rounds: []factory.Round{{Number: 1, Asked: "Which table?"},
		{Number: 2, Told: "The new one", Gates: passed, Review: approved}}})
	st.Finish(asked, store.Done, r, "")
	st.SetPR(asked, 8, "https://github.com/acme/api/pull/8")
	failed := run("Failed", store.Failed, "the agent did not finish: exit status 2", factory.Round{Number: 1, Agent: agent.Result{Subtype: "success", CostUSD: 0.25}})

	s := &Server{Store: st, Config: config.Fixed(config.Config{Repos: []config.Repo{{Source: src}}})}
	var rep metrics.Report
	callOK(t, s, "get_metrics", `{"weeks":2,"tasks":true,"repo":"acme/api"}`, &rep)
	if len(rep.Weeks) != 2 || len(rep.Summaries) != 3 || len(rep.Tasks) != 3 {
		t.Fatalf("get_metrics = %+v", rep)
	}
	all, api := rep.Summaries[0], rep.Summaries[1]
	if all.Repo != "" || api.Repo != "acme/api" || all.Week != rep.Weeks[0] || rep.Summaries[2].Tasks != 0 {
		t.Fatalf("summaries = %+v", rep.Summaries)
	}
	if all.Tasks != 3 || all.Autonomous != 1 || all.FirstPass != 1 || all.Interventions.Answered != 1 || all.Failed != 1 ||
		len(all.Whys) != 1 || all.Whys[0].Why != "the agent did not finish" || all.Merged != 1 || all.MedianMerge == nil {
		t.Errorf("this week = %+v", all)
	}
	if all.CostUSD != 2.25 || all.CostDone != 2 || all.CostShort != 0.25 || *all.MedianCost != 1.125 || rep.CostNote == "" ||
		len(all.Costliest) != 2 || all.Costliest[0].ID != alone || all.Costliest[1].ID != failed {
		t.Errorf("this week's cost = %+v", all)
	}

	var v struct {
		Cost     metrics.Cost `json:"cost"`
		CostNote string       `json:"cost_note"`
	}
	callOK(t, s, "get_task", `{"id":"`+alone+`"}`, &v)
	if v.Cost.USD != 2 || len(v.Cost.Parts) != 2 || v.Cost.Parts[1].Part != metrics.PartReviewer || v.Cost.Tokens == nil ||
		*v.Cost.Tokens != (agent.Tokens{Input: 11, Output: 22, CacheWrite: 33, CacheRead: 44}) || v.CostNote == "" {
		t.Errorf("get_task's cost = %+v, note %q", v.Cost, v.CostNote)
	}
	var sv struct {
		CostUSD float64 `json:"cost_usd"`
	}
	callOK(t, s, "get_task", `{"id":"`+alone+`","short":true}`, &sv)
	if sv.CostUSD != 2 {
		t.Errorf("get_task short's cost = %v", sv.CostUSD)
	}

	var with metrics.Report
	callOK(t, s, "get_metrics", `{"weeks":1,"agents":true}`, &with)
	sum := 0.0
	for _, a := range with.Agents {
		sum += a.USD
	}
	if len(with.Agents) != 6 || with.Agents[1].Agent != metrics.AgentTask || with.Agents[1].Tasks != 3 || sum != with.Summaries[0].CostUSD {
		t.Errorf("agents = %+v, which cost $%v of $%v", with.Agents, sum, with.Summaries[0].CostUSD)
	}

	var short map[string]any
	callOK(t, s, "get_metrics", `{}`, &short)
	if short["tasks"] != nil || short["agents"] != nil || len(short["weeks"].([]any)) != 4 {
		t.Errorf("without tasks = %v", short)
	}
	var none metrics.Report
	callOK(t, s, "get_metrics", `{"repo":"acme/web"}`, &none)
	if none.Summaries[0].Tasks != 0 {
		t.Errorf("another repository = %+v", none.Summaries[0])
	}
}

func TestMetricsSayHowTheNotesOfTheBrainServed(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	note := func(name, kind string) string {
		return "---\nname: " + name + "\ndescription: about " + name + "\nkind: " + kind + "\nscope: project:shop\n---\n\nBody.\n"
	}
	for name, kind := range map[string]string{"usada": "pitfall", "olvidada": "decision"} {
		if _, err := st.PutBrain("projects/shop/"+name+".md", []byte(note(name, kind)), "", "test", "push"); err != nil {
			t.Fatal(err)
		}
	}
	task, _ := st.Add(store.Task{Source: src, Text: "With notes", WantsPR: true})
	st.Start(task.ID)
	r, _ := json.Marshal(factory.Report{Commits: []string{"c"}, Rounds: []factory.Round{{Number: 1}},
		Received: &factory.Received{Block: []string{"projects/shop/usada.md"}}})
	st.Finish(task.ID, store.Done, r, "")
	if err := st.AddNoteReads([]store.NoteRead{{At: time.Now(), Path: "projects/shop/olvidada.md", Via: "index"}}); err != nil {
		t.Fatal(err)
	}

	s := &Server{Store: st, Config: config.Fixed(config.Config{NoteUse: config.NoteUse{UnusedWeeks: 2}})}
	var rep metrics.Report
	callOK(t, s, "get_metrics", `{"weeks":1}`, &rep)
	if rep.Brain != nil {
		t.Errorf("without brain, get_metrics says how the notes served: %+v", rep.Brain)
	}
	callOK(t, s, "get_metrics", `{"weeks":1,"brain":true,"tasks":true}`, &rep)
	if len(rep.Brain) != 1 {
		t.Fatalf("brain = %+v", rep.Brain)
	}
	shop := rep.Brain[0]
	if shop.Shelf != "shop" || shop.Tasks != 1 || len(shop.Received) != 1 || shop.Received[0].Path != "projects/shop/usada.md" ||
		shop.UnusedWeeks != 2 || len(shop.Unused) != 1 || shop.Unused[0].Name != "olvidada" || shop.Reads.Via["index"] != 1 {
		t.Errorf("the shelf shop = %+v", shop)
	}
	if len(rep.Tasks) != 1 || len(rep.Tasks[0].Received) != 1 {
		t.Errorf("the task's notes = %+v", rep.Tasks)
	}
}
