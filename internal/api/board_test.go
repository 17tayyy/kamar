package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

func (k *kit) board(query string) boardView {
	k.t.Helper()
	code, body := k.do("GET", "/api/board"+query, "")
	var v boardView
	if err := json.Unmarshal([]byte(body), &v); code != http.StatusOK || err != nil {
		k.t.Fatalf("the board = %d %s", code, body)
	}
	return v
}

func (k *kit) add(t store.Task) store.Task {
	k.t.Helper()
	if t.Source == "" {
		t.Source = listSource
	}
	got, err := k.s.Store.Add(t)
	if err != nil {
		k.t.Fatal(err)
	}
	return got
}

// titles are the cards of a column by their titles, in its order.
func titles[T any](cards []T, title func(T) string) string {
	var out []string
	for _, c := range cards {
		out = append(out, title(c))
	}
	return strings.Join(out, ", ")
}

func endedOf(cards []boardEnded) string {
	return titles(cards, func(c boardEnded) string { return c.Title + ":" + c.Kind })
}

func TestTheBoardSaysHowEachIssueStarts(t *testing.T) {
	k := setupLists(t)
	k.issueSources(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `[{"number":12,"title":"With a task","state":"open","html_url":"u12","updated_at":"2026-11-16T09:00:00Z","labels":[{"name":"bug"}]},
			{"number":13,"title":"With no task","state":"open","html_url":"u13","updated_at":"2026-11-15T09:00:00Z","labels":[{"name":"search"}]}]`)
	})
	if err := k.s.Config.Update(func(c *config.Config) error { c.Autostart.On = true; return nil }); err != nil {
		t.Fatal(err)
	}
	first := k.add(store.Task{Text: "Alone", State: store.Backlog, Start: store.Auto, Issue: "acme/api#12"})
	k.add(store.Task{Text: "Behind\n\nIn detail.", State: store.Backlog, Start: store.Auto, After: []string{first.ID}})
	k.add(store.Task{Text: "By hand", State: store.Backlog})
	k.add(store.Task{Text: "Asks", Start: store.Ask})
	// The first board has the issues read, which the next one shows.
	if v := k.board(""); v.GitHub.State != "reading" || len(v.Issues) != 3 {
		t.Errorf("before the issues were ever read: %+v", v)
	}
	k.s.Settle()
	v := k.board("")
	got := titles(v.Issues, func(c boardIssue) string { return c.Title + ":" + c.Starts })
	if want := "Alone:alone, Behind:after, By hand:person, With no task:person"; got != want {
		t.Fatalf("the issues are %s, not %s", got, want)
	}
	if a := v.Issues[1].After; len(a) != 1 || a[0] != (boardRef{Task: first.ID, Title: "Alone"}) {
		t.Errorf("the one behind goes after %+v", a)
	}
	if c := v.Issues[0]; c.URL != "u12" || !slices.Equal(c.Labels, []string{"bug"}) || c.Task != first.ID {
		t.Errorf("a task does not say what its issue does: %+v", c)
	}
	if c := v.Issues[3]; c.Issue != "acme/api#13" || c.Task != "" || c.Repo != "acme/api" || c.Project != "api" {
		t.Errorf("the issue with no task = %+v", c)
	}
	if v.GitHub.State != "ok" || v.Linear.State != "none" {
		t.Errorf("the sources = %+v %+v", v.GitHub, v.Linear)
	}
	if got := titles(v.Waiting, func(c boardWait) string { return c.Title + ":" + c.Kind }); got != "Asks:scheduled" {
		t.Errorf("what waits for the OK is %s", got)
	}
}

// issueSources has kamar read the issues of GitHub from answer.
func (k *kit) issueSources(answer http.HandlerFunc) {
	k.t.Helper()
	gh := httptest.NewServer(answer)
	k.t.Cleanup(gh.Close)
	k.t.Cleanup(k.s.Settle)
	k.s.Sources = map[string]Source{"issue": &GitHubIssues{Config: k.s.Config, Keyed: func() bool { return true },
		Access: func(ctx context.Context, source string) (github.Repo, github.Client, error) {
			r, err := github.Upstream(ctx, source)
			return r, github.Client{Token: "t", API: gh.URL}, err
		}}}
}

