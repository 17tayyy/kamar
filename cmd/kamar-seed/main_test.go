package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/metrics"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

func TestSeedFillsAnEmptyDataFolder(t *testing.T) {
	data := t.TempDir()
	var out bytes.Buffer
	if err := run([]string{"--data", data, "--repo", "/src/demo", "--machine", "laptop"}, &out); err != nil {
		t.Fatal(err)
	}
	var got Seeded
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("%v: %s", err, out.String())
	}
	s, err := store.Open(filepath.Join(data, "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.DeviceByToken(got.Token); err != nil {
		t.Errorf("the browser's token pairs no device: %v", err)
	}
	want := map[string]store.State{"done": store.Done, "asks": store.Waiting, "needs_human": store.NeedsHuman, "failed": store.Failed, "backlog": store.Backlog}
	for key, state := range want {
		task, err := s.Get(got.Tasks[key])
		if err != nil || task.State != state {
			t.Errorf("%s = %+v, %v; want %s", key, task, err, state)
		}
	}
	for _, key := range []string{"done", "asks", "needs_human"} {
		task, _ := s.Get(got.Tasks[key])
		var r factory.Report
		if err := json.Unmarshal(task.Report, &r); err != nil || len(r.Rounds) == 0 || r.Worktree.Dir == "" {
			t.Fatalf("%s's report = %+v, %v", key, r, err)
		}
		for _, rd := range r.Rounds {
			if rd.Agent.SessionID == "" {
				t.Errorf("round %d of %s has no agent session, so the app offers no way to go on with it", rd.Number, key)
			}
		}
	}
	// The factory keeps a question apart from what the agent said before it, or the app shows it twice.
	all, err := s.List(1000)
	if err != nil {
		t.Fatal(err)
	}
	asked := 0
	for _, line := range all {
		task, err := s.Get(line.ID)
		if err != nil {
			t.Fatal(err)
		}
		var r factory.Report
		if len(task.Report) == 0 || json.Unmarshal(task.Report, &r) != nil {
			continue
		}
		for _, rd := range r.Rounds {
			if rd.Asked == "" {
				continue
			}
			asked++
			if strings.Contains(rd.Agent.Text, "QUESTION FOR THE USER") || strings.Contains(rd.Agent.Text, rd.Asked) {
				t.Errorf("round %d of %s says its question again in what its agent said: %q", rd.Number, task.ID, rd.Agent.Text)
			}
		}
	}
	if asked < 2 {
		t.Errorf("%d seeded rounds ask something, want the one that waits and the one answered", asked)
	}
	if asks, _ := s.Get(got.Tasks["asks"]); asks.Machine != "laptop" {
		t.Errorf("the task that asks ran on %q", asks.Machine)
	}
	done, _ := s.Get(got.Tasks["done"])
	var r factory.Report
	if err := json.Unmarshal(done.Report, &r); err != nil || len(r.Rounds) != 2 || r.Rounds[0].Review.Approved() || !r.Rounds[1].Review.Approved() {
		t.Fatalf("the done task's report = %+v, %v", r, err)
	}
	if done.PRNumber != 7 || len(r.Rounds[1].Evidence) != 2 {
		t.Errorf("the done task = PR %d, evidence %+v", done.PRNumber, r.Rounds[1].Evidence)
	}
	if runs, _ := filepath.Glob(filepath.Join(data, "runs", done.ID, "*.jsonl")); len(runs) != 4 {
		t.Errorf("the done task's runs = %v, so its Session tab has nothing to show", runs)
	}
	if len(r.Learned) != 2 || len(r.NoteVerdicts) != 2 {
		t.Errorf("the done task learned %+v, judged %+v: its page has no notes to show", r.Learned, r.NoteVerdicts)
	}
	for _, f := range r.Rounds[1].Evidence {
		info, err := os.Stat(filepath.Join(factory.EvidenceDir(data, done.ID, 2), f.Name))
		if err != nil || info.Size() != f.Size || f.Kind == "" {
			t.Errorf("evidence %+v on disk: %v", f, err)
		}
	}
	pulls, err := s.Pulls(got.Repo, false, 20)
	if err != nil || len(pulls) != 11 || len(got.Small) != 3 || got.Proposal == "" {
		t.Fatalf("pulls = %+v, %v", pulls, err)
	}
	seven, err := s.GetPull(got.Repo, 7)
	if err != nil || seven.TaskID != done.ID || seven.BriefSHA != "h7" {
		t.Errorf("#7 = %+v, %v", seven, err)
	}
	rel, err := s.GetRelease(got.Repo, got.Release)
	if err != nil || len(rel.Pulls) != 1 || rel.Pulls[0] != 6 || len(rel.Notes) == 0 {
		t.Errorf("release = %+v, %v", rel, err)
	}
	rels, _ := s.Releases(got.Repo, 10)
	var next []int
	for _, p := range mcp.NextPulls(pulls, rels, "main") {
		next = append(next, p.Pull.Number)
	}
	if !slices.Equal(next, got.Next) || !slices.Equal(next, []int{10, 9}) {
		t.Errorf("the next release carries %v, the seed says %v", next, got.Next)
	}
	nine, _ := s.GetPull(got.Repo, 9)
	if secs := mcp.Sections(nine.Pull.Body, []string{"Tested in the app", "Steps to deploy"}); len(secs) != 2 || !strings.Contains(secs[1].Text, "fill-greetings.sh") {
		t.Errorf("the sections of #9 = %+v", secs)
	}
	if files := mcp.Matching(nine.Files, []string{"scripts/**"}); len(files) != 1 {
		t.Errorf("the scripts of #9 = %+v", files)
	}
	notes, err := memory.Brain{Store: s}.Notes("demo", false, "")
	byPath := map[string]memory.Summary{}
	for _, n := range notes {
		byPath[n.Path] = n
	}
	if err != nil || len(notes) != 6 || byPath[got.Note].Pending != "release" || byPath[got.Decision].Kind != "decision" {
		t.Errorf("the brain's notes = %+v, %v", notes, err)
	}
	eight, _ := s.GetPull(got.Repo, 8)
	var b factory.Brief
	if json.Unmarshal(eight.Brief, &b) != nil || len(b.Decisions) != 3 || b.Decisions[0].Against != "greetings-stay-lowercase" {
		t.Errorf("the decisions of #8 = %+v", b.Decisions)
	}
}

