package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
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
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

// listCalls are the lists kamar gives of its tasks: a route of the API, or a tool of its MCP server with its arguments.
var listCalls = []string{
	"status {}", `status {"whole":true}`,
	"list_tasks {}", `list_tasks {"limit":200}`, `list_tasks {"state":"active"}`, `list_tasks {"state":"ended","limit":200}`,
	`list_tasks {"q":"number 1"}`, `what_happened {"since":"7d"}`,
	"/api/status", "/api/tasks", "/api/tasks?limit=200", "/api/tasks?state=active", "/api/tasks?state=ended&limit=200", "/api/tasks?q=number+1",
	"/api/happened?since=7d", "/api/machines", "/api/settings", "/api/autostart", "/api/runs", "/api/schedules",
	"/api/schedules/5c4ed01e", "/api/guards", "/api/guards/90a4d001", "/api/proposals", "/api/suggestions", "/api/decisions", "/api/pulls/acme/api/7/decisions",
	"list_pages {}", "/api/pages", "/api/pages?task=00000006", `list_pulls {"state":"all"}`, "/api/pulls", "/api/pulls/acme/api/8", "/api/releases",
	"/api/wong/library", "/api/wong/note?path=projects/acme/pager.md", "/api/brain/utility", "/api/machines/places",
}

// listSource is the repository of the tasks of the lists, which kamar knows by its name on GitHub, acme/api.
const listSource = "https://github.com/acme/api.git"