func TestTheBoardSaysWhatEachTaskUnderWayDoesOrWaitsFor(t *testing.T) {
	k := setupLists(t)
	now := time.Now().UTC().Truncate(time.Second)
	report := reportJSON(t, factory.Report{Changes: []repo.Change{{Path: "a.go", Additions: 5, Deletions: 1, Patch: "At length."}, {Path: "b.go", Additions: 2}},
		Rounds: []factory.Round{{Number: 1}, {Number: 2}}})
	k.addRaw("00000001", store.Running, report, now.Add(-time.Hour), nil)
	k.addRaw("00000002", store.Running, report, now.Add(-time.Hour), map[string]any{"machine": "desk"})
	k.addRaw("00000003", store.Queued, "", now.Add(-time.Hour), nil)
	k.addRaw("00000004", store.Queued, "", now.Add(-time.Hour), map[string]any{"machine": "laptop"})
	if err := k.s.Store.LiveChanges("00000002", json.RawMessage(`{"files":[{"path":"a.go","additions":30,"deletions":4},{"path":"b.go","additions":1}]}`)); err != nil {
		t.Fatal(err)
	}
	runs := filepath.Join(k.s.Data, "runs", "00000001")
	if err := os.MkdirAll(runs, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runs, "review-2.jsonl"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	say := func(c boardWork) string {
		return fmt.Sprintf("%s %s %s %d +%d -%d %s", strings.TrimLeft(c.Task, "0"), c.State, c.Machine, c.Round, c.Additions, c.Deletions, c.Waits)
	}
	v := k.board("")
	want := "1 running server 2 +7 -1 , 2 running desk 2 +31 -4 , 3 queued server 0 +0 -0 slot, 4 queued laptop 0 +0 -0 machine_off"
	if got := titles(v.Working, say); got != want {
		t.Fatalf("the work under way is\n%s\nnot\n%s", got, want)
	}
	if c := v.Working[0]; c.Phase != factory.StepReview || c.Since == nil || !c.Since.Equal(now.Add(-time.Hour+time.Minute)) {
		t.Errorf("the running one = %+v", c)
	}
	if c := v.Working[0]; c.Doing != nil {
		t.Errorf("before its agent uses a tool it does %+v", c.Doing)
	}
	log := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(runs, name+".jsonl"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		later := now.Add(time.Minute)
		if err := os.Chtimes(filepath.Join(runs, name+".jsonl"), later, later); err != nil {
			t.Fatal(err)
		}
	}
	use := func(tool, input string) string {
		return `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"` + tool + `","input":` + input + `}]}}` + "\n"
	}
	if err := os.Remove(filepath.Join(runs, "review-2.jsonl")); err != nil {
		t.Fatal(err)
	}
	planned := use("Read", `{"file_path":"plan.md"}`)
	log("plan-1", planned)
	if c := k.board("").Working[0]; c.Phase != factory.StepSetup || c.Doing == nil || c.Doing.Tool != "Read" || c.Doing.Detail != "plan.md" {
		t.Errorf("while an agent plans it says %q, %+v", c.Phase, c.Doing)
	}
	log("plan-1", planned+`{"type":"result","subtype":"success"}`+"\n")
	if c := k.board("").Working[0]; c.Phase != factory.StepSetup || c.Doing != nil {
		t.Errorf("once it planned, with its worktree made ready, it says %q, %+v", c.Phase, c.Doing)
	}
	if err := os.Remove(filepath.Join(runs, "plan-1.jsonl")); err != nil {
		t.Fatal(err)
	}
	used := use("Bash", `{"command":"go test ./..."}`) + use("Edit", `{"file_path":"a.go"}`) +
		`{"type":"user","message":{"content":[{"type":"tool_result","content":"` + strings.Repeat("x", 200<<10) + `"}]}}` + "\n" +
		`{"type":"assistant","message":{"content":[{"type":"text","text":"On it."}]}}` + "\n"
	log("implement-3", used)
	if c := k.board("").Working[0]; c.Phase != factory.StepWork || c.Doing == nil || c.Doing.Tool != "Edit" || c.Doing.Detail != "a.go" {
		t.Errorf("while its agent edits it says %q, %+v", c.Phase, c.Doing)
	}
	log("implement-3", used+`{"type":"result","subtype":"success"}`+"\n")
	if c := k.board("").Working[0]; c.Phase != factory.StepGates || c.Doing != nil {
		t.Errorf("while its gates run it says %q, %+v", c.Phase, c.Doing)
	}
	if err := k.s.Store.SetPaused(true); err != nil {
		t.Fatal(err)
	}
	if v := k.board(""); v.Working[2].Waits != "paused" || v.Working[3].Waits != "paused" {
		t.Errorf("with the queue paused they wait for %+v", v.Working[2:])
	}
}

// TestTheBoardSaysWhichQueuedTasksTheirComputerPassesOver has a computer with one slot and tasks it never starts ahead of
// the one it does.
func TestTheBoardSaysWhichQueuedTasksTheirComputerPassesOver(t *testing.T) {
	k := setupLists(t)
	d, _, err := k.s.Store.AddDevice("desk")
	if err != nil {
		t.Fatal(err)
	}
	if err := k.s.Store.SetMachine(d.ID, "desk", 1); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	desk := func(id, ranOn string, ago time.Duration) {
		k.addRaw(id, store.Queued, "", now.Add(-ago), map[string]any{"machine": "desk", "ran_on": ranOn})
	}
	desk("00000001", "laptop", 3*time.Hour)
	desk("00000002", "", 2*time.Hour)
	desk("00000003", "", time.Hour)
	want := func(when, want string) {
		t.Helper()
		if got := titles(k.board("").Working, func(c boardWork) string { return strings.TrimLeft(c.Task, "0") + ":" + c.Waits }); got != want {
			t.Errorf("%s they wait for %s, not %s", when, got, want)
		}
	}
	want("on a computer that takes them all", "1:, 2:slot, 3:slot")
	moves := k.s.boardMoves(now)
	if _, err := k.s.Store.PauseMachine("desk", store.MachinePause{}); err != nil {
		t.Fatal(err)
	}
	want("on a paused computer", "1:machine_paused, 2:machine_paused, 3:machine_paused")
	if k.s.boardMoves(now) == moves {
		t.Error("the pause of a computer does not move the board")
	}
	if _, err := k.s.Store.ResumeMachine("desk"); err != nil {
		t.Fatal(err)
	}
	want("on a computer resumed", "1:, 2:slot, 3:slot")
	if err := k.s.Store.SetFlag(store.StaysWorker("desk"), "v0.1.0"); err != nil {
		t.Fatal(err)
	}
	want("with a kamar there that cannot go on with another's", "1:machine_updating, 2:, 3:slot")
	if _, err := k.s.Store.DB().Exec(`UPDATE tasks SET source = '/code/other' WHERE id != '00000003'`); err != nil {
		t.Fatal(err)
	}
	if err := k.s.Store.SetMachineRepos("desk", []string{listSource}); err != nil {
		t.Fatal(err)
	}
	want("with the repository of two taken from it", "1:machine_repo, 2:machine_repo, 3:")
	if got, ok, err := k.s.Store.ClaimFor("desk", d.ID); err != nil || !ok || got.ID != "00000003" {
		t.Errorf("the queue starts %s, %v, %v", got.ID, ok, err)
	}
}

// TestTheBoardSaysWhyNoComputerTakesWhatAnyMay has one in the backlog and one in the queue, which say the same.
func TestTheBoardSaysWhyNoComputerTakesWhatAnyMay(t *testing.T) {
	k := setupLists(t)
	if err := k.s.Config.Update(func(c *config.Config) error { c.Autostart.On = true; return nil }); err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, name := range []string{"desk", "laptop"} {
		d, _, err := k.s.Store.AddDevice(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := k.s.Store.SetMachine(d.ID, name, 1); err != nil {
			t.Fatal(err)
		}
		ids[name] = d.ID
	}
	k.add(store.Task{Text: "To start", State: store.Backlog, Start: store.Auto, Machine: store.AnyMachine})
	k.addRaw("00000001", store.Queued, "", time.Now().Add(-time.Hour), map[string]any{"machine": store.AnyMachine})
	want := func(when, waits string) {
		t.Helper()
		v := k.board("")
		if i, q := v.Issues[0], v.Working[0]; i.Waits != waits || q.Waits != waits || i.Machine != store.AnyMachine || q.Machine != store.AnyMachine {
			t.Errorf("%s they wait for %q on %s and %q on %s, not for %q", when, i.Waits, i.Machine, q.Waits, q.Machine, waits)
		}
	}
	pause := func(name string) {
		t.Helper()
		if _, err := k.s.Store.PauseMachine(name, store.MachinePause{}); err != nil {
			t.Fatal(err)
		}
	}
	update := func(name string, on bool) {
		t.Helper()
		if _, err := k.s.Store.SetUpdating(ids[name], on); err != nil {
			t.Fatal(err)
		}
	}
	take := func(sources []string) {
		t.Helper()
		for name := range ids {
			if err := k.s.Store.SetMachineRepos(name, sources); err != nil {
				t.Fatal(err)
			}
		}
	}
	take([]string{"/code/other"})
	want("with all on and none taking the repository", "machine_repo")
	take(nil)
	pause("desk")
	pause("laptop")
	want("with all paused", "machine_paused")
	// Past the while a computer that is on asks for work in, and not the longer one of those that update.
	k.at(time.Now().Add(store.MachineGone + time.Second))
	want("with all paused and shut down", "machine_paused")
	if _, err := k.s.Store.ResumeMachine("desk"); err != nil {
		t.Fatal(err)
	}
	want("with one paused and one off", "machine_paused")
	update("desk", true)
	want("with one paused and one updating", "machine_updating")
	if _, err := k.s.Store.ResumeMachine("laptop"); err != nil {
		t.Fatal(err)
	}
	want("with one updating and one off", "machine_updating")
	update("laptop", true)
	want("with all updating", "machine_updating")
	update("desk", false)
	update("laptop", false)
	want("with all off", "machine_off")
	// Kamar's server, once it takes them, is one more: held, it is about to update.
	if err := k.s.Store.SetServerTakesAny(); err != nil {
		t.Fatal(err)
	}
	if err := k.s.Store.HoldServer("an update"); err != nil {
		t.Fatal(err)
	}
	want("with the server about to update and the rest off", "machine_updating")
}

func TestTheBoardShowsWhatWaitsWithAllItTakesToDecide(t *testing.T) {
	k := setupLists(t)
	now := time.Now().UTC().Truncate(time.Second)
	k.addRaw("00000001", store.Waiting, reportJSON(t, factory.Report{Question: "Which way?", Decision: &factory.Decision{Question: "Left or right?", Context: "Both work",
		Recommended: 2, Options: []factory.Option{{Label: "Left", Effect: "it goes left"}, {Label: "Right", Effect: "it goes right"}}}}), now.Add(-time.Hour), nil)
	k.addRaw("00000002", store.Waiting, reportJSON(t, factory.Report{Question: "To read the API", Secret: "API_KEY"}), now.Add(-time.Hour), nil)
	k.addRaw("00000003", store.Done, reportJSON(t, factory.Report{Rounds: []factory.Round{{Number: 1}, {Number: 2}, {Number: 3}}}), now.Add(-time.Hour),
		map[string]any{"pr_number": 7, "pr_url": "https://github.com/acme/api/pull/7", "issue": "ENG-7"})
	if err := k.s.Store.SavePull(store.Pull{Repo: "acme/api", TaskID: "00000003", Pull: github.Pull{Number: 7, Title: "Keep the cart", State: "open", HeadSHA: "abc",
		Created: now, Updated: now, URL: "u7"}, Files: []github.File{{Path: "a.go", Additions: 240, Deletions: 20}}}); err != nil {
		t.Fatal(err)
	}
	brief, _ := json.Marshal(factory.Brief{SHA: "abc", Summary: "It does.", Risks: []factory.BriefRisk{{Level: "low", What: "x"}, {Level: "medium", What: "y"}}})
	if err := k.s.Store.SetBrief("acme/api", 7, "abc", brief); err != nil {
		t.Fatal(err)
	}
	for round, names := range map[int][]string{1: {"old.png"}, 2: {"a-test.txt", "cart.png", "later.png"}, 3: {"go-test.txt"}} {
		dir := factory.EvidenceDir(k.s.Data, "00000003", round)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		for _, n := range names {
			if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	v := k.board("")
	if got := titles(v.Waiting, func(c boardWait) string { return c.Task + ":" + c.Kind }); got != "00000002:secret, 00000001:question, 00000003:pull" {
		t.Fatalf("what waits is %s", got)
	}
	if c := v.Waiting[0]; c.Secret != "API_KEY" || c.Question != "To read the API" {
		t.Errorf("the missing secret = %+v", c)
	}
	if c := v.Waiting[1]; c.Question != "Left or right?" || c.Context != "Both work" || c.Recommended != 2 ||
		!slices.Equal(c.Options, []boardOption{{1, "Left", "it goes left", ""}, {2, "Right", "it goes right", ""}}) {
		t.Errorf("the question = %+v", c)
	}
	c := v.Waiting[2]
	if p := c.Pull; c.Title != "Keep the cart" || c.Issue != "ENG-7" || p.Number != 7 || p.Rounds != 3 || p.Additions != 240 || p.Deletions != 20 || p.Risk != "medium" ||
		p.Image == nil || *p.Image != (boardImage{2, "cart.png", "/api/tasks/00000003/evidence/2/cart.png"}) {
		t.Errorf("the pull request = %+v %+v", c, c.Pull)
	}
	if code, _ := k.do("GET", c.Pull.Image.URL, ""); code != http.StatusOK {
		t.Errorf("its image = %d", code)
	}
	if len(v.Ended) != 0 {
		t.Errorf("a task whose pull request waits ended too: %s", endedOf(v.Ended))
	}
}

func TestATaskThatDidNotMakeItIsWithWhatEndedUntilItGoesOnOrIsDropped(t *testing.T) {
	k := setupLists(t)
	// By a clock of its own: just after midnight, what ended minutes ago ended yesterday.
	k.at(historyNow)
	old := historyNow.AddDate(0, 0, -40)
	why := reportJSON(t, factory.Report{NeedsHuman: true, Why: "the reviewer still blocks it"})
	k.addRaw("00000001", store.NeedsHuman, why, old, nil)
	k.addRaw("00000002", store.Failed, "", old.Add(time.Hour), map[string]any{"error": "the computer stopped answering"})
	k.addRaw("00000003", store.NotDone, reportJSON(t, factory.Report{Why: "2 rounds and the gates fail"}), old.Add(2*time.Hour), nil)
	k.addRaw("00000004", store.NeedsHuman, why, historyNow.Add(-10*time.Minute), nil)
	k.addRaw("00000005", store.Done, "", old, nil)
	v := k.board("")
	if got, want := titles(v.Ended, func(c boardEnded) string { return c.Task[7:] + ":" + c.Kind + ":" + c.Why }),
		"4:failed:the reviewer still blocks it, 3:failed:2 rounds and the gates fail, 2:failed:the computer stopped answering, 1:failed:the reviewer still blocks it"; got != want {
		t.Fatalf("what did not make it is\n%s\nnot\n%s", got, want)
	}
	if len(v.Waiting) != 0 || v.EndedYesterday != 0 {
		t.Errorf("%d wait and %d ended yesterday", len(v.Waiting), v.EndedYesterday)
	}
	if err := k.s.Store.Answer("00000003", "try again"); err != nil {
		t.Fatal(err)
	}
	if _, err := k.s.Store.Cancel("00000001", store.Stop{By: store.StopByUser}); err != nil {
		t.Fatal(err)
	}
	if v = k.board(""); titles(v.Ended, func(c boardEnded) string { return c.Task[7:] }) != "4, 2" || len(v.Working) != 1 {
		t.Errorf("once one goes on and another is dropped, what ended is %s and %d are under way", endedOf(v.Ended), len(v.Working))
	}
}

// A pull request opened by hand from the branch of a task that failed is that task's, whatever the day it merged: the board
// says what the history does.
func TestATaskThatFailedAndWentInWithAPullRequestOpenedByHandWentIn(t *testing.T) {
	k := setupHistory(t)
	for i, state := range []store.State{store.Failed, store.NotDone, store.NeedsHuman} {
		id := fmt.Sprintf("%08d", i+1)
		k.ended(id, state, historyNow.Add(-5*time.Hour), map[string]any{"error": "it broke"})
		k.closed("acme/api", 10+i, id, "ann", "main", historyNow.Add(-time.Duration(i+1)*time.Hour))
	}
	// This one was closed with nothing merged.
	k.ended("00000004", store.Failed, historyNow.Add(-5*time.Hour), map[string]any{"error": "it broke"})
	k.closed("acme/api", 14, "00000004", "ann", "", historyNow.Add(-time.Hour))
	says := func() string {
		return titles(k.board("").Ended, func(c boardEnded) string { return c.Task[7:] + ":" + c.Kind + ":" + c.Pull + ":" + c.Why })
	}
	if got, want := says(), "1:merged:acme/api#10:, 2:merged:acme/api#11:, 3:merged:acme/api#12:, 4:failed:acme/api#14:it broke"; got != want {
		t.Errorf("the day it merges the board has\n%s\nnot\n%s", got, want)
	}
	v := k.history("")
	if got, want := keysOf(v.Days[len(v.Days)-1:]), "task:00000001=merged task:00000002=merged task:00000003=merged"; !strings.Contains(got, want) {
		t.Errorf("the history has %s", got)
	}
	k.at(historyNow.AddDate(0, 0, 3))
	if got, want := says(), "4:failed:acme/api#14:it broke"; got != want {
		t.Errorf("three days after the board has %s, not %s", got, want)
	}
}

// What the board says can go on is what answering it takes.
func TestTheBoardSaysWhichTasksCanGoOn(t *testing.T) {
	k := setupLists(t)
	at := time.Now().Add(-time.Hour)
	goes := factory.Report{Worktree: repo.Worktree{Dir: "/w/1"}, Rounds: []factory.Round{{Number: 1, Agent: agent.Result{SessionID: "s1"}}}}
	lost, noSession := goes, goes
	lost.Lost, noSession.Rounds = "its worktree is gone", nil
	reports := []factory.Report{goes, lost, noSession, {Why: "it never started"}}
	for i, r := range reports {
		k.addRaw(fmt.Sprintf("0000000%d", i+1), store.Failed, reportJSON(t, r), at, nil)
		r.Question = "Which way?"
		k.addRaw(fmt.Sprintf("0000001%d", i+1), store.Waiting, reportJSON(t, r), at, nil)
	}
	k.addRaw("00000005", store.Failed, "", at, nil)
	v := k.board("")
	can := map[string]bool{}
	for _, c := range v.Ended {
		can[c.Task] = c.CanGoOn
	}
	for _, c := range v.Waiting {
		can[c.Task] = !c.NoAgent
	}
	if len(can) != 9 || !can["00000001"] || !can["00000011"] {
		t.Fatalf("what can go on is %v", can)
	}
	for id, says := range can {
		if code, body := k.do("POST", "/api/tasks/"+id+"/answer", `{"answer":"go on"}`); (code == http.StatusOK) != says {
			t.Errorf("the board says %s can go on: %v, and answering it gives %d %s", id, says, code, body)
		}
	}
}

func TestTheBoardLeavesOutProposalsOfNotesAlone(t *testing.T) {
	k := setupLists(t)
	if err := k.s.Config.Update(func(c *config.Config) error { off := false; c.ReviewNotes = &off; return nil }); err != nil {
		t.Fatal(err)
	}
	note := store.Item{Kind: store.ItemNote, Shelf: "acme", Note: pager}
	for _, items := range [][]store.Item{{note}, {note, {Kind: store.ItemTask, Repo: "acme/api", Source: listSource, Task: "Fix the pager"}}} {
		if _, err := k.s.Store.Propose(store.Proposal{Why: "w", Items: items}); err != nil {
			t.Fatal(err)
		}
	}
	if got := titles(k.board("").Waiting, func(c boardWait) string { return c.Kind + ":" + c.Title }); got != "proposal:Fix the pager" {
		t.Errorf("what waits is %s", got)
	}
}

// inboxOfTheApp is what the app's inbox reads, each part from its route.
func (k *kit) inboxOfTheApp() inboxReads {
	k.t.Helper()
	var in inboxReads
	for path, out := range map[string]any{"/api/status": &in.Status, "/api/pulls?state=open&limit=200": &in.Open, "/api/decisions": &in.Decisions,
		"/api/suggestions": &in.Suggestions} {
		if code, body := k.do("GET", path, ""); code != http.StatusOK || json.Unmarshal([]byte(body), out) != nil {
			k.t.Fatalf("%s = %d %s", path, code, body)
		}
	}
	return in
}

// TestTheBoardShowsWhatTheInboxCounts holds the board to the keys of waits.go, but for the kind it leaves out.
func TestTheBoardShowsWhatTheInboxCounts(t *testing.T) {
	k := setupLists(t)
	k.seedLists()
	k.addRaw("00000090", store.Backlog, "", time.Now(), nil)
	if _, err := k.s.Store.DB().Exec(`UPDATE tasks SET start_mode = 'ask' WHERE id = '00000090'`); err != nil {
		t.Fatal(err)
	}
	if _, err := k.s.Store.Propose(store.Proposal{Why: "w", Items: []store.Item{{Kind: store.ItemTask, Repo: "acme/api", Source: listSource, Task: "Fix it"}}}); err != nil {
		t.Fatal(err)
	}
	k.s.setSuggestion(listSource, suggestion{State: "ready", At: time.Now().UTC()})
	in := k.inboxOfTheApp()
	counted, err := k.s.inboxNow(context.Background(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got, want := counted.keys(), in.keys(); !slices.Equal(got, want) {
		t.Errorf("the summary counts\n%s\nand the app reads\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	kinds := map[string]bool{}
	var want []string
	for _, key := range in.keys() {
		kind, _, _ := strings.Cut(key, ":")
		kinds[kind] = true
		if kind != "task" {
			want = append(want, key)
		}
	}
	if len(kinds) != 7 {
		t.Fatalf("the inbox has only %v to compare", kinds)
	}
	v := k.board("")
	var got []string
	for _, c := range v.Waiting {
		// The decisions of a pull request go in its card, which the inbox has apart.
		if c.Decisions != nil && c.Kind == string(waitPull) {
			got = append(got, decisionsKey(*c.Decisions))
		}
		got = append(got, c.Key)
		if c.Title == "" || c.Repo == "" {
			t.Errorf("a card says too little: %+v", c)
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("the board has\n%s\nand the inbox counts\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestAWorkThatWaitsForTwoThingsIsOneCardAndCountsOnce(t *testing.T) {
	k := setupLists(t)
	now := time.Now().UTC().Truncate(time.Second)
	k.addRaw("00000001", store.Waiting, reportJSON(t, factory.Report{Question: "Which way?"}), now.Add(-time.Hour),
		map[string]any{"pr_number": 7, "pr_url": "https://github.com/acme/api/pull/7"})
	k.addRaw("00000002", store.Done, reportJSON(t, factory.Report{}), now.Add(-time.Hour), map[string]any{"pr_number": 8, "pr_url": "https://github.com/acme/api/pull/8"})
	brief := func(sha string) json.RawMessage {
		b, _ := json.Marshal(factory.Brief{SHA: sha, Summary: "It does.", Decisions: []factory.BriefDecision{{What: "It keeps thirty days", Instead: "a week", Kind: "product"}}})
		return b
	}
	for n, task := range map[int]string{7: "00000001", 8: "00000002", 9: ""} {
		sha := fmt.Sprint("sha", n)
		if err := k.s.Store.SavePull(store.Pull{Repo: "acme/api", TaskID: task, Pull: github.Pull{Number: n, Title: fmt.Sprint("Pull ", n), State: "open", HeadSHA: sha,
			Created: now, Updated: now}}); err != nil {
			t.Fatal(err)
		}
		if n != 7 {
			if err := k.s.Store.SetBrief("acme/api", n, sha, brief(sha)); err != nil {
				t.Fatal(err)
			}
		}
	}
	v := k.board("")
	got := map[string]boardWait{}
	for _, c := range v.Waiting {
		if c.Pull == nil {
			t.Fatalf("a card lost its pull request: %+v", c)
		}
		got[c.Pull.Pull] = c
	}
	if len(v.Waiting) != 3 || len(got) != 3 {
		t.Fatalf("three works wait, and the board has %s", titles(v.Waiting, func(c boardWait) string { return c.Key }))
	}
	if c := got["acme/api#7"]; c.Kind != boardQuestion || c.Question != "Which way?" || c.Task != "00000001" {
		t.Errorf("the question with a pull request = %+v", c)
	}
	for _, name := range []string{"acme/api#8", "acme/api#9"} {
		if c := got[name]; c.Kind != string(waitPull) || c.Decisions == nil || len(c.Decisions.Questions) != 1 {
			t.Errorf("the pull request %s with a decision = %+v", name, c)
		}
	}
	// On the page of the pull requests, the one whose task asks something is with those kamar goes on with.
	if f := k.frame(); f.Waiting != 3 || f.Pulls != 2 {
		t.Errorf("the frame counts %d, with %d pull requests", f.Waiting, f.Pulls)
	}
	// One that goes in on its own still waits while it has something to decide.
	k.flag(watch.AutoMerge("acme/api", 9), "squash")
	if f := k.frame(); f.Waiting != 3 || f.Pulls != 1 {
		t.Errorf("with one that goes in on its own, the frame counts %d, with %d pull requests", f.Waiting, f.Pulls)
	}
}

// A pull request is to review once its task ends: until then it is under way with it, as often as the task goes on again.
func TestAPullRequestWaitsForTheUserOnlyOnceItsTaskEnds(t *testing.T) {
	k := setupLists(t)
	now := time.Now().UTC().Truncate(time.Second)
	const id = "00000001"
	k.addRaw(id, store.Done, reportJSON(t, factory.Report{}), now.Add(-time.Hour), map[string]any{"pr_number": 7, "pr_url": "https://github.com/acme/api/pull/7"})
	save := func(state string) {
		t.Helper()
		if err := k.s.Store.SavePull(store.Pull{Repo: "acme/api", TaskID: id, Pull: github.Pull{Number: 7, Title: "Pull 7", State: "open", Draft: state == "draft", HeadSHA: "sha7",
			Created: now, Updated: now}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name, set, pull string
		waits           bool
		// under is how the board has its task among what is under way.
		under string
	}{
		{"done", `state = 'done'`, "open", true, ""},
		{"done, with a draft", `state = 'done'`, "draft", true, ""},
		{"told to go on", `state = 'queued'`, "open", false, "queued"},
		{"running", `state = 'running'`, "open", false, "running"},
		{"running, with a draft", `state = 'running'`, "draft", false, "running"},
		{"stopping", `state = 'running', stop_asked = '2026-11-20T10:00:00Z'`, "open", false, "stopping"},
		{"stopped", `state = 'cancelled', stop_asked = ''`, "open", true, ""},
		{"done again", `state = 'done'`, "open", true, ""},
	} {
		save(c.pull)
		if _, err := k.s.Store.DB().Exec(`UPDATE tasks SET `+c.set+` WHERE id = ?`, id); err != nil {
			t.Fatal(err)
		}
		want, group := []string{}, prsView.working
		if c.waits {
			want, group = []string{"pull:acme/api#7"}, prsView.yours
		}
		v := k.board("")
		got := []string{}
		for _, w := range v.Waiting {
			got = append(got, w.Kind+":"+w.Pull.Pull)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: the inbox has %q, want %q", c.name, got, want)
		}
		if n, daily := k.frame().Waiting, k.s.waitingCount(t.Context()); n != len(want) || daily != len(want) {
			t.Errorf("%s: its number is %d and that of the daily summary %d, want %d", c.name, n, daily, len(want))
		}
		if under := titles(v.Working, func(w boardWork) string { return w.State }); under != c.under {
			t.Errorf("%s: under way there is %q, want %q", c.name, under, c.under)
		}
		if rows := group(k.prs("")); !slices.Equal(numbers(rows), []int{7}) {
			t.Errorf("%s: its page has %v where it should be", c.name, numbers(rows))
		}
	}
}

func (v prsView) working() []prRow { return v.Working }
func (v prsView) yours() []prRow   { return v.Yours }

// What a pull request whose task goes on has to decide can be told to its agent already: it is a question, and says nothing
// of reviewing it.
func TestTheDecisionsOfAPullRequestWhoseTaskGoesOnAreAQuestion(t *testing.T) {
	k := setupLists(t)
	now := time.Now().UTC().Truncate(time.Second)
	brief, _ := json.Marshal(factory.Brief{SHA: "sha", Summary: "It does.", Decisions: []factory.BriefDecision{{What: "It keeps thirty days", Instead: "a week", Kind: "product"}}})
	for n, state := range map[int]store.State{7: store.Running, 8: store.Waiting} {
		id := fmt.Sprintf("%08d", n)
		k.addRaw(id, state, reportJSON(t, factory.Report{Question: "Which way?"}), now.Add(-time.Hour), map[string]any{"pr_number": n, "pr_url": fmt.Sprint("https://github.com/acme/api/pull/", n)})
		if err := k.s.Store.SavePull(store.Pull{Repo: "acme/api", TaskID: id, Pull: github.Pull{Number: n, Title: fmt.Sprint("Pull ", n), State: "open", HeadSHA: "sha", Created: now, Updated: now}}); err != nil {
			t.Fatal(err)
		}
		if err := k.s.Store.SetBrief("acme/api", n, "sha", brief); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for _, w := range k.board("").Waiting {
		if w.Decisions == nil || len(w.Decisions.Questions) != 1 {
			t.Fatalf("a card lost what there is to decide: %+v", w)
		}
		got = append(got, fmt.Sprintf("%s of %s, with its pull request %t", w.Kind, w.Task, w.Pull != nil))
	}
	slices.Sort(got)
	if want := []string{"decisions of 00000007, with its pull request false", "question of 00000008, with its pull request true"}; !slices.Equal(got, want) {
		t.Errorf("what waits is %q, want %q", got, want)
	}
	if n, daily := k.frame().Waiting, k.s.waitingCount(t.Context()); n != 2 || daily != 2 {
		t.Errorf("two works wait, and the number is %d and that of the daily summary %d", n, daily)
	}
	// Its agent hears it as it works.
	question := k.board("").Waiting
	at := slices.IndexFunc(question, func(w boardWait) bool { return w.Task == "00000007" })
	if code, body := k.do("POST", "/api/pulls/acme/api/7/decisions/"+question[at].Decisions.Questions[0].ID, `{"option":2}`); code != http.StatusOK {
		t.Fatalf("answering it = %d %s", code, body)
	}
	if told, err := k.s.Store.TaskMessages("00000007"); err != nil || len(told) != 1 || !strings.Contains(told[0].Text, "a week") {
		t.Errorf("its agent was told %+v, %v", told, err)
	}
	if f := k.frame(); f.Waiting != 1 {
		t.Errorf("once answered, the number is %d", f.Waiting)
	}
}

func TestTheBoardShowsWhatEndedTodayWhereTheUserIs(t *testing.T) {
	k := setupLists(t)
	if err := k.s.Config.Update(func(c *config.Config) error { c.Strange.Zone = "Asia/Tokyo"; return nil }); err != nil {
		t.Fatal(err)
	}
	// It is the 23rd, 01:30, in Tokyo, and still the 22nd in UTC.
	now := time.Date(2026, 12, 22, 16, 30, 0, 0, time.UTC)
	k.s.Now = func() time.Time { return now }
	merged := func(number int, task string, at time.Time) {
		if err := k.s.Store.SavePull(store.Pull{Repo: "acme/api", TaskID: task, Pull: github.Pull{Number: number, Title: fmt.Sprintf("Pull %d", number), State: "closed",
			Merged: &at, Created: at, Updated: at, URL: "u"}}); err != nil {
			t.Fatal(err)
		}
	}
	// addRaw ends each two minutes after it is made.
	k.addRaw("00000001", store.Done, "", now.Add(-10*time.Minute), nil)
	k.addRaw("00000002", store.Done, "", now.Add(-2*time.Hour), nil)
	k.addRaw("00000003", store.Done, "", now.Add(-20*time.Hour), nil)
	k.addRaw("00000004", store.Done, "", now.Add(-30*time.Hour), nil)
	k.addRaw("00000005", store.Done, "", now.Add(-20*time.Minute), map[string]any{"report_only": 1})
	k.addRaw("00000006", store.Done, "", now.AddDate(0, 0, -9), map[string]any{"pr_number": 6, "pr_url": "https://github.com/acme/api/pull/6"})
	k.addRaw("00000007", store.Done, "", now.AddDate(0, 0, -9), map[string]any{"pr_number": 8, "pr_url": "https://github.com/acme/api/pull/8"})
	k.addRaw("00000009", store.Cancelled, "", now.Add(-10*time.Minute), nil)
	merged(6, "00000006", now.Add(-5*time.Minute))
	merged(8, "00000007", now.Add(-4*time.Minute))
	merged(9, "", now.Add(-3*time.Minute))
	if err := k.s.Store.SaveRelease(store.Release{Repo: "acme/api", Name: "v1", At: now, Pulls: []int{6}}); err != nil {
		t.Fatal(err)
	}
	v := k.board("")
	if got, want := endedOf(v.Ended), "Pull 9:merged, Do number 7:merged, Do number 6:production, Do number 1:done, Do number 5:report"; got != want {
		t.Errorf("today ended\n%s\nnot\n%s", got, want)
	}
	if v.EndedYesterday != 2 {
		t.Errorf("%d ended yesterday, not 2", v.EndedYesterday)
	}
	by := 0
	for _, n := range v.YesterdayBy {
		by += n
	}
	if of := v.Ended[1].Project; by != 2 || v.YesterdayBy[of] != 2 {
		t.Errorf("by project, %v ended yesterday, not 2 in %q", v.YesterdayBy, of)
	}
}

func TestTheBoardOfAProjectHasOnlyItsWork(t *testing.T) {
	k := setupLists(t)
	const other = "https://github.com/acme/web.git"
	if err := k.s.Config.Update(func(c *config.Config) error {
		c.Repos = append(c.Repos, config.Repo{Source: other, Project: "Web"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{listSource, other} {
		name := strings.TrimSuffix(filepath.Base(source), ".git")
		k.add(store.Task{Source: source, Text: "issue of " + name, State: store.Backlog})
		k.add(store.Task{Source: source, Text: "queued of " + name})
		k.add(store.Task{Source: source, Text: "asks of " + name, Start: store.Ask})
		failed := k.add(store.Task{Source: source, Text: "failed of " + name})
		if err := k.s.Store.Start(failed.ID); err != nil {
			t.Fatal(err)
		}
		if err := k.s.Store.Finish(failed.ID, store.Failed, nil, "it broke"); err != nil {
			t.Fatal(err)
		}
	}
	v := k.board("?project=Web")
	if len(v.Issues) != 1 || len(v.Working) != 1 || len(v.Waiting) != 1 || len(v.Ended) != 1 ||
		v.Issues[0].Title != "issue of web" || v.Working[0].Title != "queued of web" || v.Waiting[0].Title != "asks of web" || v.Ended[0].Title != "failed of web" || v.Ended[0].Project != "Web" {
		t.Errorf("the board of Web = %+v", v)
	}
	if v := k.board(""); len(v.Issues) != 2 || len(v.Working) != 2 || len(v.Waiting) != 2 || len(v.Ended) != 2 {
		t.Errorf("the whole board = %+v", v)
	}
	if code, body := k.do("GET", "/api/board?project=nope", ""); code != http.StatusBadRequest {
		t.Errorf("a project kamar has not = %d %s", code, body)
	}
}

func TestTheBoardDoesNotWaitForTheIssuesToBeRead(t *testing.T) {
	k := setupLists(t)
	stuck := make(chan struct{})
	k.issueSources(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-stuck:
		case <-r.Context().Done():
		}
	})
	linear := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-stuck:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(linear.Close)
	t.Cleanup(k.s.Settle)
	t.Cleanup(func() { close(stuck) })
	k.s.Sources["linear"] = LinearIssues{Config: k.s.Config, Key: func() (string, error) { return "lin", nil }, URL: linear.URL}
	k.client.Timeout = 5 * time.Second

	if v := k.board(""); v.GitHub.State != "reading" || v.Linear.State != "reading" || len(v.Issues) != 0 {
		t.Errorf("with nothing read yet: %+v", v)
	}
	long := time.Now().Add(-time.Hour)
	for key, issues := range map[string]string{
		"issues:github:" + listSource: `[{"number":3,"title":"Dark mode","state":"open"}]`,
		linearKey(k.s.Config.Get()):   `[{"identifier":"ENG-1","title":"Retry the webhook","team":"ENG"}]`,
	} {
		if err := k.s.Store.SetCached(key, store.Cached{Value: []byte(issues), At: long}); err != nil {
			t.Fatal(err)
		}
	}
	v := k.board("")
	got := strings.Split(titles(v.Issues, func(c boardIssue) string { return c.Title }), ", ")
	slices.Sort(got)
	if !slices.Equal(got, []string{"Dark mode", "Retry the webhook"}) || v.GitHub.State != "ok" || v.Linear.State != "ok" {
		t.Errorf("with both stuck it has %v, %+v, %+v", got, v.GitHub, v.Linear)
	}
}

// TestTheBoardSaysWhyTheIssuesCouldNotBeReadAndTriesOnlyOnceAMinute has the first read of both fail: turned down, and
// with no answer in time.
func TestTheBoardSaysWhyTheIssuesCouldNotBeReadAndTriesOnlyOnceAMinute(t *testing.T) {
	for name, answer := range map[string]http.HandlerFunc{
		"turned down": func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
		},
		"no answer": func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() },
	} {
		t.Run(name, func(t *testing.T) {
			k := setupLists(t)
			var asked atomic.Int32
			count := func(w http.ResponseWriter, r *http.Request) {
				asked.Add(1)
				_, _ = io.Copy(io.Discard, r.Body)
				answer(w, r)
			}
			k.issueSources(count)
			linear := httptest.NewServer(http.HandlerFunc(count))
			t.Cleanup(linear.Close)
			k.s.Sources["linear"] = LinearIssues{Config: k.s.Config, Key: func() (string, error) { return "lin", nil }, URL: linear.URL}
			ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
			defer cancel()
			k.s.ctx = ctx

			if v := k.board(""); v.GitHub.State != "reading" || v.Linear.State != "reading" {
				t.Fatalf("before either answers: %+v, %+v", v.GitHub, v.Linear)
			}
			k.s.Settle()
			before := asked.Load()
			events, stop := k.s.Hub.Subscribe()
			defer stop()
			for range 5 {
				if v := k.board(""); v.GitHub.State != "error" || v.GitHub.Problem == "" || v.Linear.State != "error" || v.Linear.Problem == "" {
					t.Fatalf("once both failed: %+v, %+v", v.GitHub, v.Linear)
				}
				k.s.Settle()
			}
			if n := asked.Load(); n != before {
				t.Errorf("five boards within the minute asked %d times more", n-before)
			}
			select {
			case e := <-events:
				t.Errorf("five boards within the minute told the apps of %+v", e)
			default:
			}
		})
	}
}

func TestTheAppsHearOfABoardThatMoves(t *testing.T) {
	k := setupLists(t)
	k.addRaw("00000001", store.Running, "", time.Now(), nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	t.Cleanup(func() { cancel(); <-done })
	next := k.openStream("/api/events")
	go func() { defer close(done); k.s.watch(ctx, 10*time.Millisecond) }()
	is := func(kind string) func(Event) bool { return func(e Event) bool { return e.Type == kind } }

	// The board may have moved between the app's first read of it and the first look at what moves.
	next(is("board"))
	k.add(store.Task{Text: "another"})
	next(is("changed"))
	if err := k.s.Store.LiveChanges("00000001", json.RawMessage(`{"files":[{"path":"a.go","additions":3}]}`)); err != nil {
		t.Fatal(err)
	}
	next(is("board"))
	if c := k.board("").Working[0]; c.Additions != 3 {
		t.Errorf("the board the apps heard of = %+v", c)
	}
}

func TestTheBoardMovesWithTheDayTheSettingsAndWhatRuns(t *testing.T) {
	k := setupLists(t)
	k.addRaw("00000001", store.Running, "", time.Now(), nil)
	now := time.Now()
	was := k.s.boardMoves(now)
	if again := k.s.boardMoves(now); again != was {
		t.Errorf("it moves on its own: %s and %s", was, again)
	}
	if k.s.boardMoves(now.AddDate(0, 0, 1)) == was {
		t.Error("another day is the same board")
	}
	for what, change := range map[string]func(*config.Config){
		"with the tasks starting alone":          func(c *config.Config) { c.Autostart.On = !c.Autostart.On },
		"with its repository in another project": func(c *config.Config) { c.Repos[0].Project += "x" },
	} {
		before := k.s.boardMoves(now)
		if err := k.s.Config.Update(func(c *config.Config) error { change(c); return nil }); err != nil {
			t.Fatal(err)
		}
		if k.s.boardMoves(now) == before {
			t.Errorf("%s it is the same board", what)
		}
	}
	was = k.s.boardMoves(now)
	runs := filepath.Join(k.s.Data, "runs", "00000001")
	if err := os.MkdirAll(runs, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runs, "review-1.jsonl"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if k.s.boardMoves(now) == was {
		t.Error("another phase is the same board")
	}
}

// TestTheBoardReadsNoWholeReport takes the whole reports away: the board is the same without them.
func TestTheBoardReadsNoWholeReport(t *testing.T) {
	k := setupLists(t)
	k.seedLists()
	now := time.Now()
	k.s.Now = func() time.Time { return now }
	_, want := k.do("GET", "/api/board", "")
	if _, err := k.s.Store.DB().Exec(`ALTER TABLE tasks RENAME COLUMN report TO gone`); err != nil {
		t.Fatal(err)
	}
	if code, got := k.do("GET", "/api/board", ""); code != http.StatusOK || got != want {
		t.Errorf("without the whole reports the board is %d\n%s\nand with them\n%s", code, got, want)
	}
}

// TestMeasureBoard says how long the board takes over 500 tasks with reports of 200 KB, 40 open pull requests and 360
// merged ones, 300 open issues and 6 tasks at work with 1 MB of changes and 2 MB of log each, and that it is under 100 ms. It runs only
// when asked with KAMAR_MEASURE_LISTS=1.
func TestMeasureBoard(t *testing.T) {
	if os.Getenv("KAMAR_MEASURE_LISTS") == "" {
		t.Skip("KAMAR_MEASURE_LISTS=1 measures the board")
	}
	k := setupLists(t)
	k.issueSources(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `[]`) })
	report, now := reportJSON(t, longReport(3, 10_500)), time.Now()
	var issues []github.Issue
	for i := range 300 {
		issues = append(issues, github.Issue{Number: 1300 + i, Title: fmt.Sprintf("Issue %d", i), Body: strings.Repeat("In detail. ", 200), State: "open", Updated: now})
	}
	raw, _ := json.Marshal(issues)
	if err := k.s.Store.SetCached("issues:github:"+listSource, store.Cached{Value: raw, At: now}); err != nil {
		t.Fatal(err)
	}
	brief, _ := json.Marshal(factory.Brief{SHA: "def456", Summary: strings.Repeat("It does. ", 1000), Risks: []factory.BriefRisk{{Level: "low", What: "x"}}})
	changes := json.RawMessage(`{"files":[{"path":"a.go","additions":30,"deletions":4,"patch":"` + strings.Repeat("x", 1<<20) + `"}]}`)
	result := `{"type":"user","message":{"content":[{"type":"tool_result","content":"` + strings.Repeat("x", 500<<10) + `"}]}}` + "\n"
	agentLog := []byte(strings.Repeat(result, 4) + `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Edit","input":{"file_path":"a.go"}}]}}` + "\n" + result)
	for i := range 500 {
		id, state, more := fmt.Sprintf("%08d", i+1), store.Done, map[string]any{"issue": fmt.Sprintf("acme/api#%d", 900+i)}
		switch {
		case i < 40:
			state = store.Backlog
		case i < 46:
			state = store.Running
		case i < 56:
			state = store.Queued
		case i < 66:
			state = store.Waiting
		case i < 100:
			state = store.NeedsHuman
		default:
			more["pr_number"], more["pr_url"] = i, fmt.Sprintf("https://github.com/acme/api/pull/%d", i)
		}
		at := now.Add(-time.Duration(500-i) * 10 * time.Minute)
		k.addRaw(id, state, report, at, more)
		if state == store.Running {
			if err := k.s.Store.LiveChanges(id, changes); err != nil {
				t.Fatal(err)
			}
			runs := filepath.Join(k.s.Data, "runs", id)
			if err := os.MkdirAll(runs, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(runs, "implement-1.jsonl"), agentLog, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if state != store.Done {
			continue
		}
		p := store.Pull{Repo: "acme/api", TaskID: id, Files: []github.File{{Path: "a.go", Additions: 3}},
			Pull: github.Pull{Number: i, Title: "Of " + id, State: "open", Created: at, Updated: at, HeadSHA: "def456"}}
		if i < 460 {
			p.Pull.State, p.Pull.Merged = "closed", &at
		}
		if err := k.s.Store.SavePull(p); err != nil {
			t.Fatal(err)
		}
		if err := k.s.Store.SetBrief("acme/api", i, "def456", brief); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 40 {
		if _, err := k.s.Store.AddIdea(store.Idea{Text: fmt.Sprintf("Idea %d. ", i) + strings.Repeat("In detail. ", 50), Origin: store.FromApp}); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 60 {
		o := store.OwnIssue{Title: fmt.Sprintf("Own %d", i), Text: strings.Repeat("In detail. ", 200), Project: "api", Source: listSource, Priority: i % 5}
		if i%3 == 0 {
			o.After = []string{"00000001"}
		}
		if _, err := k.s.Store.AddOwnIssue(o, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	v := k.board("")
	if d := v.Working[0].Doing; d == nil || d.Tool != "Edit" {
		t.Errorf("a running one does %+v", d)
	}
	t.Logf("500 tasks with reports of %d KB: %d ideas, %d issues, %d under way, %d waiting, %d ended, %d yesterday", len(report)>>10, len(v.Ideas), len(v.Issues), len(v.Working),
		len(v.Waiting), len(v.Ended), v.EndedYesterday)
	var took []time.Duration
	for range 30 {
		at := time.Now()
		k.list("/api/board")
		took = append(took, time.Since(at))
	}
	slices.Sort(took)
	t.Logf("GET /api/board, 30 times: median %.1f ms, slowest %.1f ms", took[15].Seconds()*1000, took[29].Seconds()*1000)
	if took[15] > 100*time.Millisecond {
		t.Errorf("the board takes %s, over 100 ms", took[15])
	}
}

// TestMeasureBoardOfThousands says how long the board takes over 5000 tasks and their 5000 pull requests, 400 of them of
// tasks that did not make it, most with a pull request opened by hand that merged long ago, and that it is under 100 ms. It
// runs only when asked with KAMAR_MEASURE_LISTS=1.
func TestMeasureBoardOfThousands(t *testing.T) {
	if os.Getenv("KAMAR_MEASURE_LISTS") == "" {
		t.Skip("KAMAR_MEASURE_LISTS=1 measures the board")
	}
	k := setupLists(t)
	k.issueSources(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `[]`) })
	if _, err := k.s.Store.DB().Exec(`PRAGMA synchronous = OFF`); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for i := range 5000 {
		id, at := fmt.Sprintf("%08d", i+1), now.Add(-time.Duration(5000-i)*time.Hour)
		p := store.Pull{Repo: "acme/api", TaskID: id, Files: []github.File{{Path: "a.go", Additions: 3}},
			Pull: github.Pull{Number: i + 1, Title: "Of " + id, State: "closed", Merged: &at, Created: at, Updated: at, HeadSHA: "def456", Body: strings.Repeat("In detail. ", 100)}}
		state, more := store.Done, map[string]any{"pr_number": i + 1, "pr_url": fmt.Sprintf("https://github.com/acme/api/pull/%d", i+1)}
		if i%25 < 2 {
			state, more = store.Failed, map[string]any{"error": "it broke"}
			if i%50 == 0 {
				p.Pull.Merged = nil
			}
		}
		k.addRaw(id, state, "", at.Add(-time.Hour), more)
		if err := k.s.Store.SavePull(p); err != nil {
			t.Fatal(err)
		}
	}
	v := k.board("")
	var took []time.Duration
	for range 30 {
		at := time.Now()
		k.list("/api/board")
		took = append(took, time.Since(at))
	}
	slices.Sort(took)
	t.Logf("5000 tasks and 5000 pull requests, %d ended: GET /api/board, 30 times: median %.1f ms, slowest %.1f ms", len(v.Ended), took[15].Seconds()*1000, took[29].Seconds()*1000)
	if took[15] > 100*time.Millisecond {
		t.Errorf("the board takes %s", took[15])
	}
}