func TestSeedLeavesAnExistingKamarAlone(t *testing.T) {
	data := t.TempDir()
	db := filepath.Join(data, "kamar.db")
	if err := os.WriteFile(db, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := run([]string{"--data", data, "--repo", "/src/demo"}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "exists") {
		t.Errorf("seeding over a kamar.db: %v", err)
	}
	if b, _ := os.ReadFile(db); string(b) != "mine" {
		t.Errorf("kamar.db became %q", b)
	}
}

func TestTheSeededTasksMeasureWhatTheirCasesSay(t *testing.T) {
	data := t.TempDir()
	var out bytes.Buffer
	if err := run([]string{"--data", data, "--repo", "/src/demo"}, &out); err != nil {
		t.Fatal(err)
	}
	var got Seeded
	json.Unmarshal(out.Bytes(), &got)
	s, err := store.Open(filepath.Join(data, "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	srv := &mcp.Server{Store: s, Config: config.Fixed(config.Config{Repos: []config.Repo{{Source: "/src/demo"}}})}
	raw, err := srv.Call(context.Background(), "get_metrics", json.RawMessage(`{"weeks":2,"tasks":true}`))
	if err != nil {
		t.Fatal(err)
	}
	rep := raw.(metrics.Report)
	byID := map[string]metrics.Task{}
	for _, m := range rep.Tasks {
		byID[m.ID] = m
	}
	for key, want := range map[string]struct {
		reasons             []string
		first, alone        bool
		answered, after, on int
	}{
		"first_pass": {reasons: []string{"task"}, first: true, alone: true},
		"alone":      {reasons: []string{"task"}, first: true, alone: true},
		"minors":     {reasons: []string{"task", "minors"}, first: true, alone: true},
		"done":       {reasons: []string{"task", "gates"}, alone: true},
		"returned":   {reasons: []string{"task", "person"}, first: true, after: 1},
		"answered":   {reasons: []string{"task", "person"}, answered: 1},
		"resumed":    {reasons: []string{"task", "person"}, on: 1},
		"last_week":  {reasons: []string{"task", "gates"}, alone: true},
		"failed":     {reasons: []string{}},
	} {
		m, ok := byID[got.Tasks[key]]
		if !ok {
			t.Errorf("%s is not measured", key)
			continue
		}
		i := m.Interventions
		if !slices.Equal(m.Reasons, want.reasons) || m.FirstPass != want.first || m.Autonomous != want.alone ||
			i.Answered != want.answered || i.After != want.after || i.Resumed != want.on || i.Total != want.answered+want.after+want.on {
			t.Errorf("%s = %+v", key, m)
		}
	}
	if c := byID[got.Tasks["done"]].Cost; len(c.Parts) != 5 || c.Parts[2].Part != metrics.PartTrial || c.Parts[2].USD != 0.53 ||
		c.Parts[4].Part != metrics.PartLearn || c.Parts[4].USD != 0.06 || c.Tokens == nil || c.USD != 3.43 {
		t.Errorf("done costs %+v", c)
	}
	if c := byID[got.Tasks["last_week"]].Cost; c.USD != 1.61 || c.Parts[1].USD != 0.4 || c.Tokens != nil {
		t.Errorf("last_week, a task of before kamar kept tokens, costs %+v", c)
	}
	if _, ok := byID[got.Tasks["backlog"]]; ok {
		t.Error("a task of the backlog is measured")
	}
	if m := byID[got.Tasks["first_pass"]]; m.Queued == nil || *m.Queued != 180 || *m.Worked != 1200 || *m.ToMerge != 3*3600 {
		t.Errorf("first_pass times = %v %v %v", m.Queued, m.Worked, m.ToMerge)
	}

	// The weeks together, whichever day the seed ran: all of them but one are of this week or the one before.
	var sum metrics.Summary
	var rounds []string
	for _, x := range rep.Summaries {
		if x.Repo != "" {
			continue
		}
		sum.Tasks += x.Tasks
		sum.Ended += x.Ended
		sum.Autonomous += x.Autonomous
		sum.FirstPass += x.FirstPass
		sum.Failed += x.Failed
		sum.NeedsHuman += x.NeedsHuman
		sum.Waiting += x.Waiting
		sum.Merged += x.Merged
		sum.MergedAlone += x.MergedAlone
		sum.Intervened += x.Intervened
		for _, w := range x.Whys {
			rounds = append(rounds, w.State+" "+w.Code+": "+w.Why)
		}
	}
	if sum.Tasks != 11 || sum.Ended != 10 || sum.Autonomous != 5 || sum.FirstPass != 4 || sum.Failed != 1 || sum.NeedsHuman != 1 ||
		sum.Waiting != 1 || sum.Merged != 2 || sum.MergedAlone != 1 || sum.Intervened != 3 {
		t.Errorf("the weeks = %+v", sum)
	}
	slices.Sort(rounds)
	if !slices.Equal(rounds, []string{"failed computerGone: the computer running it stopped answering", "needs_human reviewer: the reviewer still finds problems after N rounds"}) {
		t.Errorf("whys = %v", rounds)
	}
}

func TestOneSeededPullRequestMergesByItselfAndAnotherSaysWhatItLacks(t *testing.T) {
	data := t.TempDir()
	var out bytes.Buffer
	if err := run([]string{"--data", data, "--repo", "/src/demo"}, &out); err != nil {
		t.Fatal(err)
	}
	var got Seeded
	json.Unmarshal(out.Bytes(), &got)
	s, err := store.Open(filepath.Join(data, "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	r := config.Repo{Source: "/src/demo", AutoMerge: config.AutoMergeSafe}
	seventeen, err := s.GetPull(got.Repo, 17)
	if err != nil || seventeen.TaskID != got.Tasks["alone"] {
		t.Fatalf("#17 = %+v, %v", seventeen, err)
	}
	if v := watch.Assess(s, r, seventeen); !v.Ready || len(v.Missing) != 0 {
		t.Errorf("#17 = %+v", v)
	}
	seven, _ := s.GetPull(got.Repo, 7)
	var codes []string
	for _, m := range watch.Assess(s, r, seven).Missing {
		codes = append(codes, m.String())
	}
	if want := []string{"review", "proofs", "head", "checks (unread)"}; !slices.Equal(codes, want) {
		t.Errorf("#7 lacks %v, want %v", codes, want)
	}
	if v := watch.Assess(s, config.Repo{Source: "/src/demo"}, seventeen); v.Ready || v.Mode != config.AutoMergeOff {
		t.Errorf("#17 with automerge off = %+v", v)
	}
}

func TestTheBigTaskChangesFiveThousandLinesInFortyFiles(t *testing.T) {
	data := t.TempDir()
	var out bytes.Buffer
	if err := run([]string{"--data", data, "--repo", "/src/demo"}, &out); err != nil {
		t.Fatal(err)
	}
	var got Seeded
	json.Unmarshal(out.Bytes(), &got)
	s, err := store.Open(filepath.Join(data, "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	task, err := s.Get(got.Tasks["big"])
	if err != nil || task.State != store.Done {
		t.Fatalf("big = %+v, %v", task, err)
	}
	var r factory.Report
	if err := json.Unmarshal(task.Report, &r); err != nil {
		t.Fatal(err)
	}
	lines := 0
	for _, c := range r.Changes {
		lines += strings.Count(c.Patch, "\n")
		if c.Additions+c.Deletions+1 != strings.Count(c.Patch, "\n") {
			t.Errorf("%s says +%d −%d but its patch has %d lines", c.Path, c.Additions, c.Deletions, strings.Count(c.Patch, "\n"))
		}
	}
	if len(r.Changes) != 40 || lines < 4800 || lines > 5400 {
		t.Errorf("the big change has %d files and %d lines", len(r.Changes), lines)
	}
}

func TestTheTaskThatMergesByItselfLeavesPhotosAndAVideoToPassThrough(t *testing.T) {
	data := t.TempDir()
	var out bytes.Buffer
	if err := run([]string{"--data", data, "--repo", "/src/demo"}, &out); err != nil {
		t.Fatal(err)
	}
	var got Seeded
	json.Unmarshal(out.Bytes(), &got)
	s, err := store.Open(filepath.Join(data, "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	alone, _ := s.Get(got.Tasks["alone"])
	var r factory.Report
	if err := json.Unmarshal(alone.Report, &r); err != nil || len(r.Rounds) != 1 {
		t.Fatalf("the report = %+v, %v", r, err)
	}
	kinds := map[string]int{}
	for _, f := range r.Rounds[0].Evidence {
		info, err := os.Stat(filepath.Join(factory.EvidenceDir(data, alone.ID, 1), f.Name))
		if err != nil || info.Size() != f.Size || f.Kind == "" {
			t.Errorf("evidence %+v on disk: %v", f, err)
		}
		kinds[f.Kind]++
	}
	if kinds["image"] < 3 || kinds["video"] != 1 {
		t.Errorf("the round left %v, want several photos and a video", kinds)
	}
	if files := r.Rounds[0].Proofs[0].Files; !slices.Contains(files, "greeting-3-run.webm") {
		t.Errorf("the first point gives %v as its proof, without the video", files)
	}
}

func TestTheSeededNotesServeAsTrustMeasuresThem(t *testing.T) {
	data := t.TempDir()
	var out bytes.Buffer
	if err := run([]string{"--data", data, "--repo", "/src/demo"}, &out); err != nil {
		t.Fatal(err)
	}
	var got Seeded
	json.Unmarshal(out.Bytes(), &got)
	s, err := store.Open(filepath.Join(data, "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	srv := &mcp.Server{Store: s, Config: config.Fixed(config.Config{Repos: []config.Repo{{Source: "/src/demo"}}})}
	raw, err := srv.Call(context.Background(), "get_metrics", json.RawMessage(`{"weeks":2,"brain":true}`))
	if err != nil {
		t.Fatal(err)
	}
	rep := raw.(metrics.Report)
	if len(rep.Brain) != 2 || rep.Brain[0].Shelf != "demo" || rep.Brain[1].Shelf != "me" {
		t.Fatalf("the shelves = %+v", rep.Brain)
	}
	demo := rep.Brain[0]
	if demo.Tasks != 5 || len(demo.Received) != 3 || demo.Received[0].Path != got.Decision || demo.Received[0].Tasks != 5 ||
		len(demo.Unused) != 2 || len(demo.Repeated) != 1 || demo.Repeated[0].Task != got.Tasks["minors"] ||
		demo.Reads.Total != 8 || demo.Reads.Prompted != 3 || !demo.Repeated[0].Named {
		t.Errorf("the shelf demo = %+v", demo)
	}
	if len(demo.Confusing) != 1 || demo.Confusing[0].Name != "tests-run-offline" || demo.Confusing[0].Task != got.Tasks["returned"] ||
		len(demo.Serving) == 0 || demo.Serving[0].Name != "greeting-comments-say-hola" {
		t.Errorf("the utility of the notes of demo: serving %+v, confusing %+v", demo.Serving, demo.Confusing)
	}
}
