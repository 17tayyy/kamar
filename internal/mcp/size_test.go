package mcp

import (
	"encoding/json"
	"fmt"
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
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
)

// fitsATool is how many bytes a tool's answer may take. Claude Code keeps in a file, instead of the answer, what
// passes its limit: in its transcripts the largest answer of kamar's tools it read whole took 48,588 bytes, and the
// smallest it kept in a file 56,832. This leaves room below the first.
const fitsATool = 45000

// busyWeek is a week of a busy kamar on five projects of two repositories each: 70 tasks ended over the week, each
// with a long review, 80 pull requests with their briefs, opened, merged and closed, 140 notes the tasks learned with
// their why, ten of them waiting for the user, 25 proposals waiting, as many as kamar had on 2026-12-02, the
// librarian on each shelf every day, and releases.
func busyWeek(tb testing.TB) *Server {
	tb.Helper()
	st, err := store.Open(filepath.Join(tb.TempDir(), "kamar.db"))
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { st.Close() })
	now := time.Now().UTC().Truncate(time.Second)
	words := func(what string, n int) string { return strings.TrimSpace(strings.Repeat(what+" ", n)) }

	var cfg config.Config
	var repos []string
	for p := range 5 {
		for r := range 2 {
			name := fmt.Sprintf("acme/p%d-r%d", p, r)
			repos = append(repos, name)
			cfg.Repos = append(cfg.Repos, config.Repo{Source: "https://github.com/" + name, Base: "main", Project: fmt.Sprint("P", p)})
			if _, err := (memory.Brain{Store: st}).AddRemote(name, memory.Remote{Project: fmt.Sprintf("shelf-%d", p), Dir: name}, "test"); err != nil {
				tb.Fatal(err)
			}
		}
	}
	notes := 0
	for i := range 70 {
		r := repos[i%len(repos)]
		task, err := st.Add(store.Task{Source: "https://github.com/" + r, Text: words("Make the thing better", 3) + "\n" + words("with detail", 100), Issue: fmt.Sprint("ENG-", i)})
		if err != nil {
			tb.Fatal(err)
		}
		st.Start(task.ID)
		var learned []memory.Lesson
		var settled []store.LearnedNote
		for range 2 {
			name := fmt.Sprint("note-", notes)
			learned = append(learned, memory.Lesson{Name: name, Description: words("What the note says", 6)})
			n := store.LearnedNote{Name: name, Description: words("What the note says", 6), Shelf: fmt.Sprint("shelf-", i%5),
				Why: words("Why the reviewer of the notes judged so", 8), At: now}
			switch {
			case notes%14 == 0:
				n.Outcome, n.Proposal = store.NoteWaiting, fmt.Sprint("prop-", notes)
			case notes%3 == 0:
				n.Outcome, n.Reason = store.NoteDropped, "ya-en-docs"
			default:
				n.Outcome, n.Path = store.NoteKept, "projects/"+n.Shelf+"/"+name+".md"
			}
			settled = append(settled, n)
			notes++
		}
		state := []store.State{store.Done, store.Failed, store.NeedsHuman, store.Done, store.Done}[i%5]
		// The tasks that did not get done had a review that blocks them, whose summary their line keeps.
		var findings []factory.Finding
		if state != store.Done {
			findings = []factory.Finding{{File: "a.go", Severity: "blocker", Problem: words("It breaks", 20)}}
		}
		report, _ := json.Marshal(factory.Report{Commits: []string{"feat: a change"}, Learned: learned, Rounds: []factory.Round{{Number: 1,
			Agent:  agent.Result{Text: words("What the agent did and why.", 80), Turns: 12},
			Gates:  []gates.Outcome{{Gate: gates.Gate{Name: "test"}, OK: i%7 != 0, Output: words("ok", 200)}},
			Review: &factory.Review{Summary: words("The reviewer read the change and found it fine.", 12) + "\n\n" + words("More of what it found.", 40), Findings: findings, At: now}}}})
		why := ""
		if state != store.Done {
			why = words("It stopped because", 10)
		}
		st.Finish(task.ID, state, report, why)
		if state == store.Done {
			st.SetPR(task.ID, 1000+i, fmt.Sprintf("https://github.com/%s/pull/%d", r, 1000+i))
		}
		if err := st.SetLearned(task.ID, settled); err != nil {
			tb.Fatal(err)
		}
		// The tasks end over the week, about ten a day.
		ended := now.Add(-time.Duration(i) * 140 * time.Minute).Format(time.RFC3339)
		if _, err := st.DB().Exec(`UPDATE tasks SET created_at = ?, started_at = ?, finished_at = ? WHERE id = ?`, ended, ended, ended, task.ID); err != nil {
			tb.Fatal(err)
		}
	}
	for i := range 80 {
		r := repos[i%len(repos)]
		created := now.Add(-time.Duration(i) * 2 * time.Hour)
		p := github.Pull{Number: 1000 + i, Title: words("A pull request that changes things", 2), Author: "ann", State: "closed", HeadSHA: "h",
			Body: words("The pull request's description.", 60), Created: created, Updated: created.Add(time.Hour)}
		switch i % 4 {
		case 0:
			p.State = "open"
		case 3:
		default:
			merged := created.Add(time.Hour)
			p.Merged = &merged
		}
		if err := st.SavePull(store.Pull{Repo: r, Pull: p, Files: []github.File{{Path: "a.go", Additions: 10}, {Path: "b.go", Deletions: 3}}}); err != nil {
			tb.Fatal(err)
		}
		brief, _ := json.Marshal(factory.Brief{Summary: words("It changes this and that.", 12), Why: words("Because it was asked in the issue.", 15), SHA: "h",
			Risks: []factory.BriefRisk{{Level: "high", What: words("Something may break", 4)}, {Level: "low", What: "logs"}}})
		if err := st.SetBrief(r, 1000+i, "h", brief); err != nil {
			tb.Fatal(err)
		}
	}
	for i := range 6 {
		r := repos[i%len(repos)]
		st.SaveRelease(store.Release{Repo: r, Name: fmt.Sprint("v1.", i), SHA: "m", At: now.Add(-time.Duration(i) * time.Hour), Pulls: []int{1001 + i, 1002 + i}})
	}
	for i := range 25 {
		task := ""
		var items []store.Item
		for j := range 4 {
			items = append(items, store.Item{Kind: store.ItemNote, Shelf: fmt.Sprint("shelf-", i%5),
				Note: fmt.Sprintf("---\nname: prop-note-%d-%d\ndescription: %s\n---\n\n%s\n", i, j, words("What the note says", 12), words("The note's body.", 80))})
		}
		if _, err := st.Propose(store.Proposal{Task: task, Why: words("Why Strange proposes this", 12), Items: items}); err != nil {
			tb.Fatal(err)
		}
	}
	var runs []strange.LibrarianRun
	for d := range 7 {
		run := strange.LibrarianRun{At: now.Add(-time.Duration(d) * 24 * time.Hour), By: "time"}
		for p := range 5 {
			k := strange.ShelfKept{Shelf: fmt.Sprint("shelf-", p), Topics: 9}
			// The first run gives keys to the notes of the whole day's batch; the next, to the few new or changed.
			keyed := 4
			if d == 6 {
				keyed = 20
			}
			for n := range keyed {
				k.Keys = append(k.Keys, fmt.Sprintf("projects/shelf-%d/a-note-with-a-long-name-%d.md", p, n))
			}
			run.Shelves = append(run.Shelves, k)
		}
		runs = append(runs, run)
	}
	state, _ := json.Marshal(map[string]any{"runs": runs})
	if err := st.SetFlag("librarian", string(state)); err != nil {
		tb.Fatal(err)
	}
	st.SetUsage(agent.Usage{Status: "allowed", FiveHour: agent.Window{Utilization: 0.31}})
	return &Server{Store: st, Config: config.Fixed(cfg), Version: "test"}
}