// setupLists is a kamar with that repository alone.
func setupLists(t *testing.T) *kit {
	t.Helper()
	k := setup(t)
	if err := k.s.Config.Update(func(c *config.Config) error {
		c.Repos = []config.Repo{{Source: listSource, Gates: []string{"go test ./..."}, AutoMerge: config.AutoMergeSafe}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	k.pair()
	return k
}

func (k *kit) list(call string) string {
	k.t.Helper()
	method, path, body := "GET", call, ""
	if name, args, ok := strings.Cut(call, " "); ok {
		method, path = "POST", "/api/mcp"
		body = fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, name, args)
	}
	code, got := k.do(method, path, body)
	if code != 200 || strings.Contains(got, `"isError":true`) {
		k.t.Errorf("%s = %d %s", call, code, got)
	}
	return got
}

// addRaw writes a task as it is in the database, with its report as text, valid or not.
func (k *kit) addRaw(id string, state store.State, report string, created time.Time, more map[string]any) {
	k.t.Helper()
	stamp := func(at time.Time) string { return at.UTC().Format(time.RFC3339) }
	cols, marks := "id, source, text, state, report, created_at, wants_pr, started_at, finished_at", "?, ?, ?, ?, ?, ?, 1, ?, ?"
	started, finished := stamp(created.Add(time.Minute)), stamp(created.Add(2*time.Minute))
	switch state {
	case store.Backlog, store.Queued:
		started, finished = "", ""
	case store.Running:
		finished = ""
	}
	var text any = "Do number " + strings.TrimLeft(id, "0") + "\n\nIn detail."
	if own, ok := more["text"]; ok {
		text = own
	}
	args := []any{id, listSource, text, state, report, stamp(created), started, finished}
	for _, c := range []string{"error", "chat", "report_only", "plan", "machine", "ran_on", "next_machine", "reply", "stopped", "pr_number", "pr_url", "issue", "schedule", "guard"} {
		if v, ok := more[c]; ok {
			cols, marks, args = cols+", "+c, marks+", ?", append(args, v)
		}
	}
	if _, err := k.s.Store.DB().Exec(`INSERT INTO tasks (`+cols+`) VALUES (`+marks+`)`, args...); err != nil {
		k.t.Fatal(err)
	}
}

// longReport is a report with something in all a list shows of it, and long texts in all it does not.
func longReport(rounds, long int) factory.Report {
	text := strings.Repeat("What the agent said, at length. ", long/32+1)
	r := factory.Report{Worktree: repo.Worktree{Dir: "/w/1", Branch: "kamar/1", Base: "main"}, Commits: []string{"feat: one"}, DiffStat: text,
		Changes: []repo.Change{{Path: "a.go", Status: "modified", Patch: text}}, Description: text, Written: text,
		Setup: &gates.Outcome{Gate: gates.Gate{Name: "setup"}, OK: true, Output: text}}
	for i := range rounds {
		r.Rounds = append(r.Rounds, factory.Round{Number: i + 1, Agent: agent.Result{SessionID: fmt.Sprintf("s-%d", i), Text: text, CostUSD: 0.5},
			Changes: []repo.Change{{Path: "a.go", Status: "modified", Patch: text}},
			Gates: []gates.Outcome{{Gate: gates.Gate{Name: "test", Command: "go test ./..."}, OK: i == rounds-1, Flaky: i%2 == 1, Output: text},
				{Gate: gates.Gate{Name: "lint", Command: "lint"}, OK: true, Skipped: "no change of its paths"}},
			Review: &factory.Review{Summary: "Round " + fmt.Sprint(i+1) + ": «it's» \"good\" <enough> & more\nThe rest.", Agent: agent.Result{Text: text},
				Findings: []factory.Finding{{File: "a.go", Severity: "minor", Problem: text}}}})
	}
	return r
}

func reportJSON(t testing.TB, r factory.Report) string {
	t.Helper()
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// seedLists gives kamar a task of each kind its lists tell apart, from what their reports say.
func (k *kit) seedLists() {
	k.t.Helper()
	now := time.Now().UTC().Truncate(time.Second)
	stamp := now.Format(time.RFC3339)
	if _, err := k.s.Store.DB().Exec(`INSERT INTO chats (id, title, repo, permission, state, created_at, updated_at) VALUES ('c1', 'a chat', '', 'auto', 'idle', ?, ?)`, stamp, stamp); err != nil {
		k.t.Fatal(err)
	}
	user := k.token
	_, body := k.do("POST", "/api/machines/connect", `{"name":"desk"}`)
	var desk struct{ Token string }
	if err := json.Unmarshal([]byte(body), &desk); err != nil || desk.Token == "" {
		k.t.Fatalf("connecting the desk: %v %s", err, body)
	}
	k.token = desk.Token
	k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":0,"capacity":2}`)
	k.token = user
	for _, q := range []string{
		`INSERT INTO schedules (id, name, source, text, timing, start_mode, created_at, updated_at, enabled) VALUES ('5c4ed01e', 'Weekly review', '` + listSource + `', 'Review it', '{"every":"day","at":"09:00"}', 'manual', ?1, ?1, 0)`,
		`INSERT INTO schedule_runs (schedule, at, by, task) VALUES ('5c4ed01e', ?1, 'schedule', '00000006'), ('5c4ed01e', ?1, 'schedule', '00000001'), ('5c4ed01e', ?1, 'schedule', 'gone')`,
		`INSERT INTO guards (id, name, kind, start_mode, cap, created_at, updated_at) VALUES ('90a4d001', 'Main red', 'ci', 'manual', 1, ?1, ?1)`,
		`INSERT INTO guard_runs (guard, at, repo, key, outcome, subject, task) VALUES ('90a4d001', ?1, 'acme/api', 'k1', 'task', 'CI failed', '00000006')`,
	} {
		if _, err := k.s.Store.DB().Exec(q, stamp); err != nil {
			k.t.Fatalf("%s: %v", q, err)
		}
	}
	k.pull(7, "00000006", "abc123")
	brief, _ := json.Marshal(factory.Brief{SHA: "abc123", Summary: "Does it.", Decisions: []factory.BriefDecision{
		{What: "It goes left.", Instead: "right", Kind: "product", Files: []string{"a.go"}}}})
	if err := k.s.Store.SetBrief("acme/api", 7, "abc123", brief); err != nil {
		k.t.Fatal(err)
	}
	n := 0
	add := func(state store.State, report string, more map[string]any) {
		n++
		k.addRaw(fmt.Sprintf("%08d", n), state, report, now.Add(-time.Hour+time.Duration(n)*time.Second), more)
	}
	of := func(change func(*factory.Report)) string {
		r := longReport(2, 200)
		change(&r)
		return reportJSON(k.t, r)
	}
	same := func(*factory.Report) {}
	decision := &factory.Decision{Question: "Which way?", Context: "Both work", Recommended: 2,
		Options: []factory.Option{{Label: "Left", Effect: "it goes left"}, {Label: "Right", Effect: "it goes right", Do: factory.DoGoOn, Say: "go right"}}}

	add(store.Backlog, "", nil)
	add(store.Queued, "", nil)
	add(store.Queued, of(same), map[string]any{"reply": "and the tests", "ran_on": "server"})
	add(store.Running, "", nil)
	add(store.Running, of(func(r *factory.Report) { r.PlanWait = now.Add(time.Hour) }), map[string]any{"machine": "desk"})
	add(store.Done, of(same), map[string]any{"chat": "c1", "pr_number": 7, "pr_url": "https://github.com/acme/api/pull/7"})
	add(store.Done, of(func(r *factory.Report) {
		r.Rounds[1].Review.Findings = append(r.Rounds[1].Review.Findings, factory.Finding{Severity: "major", Problem: "it breaks"})
	}), nil)
	add(store.Done, of(func(r *factory.Report) { r.Rounds[1].Review.Invalid = "no verdict" }), nil)
	add(store.Done, of(func(r *factory.Report) {
		r.Rounds[1].Review.Tampered, r.Rounds[1].Review.Summary = true, strings.Repeat("ñ", 400)
	}), nil)
	add(store.Done, of(func(r *factory.Report) { r.Rounds[1].Review, r.Rounds[1].Gates = nil, nil }), nil)
	add(store.Done, of(func(r *factory.Report) {
		r.Learned = []memory.Lesson{{Name: "a-lesson", Description: "What it learned", Body: "At length."}, {Name: "everywhere", Everywhere: true}, {Name: "another"}}
		r.NoteVerdicts = []memory.NoteVerdict{{Name: "a-lesson", Keep: true, Why: "it holds"}, {Name: "another", Reason: "trivial", Why: "it is known"}}
	}), nil)
	add(store.Done, of(func(r *factory.Report) {
		r.ReportOnly, r.Issues, r.Unpublished = true, []factory.IssueDraft{{Title: "One"}, {Title: "Two"}}, []string{"a.go"}
	}), map[string]any{"report_only": 1})
	add(store.Waiting, of(func(r *factory.Report) { r.Question, r.Decision = "Which way?", decision }), nil)
	add(store.Waiting, of(func(r *factory.Report) { r.Question, r.Secret = "To read \x00 the API", "API_KEY" }), nil)
	add(store.NeedsHuman, of(func(r *factory.Report) {
		r.NeedsHuman, r.Why, r.Decision = true, "the reviewer still blocks it", decision
	}), nil)
	add(store.NeedsHuman, of(func(r *factory.Report) { r.Decision, r.Lost = decision, "its worktree is gone" }), nil)
	add(store.NeedsHuman, of(func(r *factory.Report) { r.Decision, r.Worktree = decision, repo.Worktree{} }), nil)
	add(store.NeedsHuman, of(func(r *factory.Report) { r.Decision, r.NewAgent = decision, &factory.NewAgent{After: 2} }), nil)
	add(store.NeedsHuman, of(func(r *factory.Report) {
		r.Decision, r.Rounds[0].Agent.SessionID, r.Rounds[1].Agent.SessionID = decision, "", ""
	}), nil)
	add(store.NeedsHuman, of(func(r *factory.Report) { r.Decision, r.Rounds, r.Worktree = decision, nil, repo.Worktree{} }), map[string]any{"plan": 1})
	add(store.NeedsHuman, of(func(r *factory.Report) {
		r.Decision, r.Rounds, r.Worktree = decision, nil, repo.Worktree{}
		r.Plan = &factory.Plan{Verdict: factory.PlanReady, Text: "The task, at length."}
	}), map[string]any{"plan": 1})
	left := &factory.NewAgent{After: 2, Left: &factory.Report{Machine: "laptop", Description: "At length."}}
	add(store.Queued, of(func(r *factory.Report) { r.NewAgent = left }), map[string]any{"machine": "desk", "ran_on": "server"})
	// Claude Code could not run the round of the new agent, so what the task did is where the one before left it.
	for _, change := range []func(*factory.Round){func(*factory.Round) {}, func(rd *factory.Round) { rd.Tried = true }, func(rd *factory.Round) { rd.CommittedBy = true },
		func(rd *factory.Round) { rd.Gates = []gates.Outcome{} }, func(rd *factory.Round) { rd.Changes = []repo.Change{{Path: "a.go"}} }} {
		add(store.NeedsHuman, of(func(r *factory.Report) {
			rd := factory.Round{Number: 3, Agent: agent.Result{SessionID: "s-new"}}
			change(&rd)
			r.Rounds, r.NewAgent, r.NeedsHuman, r.Why = append(r.Rounds, rd), left, true, agent.ErrSignedOut.Error()
		}), map[string]any{"machine": "desk", "ran_on": "desk"})
	}
	add(store.NotDone, of(func(r *factory.Report) { r.Why = "2 rounds and the gates fail" }), nil)
	add(store.Failed, of(same), map[string]any{"error": "the computer stopped answering", "machine": "desk"})
	add(store.Failed, "", nil)
	add(store.Failed, "null", nil)
	add(store.Failed, "[]", nil)
	add(store.Failed, `{"Rounds": [{"Number"`, nil)
	add(store.Cancelled, `{"Why": "stopped"}`, nil)

	// Pull requests kamar judges by what their task's report says: one that meets every condition, whose round at the minor
	// findings has no proofs of its own, and one that lacks each of what a report may lack.
	proven := func(r *factory.Report) {
		r.Log = []repo.Made{{SHA: "0ld", Subject: "feat: one"}, {SHA: "def456", Subject: "fix: two"}}
		r.Rounds[0].Proofs = []factory.Proof{{Point: "It works", Files: []string{"go-test.txt"}}, {Point: "It ships", NotDone: "no server here"}}
		r.Rounds[1].Minors, r.Rounds[1].Review.Findings = true, nil
	}
	for i, change := range []func(*factory.Report){
		func(*factory.Report) {},
		func(r *factory.Report) { r.Rounds[1].Left = []string{"a.go:3: it is on purpose"} },
		func(r *factory.Report) { r.Rounds[0].Unproven = []string{"It works"} },
		func(r *factory.Report) { r.Rounds[0].Proofs[0].Files = nil },
		func(r *factory.Report) { r.Rounds[1].Minors = false },
		func(r *factory.Report) { r.Log = append(r.Log, repo.Made{SHA: "0ther", Subject: "fix: three"}) },
		func(r *factory.Report) { r.Log = nil },
	} {
		number := 8 + i
		add(store.Done, of(func(r *factory.Report) { proven(r); change(r) }), map[string]any{"pr_number": number, "issue": "ENG-" + fmt.Sprint(number)})
		k.pull(number, fmt.Sprintf("%08d", n), "def456")
		if err := k.s.Store.SetFlag(watch.ChecksRead("acme/api", number), `{"sha":"def456","total":1,"passed":1}`); err != nil {
			k.t.Fatal(err)
		}
		brief, _ := json.Marshal(factory.Brief{SHA: "def456", Summary: "Does it."})
		if err := k.s.Store.SetBrief("acme/api", number, "def456", brief); err != nil {
			k.t.Fatal(err)
		}
	}

	// A note a task learned, and what the last task was given it for.
	if _, err := k.s.Store.PutBrain("projects/acme/pager.md", []byte(pager), "", "PC", "push"); err != nil {
		k.t.Fatal(err)
	}
	if err := k.s.Store.SetLearned("00000036", []store.LearnedNote{{Name: "pager", Shelf: "acme", Outcome: store.NoteKept, Path: "projects/acme/pager.md", At: now}}); err != nil {
		k.t.Fatal(err)
	}
	add(store.Done, of(func(r *factory.Report) { r.Received = &factory.Received{Block: []string{"projects/acme/pager.md"}} }), nil)
	if _, err := k.s.Store.DB().Exec(`INSERT INTO pages (id, title, task, version, created_at, updated_at) VALUES ('page0001', 'A mockup', '00000006', 1, ?1, ?1)`, stamp); err != nil {
		k.t.Fatal(err)
	}
}

// pull has kamar follow an open pull request of a task.
func (k *kit) pull(number int, task, head string) {
	k.t.Helper()
	created := time.Now().Add(time.Duration(number-1000) * time.Second)
	if err := k.s.Store.SavePull(store.Pull{Repo: "acme/api", TaskID: task, Pull: github.Pull{Number: number, Title: "Of " + task, Author: "someone", State: "open",
		Created: created, Updated: created, HeadSHA: head, URL: fmt.Sprintf("https://github.com/acme/api/pull/%d", number)}, Files: []github.File{{Path: "a.go"}}}); err != nil {
		k.t.Fatal(err)
	}
}

// someTime is a time in what a list gives, or its seconds as the cursors have them.
var someTime = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d[0-9.]*(Z|[+-]\d\d:\d\d)|\b[12]\d{9}\b`)

// fading is what a note given a while ago still weighs, which goes down as time passes.
var fading = regexp.MustCompile(`"shown":0\.999\d*`)

// lists is what each list gives, but for the times, and of the settings only how the gates of each repository went.
func (k *kit) lists() map[string]string {
	k.t.Helper()
	out := map[string]string{}
	for _, c := range listCalls {
		got := k.list(c)
		if c == "/api/settings" {
			var v struct {
				Repos []struct{ Last json.RawMessage }
			}
			if err := json.Unmarshal([]byte(got), &v); err != nil || len(v.Repos) != 1 {
				k.t.Fatalf("%v in %s", err, got)
			}
			got = string(v.Repos[0].Last)
		}
		out[c] = fading.ReplaceAllString(someTime.ReplaceAllString(got, "<time>"), `"shown":0.999`)
	}
	return out
}

// TestTheListsGiveWhatTheyGaveWithTheWholeReports holds each list to what it gave while it read each task's whole
// report, kept in testdata/lists.json; KAMAR_RECORD_LISTS=1 records it anew.
func TestTheListsGiveWhatTheyGaveWithTheWholeReports(t *testing.T) {
	k := setupLists(t)
	k.seedLists()
	got, golden := k.lists(), filepath.Join("testdata", "lists.json")
	if os.Getenv("KAMAR_RECORD_LISTS") != "" {
		data, _ := json.MarshalIndent(got, "", "\t")
		if err := os.WriteFile(golden, append(data, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]string
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	for _, c := range listCalls {
		if got[c] != want[c] {
			t.Errorf("%s gives\n%s\nand gave\n%s", c, got[c], want[c])
		}
	}
}

// TestNoListReadsTheWholeReports takes the whole reports away, so that a list that reads them fails or gives something
// else.
func TestNoListReadsTheWholeReports(t *testing.T) {
	k := setupLists(t)
	k.seedLists()
	want := k.lists()
	if _, err := k.s.Store.DB().Exec(`ALTER TABLE tasks RENAME COLUMN report TO gone`); err != nil {
		t.Fatal(err)
	}
	got := k.lists()
	for _, c := range listCalls {
		if got[c] != want[c] {
			t.Errorf("%s reads the whole reports: without them it gives\n%s\nand with them\n%s", c, got[c], want[c])
		}
	}
}

// TestALongReadDoesNotHoldUpTheHandingOutOfWork asks for work, and for a list, while a read of every task's whole report
// is under way: it ends only once both have answered.
func TestALongReadDoesNotHoldUpTheHandingOutOfWork(t *testing.T) {
	k := setupLists(t)
	k.seedLists()
	task, err := k.s.Store.Add(store.Task{Source: listSource, Text: "x", Machine: "desk"})
	if err != nil {
		t.Fatal(err)
	}
	user := k.token
	_, body := k.do("POST", "/api/machines/connect", `{"name":"desk"}`)
	var got struct{ Token string }
	if err := json.Unmarshal([]byte(body), &got); err != nil || got.Token == "" {
		t.Fatalf("connecting the desk: %v %s", err, body)
	}
	k.client.Timeout = 20 * time.Second
	enough := errors.New("enough")
	err = k.s.Store.EachSince(time.Time{}, func(store.Task) error {
		k.token = got.Token
		if _, body := k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`); !strings.Contains(body, task.ID) {
			t.Errorf("the desk got %s", body)
		}
		k.token = user
		k.list("/api/status")
		return enough
	})
	if !errors.Is(err, enough) {
		t.Errorf("the long read: %v", err)
	}
}

