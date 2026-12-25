package mcp

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/memory"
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
	// Those two are older than the weeks measured; no task can have been given these others.
	if _, err := st.DB().Exec(`UPDATE brain_history SET at = ?`, time.Now().AddDate(0, 0, -30).UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	for p, text := range map[string]string{"projects/shop/nueva.md": note("nueva", "pitfall"),
		"me/charla.md": "---\nname: charla\ndescription: about charla\nkind: preference\naudience: sessions\n---\n\nBody.\n"} {
		if _, err := st.PutBrain(p, []byte(text), "", "test", "push"); err != nil {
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
	if len(rep.Brain) != 2 || rep.Brain[1].Shelf != "me" || len(rep.Brain[1].Unused) != 0 {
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

func TestMetricsSayWhichNotesTheTasksIgnore(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	put := func(p, more string) {
		name := strings.TrimSuffix(filepath.Base(p), ".md")
		text := "---\nname: " + name + "\ndescription: about " + name + "\nkind: preference\n" + more + "---\n\nBody.\n"
		if _, err := st.PutBrain(p, []byte(text), "", "test", "push"); err != nil {
			t.Fatal(err)
		}
	}
	put("projects/shop/leida.md", "")
	put("projects/shop/antes.md", "")
	put("projects/shop/sirvio.md", "")
	put("projects/shop/confundio.md", "")
	put("projects/shop/confunde.md", "")
	put("me/charla.md", "audience: sessions\n")
	if _, err := st.DB().Exec(`UPDATE brain_history SET at = ?`, time.Now().AddDate(0, 0, -60).UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	put("projects/shop/nueva.md", "")
	for i, id := range []string{"t1", "t2", "t3"} {
		at := time.Now().AddDate(0, 0, i-24)
		var marks []store.NoteMark
		for _, p := range []string{"projects/shop/leida.md", "projects/shop/antes.md", "projects/shop/sirvio.md", "projects/shop/nueva.md", "projects/shop/confundio.md", "projects/shop/confunde.md", "me/charla.md"} {
			marks = append(marks, store.NoteMark{Task: id, At: at, Path: p, Kind: "shown"})
		}
		if i == 0 {
			marks = append(marks, store.NoteMark{Task: id, At: at, Path: "projects/shop/sirvio.md", Kind: "helped"},
				store.NoteMark{Task: id, At: at, Path: "projects/shop/confunde.md", Kind: "confused"})
		}
		if err := st.SetNoteMarks(id, marks); err != nil {
			t.Fatal(err)
		}
	}
	// It confused one so long ago that it no longer counts as confusing.
	if err := st.SetNoteMarks("t0", []store.NoteMark{{Task: "t0", At: time.Now().AddDate(0, 0, -90), Path: "projects/shop/confundio.md", Kind: "confused"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.AddNoteReads([]store.NoteRead{{At: time.Now(), Path: "projects/shop/leida.md", Via: "index"}, {At: time.Now(), Path: "projects/shop/leida.md", Via: "file"}}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := (memory.Brain{Store: st}).RenameNote("test", "projects/shop/antes.md", "despues"); err != nil {
		t.Fatal(err)
	}

	s := &Server{Store: st, Config: config.Fixed(config.Config{})}
	var rep metrics.Report
	callOK(t, s, "get_metrics", `{"weeks":1,"brain":true}`, &rep)
	names := func(of []metrics.NoteUtility) string {
		var out []string
		for _, n := range of {
			out = append(out, strings.TrimSuffix(filepath.Base(n.Path), ".md"))
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	if len(rep.Brain) != 2 || names(rep.Brain[0].Ignored) != "confunde confundio despues leida" || names(rep.Brain[0].Serving) != "sirvio" ||
		names(rep.Brain[0].Confusing) != "confunde" || len(rep.Brain[1].Ignored) != 0 {
		t.Fatalf("brain = %+v", rep.Brain)
	}
	for _, n := range rep.Brain[0].Ignored {
		if n.Shown < 2 || (n.Read > 1) != strings.Contains(n.Path, "leida") {
			t.Errorf("%s = %+v", n.Path, n.Utility)
		}
	}
}

func TestMetricsGroupWhatEachRunCostAndSaidByItsConfiguration(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	passed := []gates.Outcome{{Gate: gates.Gate{Name: "test"}, OK: true}}
	run := func(text, effort string, usd float64, rounds int) {
		task, err := st.Add(store.Task{Source: src, Text: text})
		if err != nil {
			t.Fatal(err)
		}
		st.Start(task.ID)
		var r factory.Report
		for n := 1; n <= rounds; n++ {
			rv := &factory.Review{Summary: "Fine."}
			if n < rounds {
				rv.Findings = []factory.Finding{{File: "a.go", Severity: "major", Problem: "nil"}}
			}
			rv.Agent = agent.Result{Subtype: "success", CostUSD: 0.5, Agent: "reviewer", Phase: "review", Round: n, Model: "claude-opus-5-5", Effort: "medium",
				Tokens: agent.Tokens{Input: 1, Output: 2, CacheWrite: 3, CacheRead: 4}}
			r.Rounds = append(r.Rounds, factory.Round{Number: n, Gates: passed, Review: rv, Agent: agent.Result{Subtype: "success", CostUSD: usd,
				Agent: "task", Phase: "implement", Round: n, Model: "claude-opus-5-5", Effort: effort, Tokens: agent.Tokens{Input: 10, Output: 20, CacheWrite: 30, CacheRead: 40}}})
		}
		data, _ := json.Marshal(r)
		st.Finish(task.ID, store.Done, data, "")
	}
	run("At medium", "medium", 1, 2)
	run("At high", "high", 2, 1)

	s := &Server{Store: st, Config: config.Fixed(config.Config{Repos: []config.Repo{{Source: src}}})}
	var rep metrics.Report
	callOK(t, s, "get_metrics", `{"weeks":1,"configs":true}`, &rep)
	got := map[string]metrics.Config{}
	for _, c := range rep.Configs {
		got[c.Agent+" "+c.Model+" "+c.Effort] = c
	}
	if len(rep.Configs) != 3 {
		t.Fatalf("configs = %+v", rep.Configs)
	}
	if c := got["task claude-opus-5-5 medium"]; c.Runs != 2 || c.USD != 2 || c.Tasks != 1 || c.Rounds != 2 || c.FirstPass != 0 || c.Verdicts["done"] != 1 ||
		c.Tokens != (agent.Tokens{Input: 20, Output: 40, CacheWrite: 60, CacheRead: 80}) {
		t.Errorf("the agent at medium = %+v", c)
	}
	if c := got["task claude-opus-5-5 high"]; c.Runs != 1 || c.USD != 2 || c.Tasks != 1 || c.Rounds != 1 || c.FirstPass != 1 || *c.FirstPassRate != 1 {
		t.Errorf("the agent at high = %+v", c)
	}
	if c := got["reviewer claude-opus-5-5 medium"]; c.Runs != 3 || c.Tasks != 2 || c.Verdicts["approved"] != 2 || c.Verdicts["sent_back"] != 1 ||
		c.Tokens != (agent.Tokens{Input: 3, Output: 6, CacheWrite: 9, CacheRead: 12}) {
		t.Errorf("the reviewer = %+v", c)
	}
	var without map[string]any
	callOK(t, s, "get_metrics", `{"weeks":1}`, &without)
	if without["configs"] != nil {
		t.Errorf("configs without asking: %v", without["configs"])
	}
}

func TestMetricsCountWhatMendedTheMergedPullRequests(t *testing.T) {
	s, ids := world(t)
	merged := time.Now()
	merge := func(task string, number int, after ...store.AfterMerge) {
		t.Helper()
		if err := s.Store.SavePull(store.Pull{Repo: "acme/api", TaskID: task, Pull: github.Pull{Number: number, State: "closed", Merged: &merged, MergeCommit: "m"}}); err != nil {
			t.Fatal(err)
		}
		if err := s.Store.SetAfterMerge(task, after); err != nil {
			t.Fatal(err)
		}
	}
	merge(ids["done"], 7, store.AfterMerge{Pull: "acme/api#7", Days: 14, Fixes: []store.LaterCommit{{SHA: "a", Subject: "fix: one"}, {SHA: "b", Subject: "fix: two"}}},
		store.AfterMerge{Pull: "acme/api#7", Days: 30, Fixes: []store.LaterCommit{{SHA: "a"}, {SHA: "b"}}, Reverts: []store.LaterCommit{{SHA: "c"}}})
	merge(ids["running"], 8, store.AfterMerge{Pull: "acme/api#8", Days: 14}, store.AfterMerge{Pull: "acme/api#8", Days: 30, Unmeasured: true})

	// Each measure is in the week its days ended, whatever the weeks asked: by the default ones, their tasks are too old.
	s.now = func() time.Time { return merged.AddDate(0, 0, 31) }
	var rep metrics.Report
	callOK(t, s, "get_metrics", `{}`, &rep)
	for _, repo := range []string{"", "acme/api"} {
		got := map[int]metrics.Mended{}
		for _, sum := range rep.Summaries {
			if sum.Repo != repo {
				continue
			}
			if sum.Tasks != 0 {
				t.Errorf("the tasks are not of these weeks: %+v", sum)
			}
			for _, m := range sum.AfterMerge {
				if want := metrics.WeekOf(merged.AddDate(0, 0, m.Days), time.Local).Format(time.DateOnly); sum.Week != want {
					t.Errorf("%d days ended in the week of %s, not of %s", m.Days, want, sum.Week)
				}
				got[m.Days] = m
			}
		}
		if m := got[14]; m.Pulls != 2 || m.Fixed != 1 || m.Fixes != 2 || m.Reverted != 0 || *m.FixedRate != 0.5 {
			t.Errorf("on %q, 14 days after the merge = %+v", repo, m)
		}
		if m := got[30]; m.Pulls != 1 || m.Fixed != 1 || m.Reverted != 1 {
			t.Errorf("on %q, 30 days after the merge = %+v", repo, m)
		}
	}
	out, _ := json.Marshal(rep.Summaries)
	t.Logf("get_metrics {} 31 days after the merge: %s", out)

	callOK(t, s, "get_metrics", `{"weeks":8,"tasks":true}`, &rep)
	for _, m := range rep.Tasks {
		if m.ID == ids["done"] && (len(m.AfterMerge) != 2 || m.AfterMerge[0].Fixes[1].Subject != "fix: two") {
			t.Errorf("the task's after_merge = %+v", m.AfterMerge)
		}
	}
}

func TestTheMetricsKeepNoWholeReport(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	long := strings.Repeat("said by its agent ", 10_000)
	for range 3 {
		task, err := st.Add(store.Task{Source: src, Text: "Long"})
		if err != nil {
			t.Fatal(err)
		}
		st.Start(task.ID)
		r, _ := json.Marshal(factory.Report{Rounds: []factory.Round{{Number: 1, Agent: agent.Result{Text: long, CostUSD: 1}}}})
		st.Finish(task.ID, store.Done, r, "")
	}
	s := &Server{Store: st, Config: config.Fixed(config.Config{Repos: []config.Repo{{Source: src}}})}
	ins, err := s.measured(t.Context(), time.Now().Add(-time.Hour), "")
	if err != nil || len(ins) != 3 {
		t.Fatalf("measured %d tasks, %v", len(ins), err)
	}
	for _, in := range ins {
		if n := len(in.Task.Report); n == 0 || n > 10_000 {
			t.Errorf("the metrics keep %d bytes of the report of %s, which has %d", n, in.Task.ID, len(long))
		}
	}
}