func TestWhatHappenedOfABusyWeekFitsATool(t *testing.T) {
	s := busyWeek(t)
	text, failed := call(t, s, "what_happened", `{"since":"7d"}`)
	if failed {
		t.Fatal(text)
	}
	t.Logf("what_happened of a busy week: %d bytes%s", len(text), parts(text))
	var v happenedShort
	json.Unmarshal([]byte(text), &v)
	if v.TasksCount != 70 || len(v.Ended) != shortTasks || v.PullsCount != 80 || len(v.Pulls) != shortPulls {
		t.Errorf("%d of %d tasks ended and %d of %d pull requests", len(v.Ended), v.TasksCount, len(v.Pulls), v.PullsCount)
	}
	if v.Ended[len(v.Ended)-1].Issue != "ENG-0" || v.Ended[0].Issue != fmt.Sprint("ENG-", shortTasks-1) || v.Pulls[0].Pull != "acme/p0-r0#1000" {
		t.Errorf("not the latest: tasks from %s to %s, pulls from %s", v.Ended[0].Issue, v.Ended[len(v.Ended)-1].Issue, v.Pulls[0].Pull)
	}
	if !strings.Contains(v.More, "list_tasks") {
		t.Errorf("more = %q", v.More)
	}
	for _, e := range v.Ended {
		approved := e.Review == "approved"
		if approved == (e.State != "done") || !approved && !strings.HasPrefix(e.Review, "not approved: The reviewer read") {
			t.Errorf("the review of %s in a line: %+v", e.ID, e.Review)
		}
	}
	if len(text) >= fitsATool {
		t.Errorf("what_happened of a busy week takes %d bytes, %d at most", len(text), fitsATool)
	}
}