// seeded are the lists of what only seedLists makes.
var seeded = regexp.MustCompile(`5c4ed01e|90a4d001|/api/pulls/|/api/wong/note`)

// TestMeasureLists says how long each list takes over 500 tasks with 100 MB of reports, one of them of 2 MB, and 20 open
// pull requests, the median of a few calls. It checks nothing, and runs only when asked with KAMAR_MEASURE_LISTS=1.
func TestMeasureLists(t *testing.T) {
	if os.Getenv("KAMAR_MEASURE_LISTS") == "" {
		t.Skip("KAMAR_MEASURE_LISTS=1 measures the lists")
	}
	k := setupLists(t)
	big, usual := reportJSON(t, longReport(3, 105_000)), reportJSON(t, longReport(3, 10_100))
	total, now := 0, time.Now()
	for i := range 500 {
		state, report := store.Done, usual
		switch {
		case i == 250:
			report = big
		case i%50 == 1:
			state = store.NeedsHuman
		case i%50 == 2:
			state = store.Backlog
		}
		total += len(report)
		k.addRaw(fmt.Sprintf("%08d", i+1), state, report, now.Add(-time.Duration(500-i)*30*time.Minute), map[string]any{"chat": "c1"})
		if i >= 480 {
			k.pull(i, fmt.Sprintf("%08d", i+1), "def456")
		}
	}
	stamp := now.UTC().Format(time.RFC3339)
	if _, err := k.s.Store.DB().Exec(`INSERT INTO chats (id, title, repo, permission, state, created_at, updated_at) VALUES ('c1', 'a chat', '', 'auto', 'idle', ?, ?)`, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	t.Logf("%d MB of reports, the biggest of %d KB", total>>20, len(big)>>10)
	for _, c := range append(slices.Clone(listCalls), "/api/metrics", "/api/tasks/00000251") {
		if seeded.MatchString(c) {
			continue
		}
		var took []time.Duration
		for range 3 {
			at := time.Now()
			k.list(c)
			took = append(took, time.Since(at))
		}
		slices.Sort(took)
		t.Logf("%-50s %8.1f ms", c, float64(took[1].Microseconds())/1000)
	}
}