func TestStatusOfFiveProjectsFitsATool(t *testing.T) {
	s := busyWeek(t)
	leavesNotes(s)
	whole, failed := as(t, s, "c", "status", `{}`)
	if failed {
		t.Fatal(whole)
	}
	t.Logf("status of all five projects: %d bytes%s", len(whole), parts(whole))
	if len(whole) >= fitsATool {
		t.Errorf("status of all five projects takes %d bytes, %d at most", len(whole), fitsATool)
	}
	// In short, the proposals by the names of their notes and the briefs without their why; whole, as kamar's app
	// reads it, with both.
	var short, all statusView
	json.Unmarshal([]byte(whole), &short)
	asOK(t, s, "c", "status", `{"whole":true}`, &all)
	if len(short.Proposals) != 25 || len(all.Proposals) != 25 || len(short.Pending.Newest) == 0 || len(all.Pending.Newest) != len(short.Pending.Newest) {
		t.Fatalf("proposals %d and %d, pull requests %d and %d", len(short.Proposals), len(all.Proposals), len(short.Pending.Newest), len(all.Pending.Newest))
	}
	if it := short.Proposals[0].Items[0]; it.Name == "" || it.Description != "" || it.Shelf == "" {
		t.Errorf("a note proposed, in short: %+v", it)
	}
	if it := all.Proposals[0].Items[0]; it.Name == "" || it.Description == "" || it.Shelf == "" {
		t.Errorf("a note proposed, whole: %+v", it)
	}
	if b := short.Pending.Newest[0].Brief; b == nil || b.Why != "" || b.Summary == "" || len(b.HighRisks) != 1 {
		t.Errorf("a brief in short: %+v", b)
	}
	if b := all.Pending.Newest[0].Brief; b == nil || b.Why == "" {
		t.Errorf("a brief whole: %+v", b)
	}

	text, failed := as(t, s, "c", "status", `{"project":"P2"}`)
	if failed {
		t.Fatal(text)
	}
	t.Logf("status of the project P2: %d bytes%s", len(text), parts(text))
	if len(text) >= fitsATool {
		t.Errorf("status of a project takes %d bytes, %d at most", len(text), fitsATool)
	}
	var p2 statusView
	json.Unmarshal([]byte(text), &p2)
	if len(p2.Librarian) != 7 || len(p2.Repos) != 2 || p2.Pending.Open != 4 {
		t.Errorf("the project P2: %d runs of the librarian, repositories %+v, %d pull requests waiting", len(p2.Librarian), p2.Repos, p2.Pending.Open)
	}
	for _, r := range p2.Librarian {
		if len(r.Shelves) != 1 || r.Shelves[0].Shelf != "shelf-2" {
			t.Errorf("the librarian on P2 kept %+v", r.Shelves)
		}
	}
	for _, p := range p2.Pending.Newest {
		if !strings.HasPrefix(p.Pull, "acme/p2-") {
			t.Errorf("P2 waits for a merge of %s", p.Pull)
		}
	}
	for _, r := range p2.Repos {
		if r.Project != "P2" {
			t.Errorf("P2 has the repository %+v", r)
		}
	}

	asOK(t, s, "c", "follow", `{"project":"P2"}`, nil)
	text, failed = as(t, s, "c", "status", `{"followed":true}`)
	if failed {
		t.Fatal(text)
	}
	t.Logf("status of what a session follows: %d bytes%s", len(text), parts(text))
	if len(text) >= fitsATool {
		t.Errorf("status of what a session follows takes %d bytes, %d at most", len(text), fitsATool)
	}
	var followed statusView
	json.Unmarshal([]byte(text), &followed)
	if len(followed.Pending.Newest) != 0 || len(followed.Librarian) != 0 || len(followed.Releases) != 0 || len(followed.Repos) != 0 ||
		len(followed.Proposals) != 25 || followed.Plan == nil {
		t.Errorf("status of what a session follows: %s", text)
	}
	for _, l := range followed.Ended {
		if !strings.HasPrefix(l.Repo, "acme/p2-") {
			t.Errorf("a task the session does not follow: %+v", l)
		}
	}
}

// parts says how many characters each field of an answer takes.
func parts(text string) string {
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(text), &fields) != nil {
		return ""
	}
	var out []string
	for k, v := range fields {
		out = append(out, fmt.Sprintf("%s %d", k, len(v)))
	}
	slices.Sort(out)
	return ": " + strings.Join(out, ", ")
}
