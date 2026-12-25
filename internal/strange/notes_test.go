package strange

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/wong/memory/check"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/store"
)

const apiSource = "https://github.com/acme/api.git"

const deployNote = "---\nname: deploy\ndescription: Deploys on tags\nkind: decision\nscope: project:api\n---\n\nTags.\n"

// reviewed is a task on acme/api, whose shelf is api, that learned these notes, which the reviewer of the notes judged
// as verdicts says.
func reviewed(t *testing.T, s *Strange, notes, verdicts string, off bool) store.Task {
	t.Helper()
	c := config.Config{Repos: []config.Repo{{Source: apiSource, Project: "acme"}}}
	if off {
		no := false
		c.ReviewNotes = &no
	}
	s.Config = config.Fixed(c)
	s.Store.PutBrain("remotes.yaml", []byte("acme/api:\n  project: api\n"), "", "pc", "push")
	s.Store.PutBrain("projects/api/deploy.md", []byte(deployNote), "", "pc", "push")
	task, _ := s.Store.Add(store.Task{Source: apiSource, Text: "Retry webhooks"})
	report := `{"Learned":[` + notes + `],"NoteVerdicts":[` + verdicts + `],"NoteReview":{"Subtype":"success"}}`
	s.Store.Finish(task.ID, store.Done, json.RawMessage(report), "")
	s.Learned(context.Background(), task.ID)
	return task
}

const (
	retryBudget = `{"name":"retry-budget","description":"Retries share one budget","kind":"pitfall","body":"No loops.","sources":["file:api/retry.go"]}`
	keepRetry   = `{"name":"retry-budget","keep":true,"why":"True in retry.go, said nowhere else."}`
	i18nTrap    = `{"name":"i18n-trap","description":"The i18n test reads every locale","kind":"pitfall","body":"Add the key to all.","sources":["file:api/i18n_test.go"]}`
	dropI18n    = `{"name":"i18n-trap","keep":false,"reason":"ya-en-docs","why":"CLAUDE.md says it."}`
	noMocks     = `{"name":"no-mocks","description":"The user wants no mocks","kind":"preference","body":"Real services.","everywhere":true}`
	deployAgain = `{"name":"deploy","description":"Deploys on tags and on main","kind":"decision","body":"Tags, and main too.","sources":["file:api/deploy.yml"]}`
	keepDeploy  = `{"name":"deploy","keep":true,"why":"main deploys too since the change."}`
)

func learnedOf(t *testing.T, s *Strange, task string) map[string]store.LearnedNote {
	t.Helper()
	notes, err := s.Store.LearnedOf(task)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]store.LearnedNote{}
	for _, n := range notes {
		out[n.Name] = n
	}
	return out
}

func TestANoteTheReviewerApprovesIsWrittenInTheBrainWithoutWaiting(t *testing.T) {
	s, _ := setup(t)
	task := reviewed(t, s, retryBudget, keepRetry, false)
	f, err := s.Store.BrainFile("projects/api/retry-budget.md")
	if err != nil {
		t.Fatalf("the approved note is not in the brain: %v", err)
	}
	if !strings.Contains(string(f.Content), "No loops.") || !strings.Contains(string(f.Content), "scope: project:api") {
		t.Errorf("the note written:\n%s", f.Content)
	}
	if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
		t.Errorf("a note kamar kept still waits for the user: %+v", ps)
	}
	got := learnedOf(t, s, task.ID)["retry-budget"]
	if got.Outcome != store.NoteKept || got.Path != "projects/api/retry-budget.md" || got.Why == "" || got.Proposal != "" {
		t.Errorf("what came of the note = %+v", got)
	}

	s.Learned(context.Background(), task.ID)
	if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
		t.Errorf("settling the task again proposed the note it kept as a change: %+v", ps)
	}
}

func TestANoteTheReviewerDropsIsNotWrittenAndKeepsItsReason(t *testing.T) {
	s, _ := setup(t)
	task := reviewed(t, s, i18nTrap, dropI18n, false)
	if _, err := s.Store.BrainFile("projects/api/i18n-trap.md"); err == nil {
		t.Error("the dropped note is in the brain")
	}
	if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
		t.Errorf("the dropped note waits for the user: %+v", ps)
	}
	got := learnedOf(t, s, task.ID)["i18n-trap"]
	if got.Outcome != store.NoteDropped || got.Reason != "ya-en-docs" || got.Why != "CLAUDE.md says it." {
		t.Errorf("what came of the note = %+v", got)
	}
}

func TestPreferencesAndChangesToANoteStillWaitForTheUser(t *testing.T) {
	s, _ := setup(t)
	ctx := context.Background()
	task := reviewed(t, s, noMocks+","+deployAgain+","+retryBudget, keepDeploy+","+keepRetry, false)
	if _, err := s.Store.BrainFile("projects/api/retry-budget.md"); err != nil {
		t.Errorf("the new note of the project was not kept: %v", err)
	}
	if f, _ := s.Store.BrainFile("projects/api/deploy.md"); string(f.Content) != deployNote {
		t.Errorf("the note that existed changed without the user:\n%s", f.Content)
	}
	if _, err := s.Store.BrainFile("me/no-mocks.md"); err == nil {
		t.Error("the user's preference was written without them")
	}
	ps, _ := s.Store.PendingOf(task.ID)
	if len(ps) != 1 || len(ps[0].Items) != 2 {
		t.Fatalf("what waits for the user: %+v", ps)
	}
	pref, change := ps[0].Items[0], ps[0].Items[1]
	if pref.Shelf != "me" || !strings.Contains(pref.Note, "scope: global") {
		t.Errorf("the preference: %+v", pref)
	}
	if change.Path != "projects/api/deploy.md" || change.Sha == "" || !strings.Contains(change.Note, "Tags, and main too.") {
		t.Errorf("the change to the note: %+v", change)
	}
	got := learnedOf(t, s, task.ID)
	if n := got["no-mocks"]; n.Outcome != store.NoteWaiting || n.Reason != store.WaitsPreference || n.Proposal != ps[0].ID {
		t.Errorf("the preference = %+v", n)
	}
	if n := got["deploy"]; n.Outcome != store.NoteWaiting || n.Reason != store.WaitsChange || n.Path != "projects/api/deploy.md" {
		t.Errorf("the change = %+v", n)
	}
	if _, err := s.Decide(ctx, ps[0].ID, []int{2}, false); err != nil {
		t.Fatal(err)
	}
	if f, _ := s.Store.BrainFile("projects/api/deploy.md"); !strings.Contains(string(f.Content), "Tags, and main too.") {
		t.Errorf("the change the user approved was not written:\n%s", f.Content)
	}
}

func TestWithTheSettingOffEveryNoteWaitsForTheUser(t *testing.T) {
	s, _ := setup(t)
	task := reviewed(t, s, retryBudget+","+i18nTrap+","+noMocks+","+deployAgain, keepRetry+","+dropI18n+","+keepDeploy, true)
	for _, p := range []string{"projects/api/retry-budget.md", "projects/api/i18n-trap.md", "me/no-mocks.md"} {
		if _, err := s.Store.BrainFile(p); err == nil {
			t.Errorf("%s was written without the user", p)
		}
	}
	ps, _ := s.Store.PendingOf(task.ID)
	if len(ps) != 1 {
		t.Fatalf("what waits for the user: %+v", ps)
	}
	var names []string
	for _, it := range ps[0].Items {
		name, _ := NoteHead(it)
		names = append(names, name)
		if it.Path != "" {
			t.Errorf("with the setting off, a note proposes a change to one the brain has, as it did not before: %+v", it)
		}
	}
	if strings.Join(names, ",") != "retry-budget,i18n-trap,no-mocks" {
		t.Errorf("the notes that wait = %v, want every new one, as before the reviewer", names)
	}
	got := learnedOf(t, s, task.ID)
	if len(got) != 4 {
		t.Errorf("what came of the notes was not kept for the task's page: %+v", got)
	}
	if n := got["deploy"]; n.Outcome != store.NoteDropped || n.Reason != "ya-en-cerebro" || n.Path != "projects/api/deploy.md" {
		t.Errorf("the note whose name the brain has = %+v", n)
	}
	delete(got, "deploy")
	for name, n := range got {
		if n.Outcome != store.NoteWaiting || n.Proposal != ps[0].ID {
			t.Errorf("%s = %+v, want waiting on %s", name, n, ps[0].ID)
		}
	}
}

func TestANoteNobodyJudgedWaitsForTheUser(t *testing.T) {
	s, _ := setup(t)
	task := reviewed(t, s, retryBudget, "", false)
	if _, err := s.Store.BrainFile("projects/api/retry-budget.md"); err == nil {
		t.Error("a note the reviewer did not judge was written")
	}
	if ps, _ := s.Store.PendingOf(task.ID); len(ps) != 1 {
		t.Errorf("what waits: %+v", ps)
	}
	if n := learnedOf(t, s, task.ID)["retry-budget"]; n.Reason != store.WaitsUnreviewed {
		t.Errorf("the note = %+v", n)
	}
}

func TestTheBrainANoteIsJudgedAgainst(t *testing.T) {
	s, _ := setup(t)
	reviewed(t, s, noMocks+","+i18nTrap, "", false)
	s.Store.PutBrain("projects/web/other.md", []byte(strings.ReplaceAll(deployNote, "api", "web")), "", "pc", "push")
	s.Store.PutBrain("me/prefs.md", []byte("---\nname: prefs\ndescription: p\nkind: preference\nscope: global\n---\n\nP.\n"), "", "pc", "push")
	task, _ := s.Store.Add(store.Task{Source: apiSource, Text: "Next"})
	brain := s.BrainFor(context.Background(), task)
	if brain["projects/api/deploy.md"] != deployNote || !strings.Contains(brain["waiting/i18n-trap.md"], "Add the key to all.") {
		t.Errorf("the brain lacks the shelf's notes or the one that waits: %v", keys(brain))
	}
	for _, p := range []string{"projects/web/other.md", "me/prefs.md", "waiting/no-mocks.md", "remotes.yaml"} {
		if _, ok := brain[p]; ok {
			t.Errorf("the brain has %s, which is not the project's", p)
		}
	}
	if shelves := s.ShelvesFor(context.Background(), task); !slices.Equal(shelves, []string{"api"}) {
		t.Errorf("the shelves of the task's repository = %v", shelves)
	}
	no := false
	s.Config = config.Fixed(config.Config{ReviewNotes: &no})
	if brain := s.BrainFor(context.Background(), task); brain["projects/api/deploy.md"] != deployNote {
		t.Errorf("with no reviewer, the task has no brain to weigh what it learns against: %v", keys(brain))
	}
	s.Config = config.Fixed(config.Config{Learn: &no})
	if brain := s.BrainFor(context.Background(), task); brain != nil {
		t.Errorf("with learning off, the brain still went to the task: %v", keys(brain))
	}
	task.Plan = true
	if brain := s.BrainFor(context.Background(), task); brain["projects/api/deploy.md"] != deployNote {
		t.Errorf("with learning off, the planner of a task from an issue has no brain of its shelf: %v", keys(brain))
	}
}

func TestACheckMarksTheNotesKamarKeptOutOfDate(t *testing.T) {
	s, _ := setup(t)
	task := reviewed(t, s, retryBudget, keepRetry, false)
	s.markStale(nil, s.clock())
	if n := learnedOf(t, s, task.ID)["retry-budget"]; !n.Stale.IsZero() {
		t.Fatalf("marked stale with nothing found: %+v", n)
	}
	s.markStale(staleFinding("projects/api/retry-budget.md"), s.clock())
	if n := learnedOf(t, s, task.ID)["retry-budget"]; n.Stale.IsZero() {
		t.Errorf("a note kamar kept and a check found out of date is not marked: %+v", n)
	}
}

func keys(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func staleFinding(note string) []check.Finding {
	return []check.Finding{{Note: note, Severity: check.Stale, Ref: "file:api/retry.go", Message: "does not exist"},
		{Note: "projects/api/deploy.md", Severity: check.Review, Ref: "x", Message: "y"}}
}

func TestWhatTheUserDecidesOfTheNotesThatWaitedIsKept(t *testing.T) {
	s, _ := setup(t)
	task := reviewed(t, s, noMocks+","+deployAgain, keepDeploy, false)
	ps, _ := s.Store.PendingOf(task.ID)
	if len(ps) != 1 || len(ps[0].Items) != 2 {
		t.Fatalf("what waits: %+v", ps)
	}
	if _, err := s.Decide(context.Background(), ps[0].ID, []int{1}, false); err != nil {
		t.Fatal(err)
	}
	got := learnedOf(t, s, task.ID)
	if n := got["no-mocks"]; n.Outcome != store.NoteAccepted || n.Path != "me/no-mocks.md" {
		t.Errorf("the preference the user approved = %+v", n)
	}
	if n := got["deploy"]; n.Outcome != store.NoteRejected {
		t.Errorf("the change the user left out = %+v", n)
	}
}

func TestAnUpdateOfAnotherNoteTheUserApprovedWaitsNoMore(t *testing.T) {
	s, _ := setup(t)
	task := reviewed(t, s, almost, "", false)
	ps, _ := s.Store.PendingOf(task.ID)
	if len(ps) != 1 || len(ps[0].Items) != 1 {
		t.Fatalf("what waits: %+v", ps)
	}
	if _, err := s.Decide(context.Background(), ps[0].ID, []int{1}, false); err != nil {
		t.Fatal(err)
	}
	for name, n := range learnedOf(t, s, task.ID) {
		if n.Outcome != store.NoteAccepted || n.Path != ps[0].Items[0].Path {
			t.Errorf("%s, which updates %s, = %+v", name, ps[0].Items[0].Path, n)
		}
	}
}

func TestANoteThatWaitedAndKamarKeptLaterLeavesTheProposal(t *testing.T) {
	s, _ := setup(t)
	ctx := context.Background()
	task := reviewed(t, s, retryBudget, "", false)
	if ps, _ := s.Store.PendingOf(task.ID); len(ps) != 1 {
		t.Fatalf("a note nobody judged does not wait: %+v", ps)
	}
	s.Store.Finish(task.ID, store.Done, json.RawMessage(`{"Learned":[`+retryBudget+`],"NoteVerdicts":[`+keepRetry+`]}`), "")
	s.Learned(ctx, task.ID)
	if _, err := s.Store.BrainFile("projects/api/retry-budget.md"); err != nil {
		t.Fatalf("the note the reviewer approved the second time was not kept: %v", err)
	}
	if ps, _ := s.Store.PendingOf(task.ID); len(ps) != 0 {
		t.Errorf("the proposal still waits with a note the brain has: %+v", ps)
	}

	other := reviewed(t, s, retryBudget2+","+i18nTrap, "", false)
	s.Store.Finish(other.ID, store.Done, json.RawMessage(`{"Learned":[`+retryBudget2+`],"NoteVerdicts":[`+keepRetry2+`]}`), "")
	s.Learned(ctx, other.ID)
	ps, _ := s.Store.PendingOf(other.ID)
	if len(ps) != 1 || len(ps[0].Items) != 1 || !strings.Contains(ps[0].Items[0].Note, "i18n-trap") {
		t.Errorf("what still waits should be only the note the brain lacks: %+v", ps)
	}
}

func TestAChangeTheReviewerTurnedDownIsNotProposedAgain(t *testing.T) {
	s, state := librarianFixture(t, config.Config{})
	ctx := context.Background()
	task := reviewed(t, s, deployAgain, keepDeploy, false)
	if n := learnedOf(t, s, task.ID)["deploy"]; n.Outcome != store.NoteWaiting || n.Path != "projects/api/deploy.md" {
		t.Fatalf("the change = %+v", n)
	}
	// The same reason and the same path as a note nobody judged.
	say(t, state, "review", map[string]any{"verdicts": []map[string]any{{"n": 1, "keep": false, "reason": "ya-en-cerebro", "why": "deploy says it"}}})
	if n, err := s.ReviewWaiting(ctx, reviewBatch); n != 1 || err != nil {
		t.Fatalf("ReviewWaiting = %d, %v", n, err)
	}
	s.Learned(ctx, task.ID)
	if n := learnedOf(t, s, task.ID)["deploy"]; n.Outcome != store.NoteDropped || n.Reason != "ya-en-cerebro" || n.Why != "deploy says it" || n.Path != "projects/api/deploy.md" {
		t.Errorf("the change, once the task goes on = %+v", n)
	}
	if ps, _ := s.Store.PendingOf(task.ID); len(ps) != 0 {
		t.Errorf("the change turned down waits again: %+v", ps)
	}
	if f, _ := s.Store.BrainFile("projects/api/deploy.md"); string(f.Content) != deployNote {
		t.Errorf("the note changed:\n%s", f.Content)
	}
}

func TestANoteNobodyJudgedWithTheNameOfOneOfTheBrainIsSaidNotKept(t *testing.T) {
	s, _ := setup(t)
	ctx := context.Background()
	for _, off := range []bool{true, false} {
		task := reviewed(t, s, deployAgain+","+i18nTrap, "", off)
		if n := learnedOf(t, s, task.ID)["deploy"]; n.Outcome != store.NoteDropped || n.Reason != "ya-en-cerebro" || n.Path != "projects/api/deploy.md" || n.Why == "" {
			t.Errorf("with the review off %v, the note whose name is taken = %+v", off, n)
		}
		if ps, _ := s.Store.PendingOf(task.ID); len(ps) != 1 || len(ps[0].Items) != 1 || !strings.Contains(ps[0].Items[0].Note, "i18n-trap") {
			t.Errorf("with the review off %v, what waits: %+v", off, ps)
		}
	}
	if f, _ := s.Store.BrainFile("projects/api/deploy.md"); string(f.Content) != deployNote {
		t.Errorf("the note of the brain changed:\n%s", f.Content)
	}

	// Judged when the task goes on, it waits as a change to the one the brain has, and what the user says of it stays.
	task := reviewed(t, s, deployAgain, "", false)
	s.Store.Finish(task.ID, store.Done, json.RawMessage(`{"Learned":[`+deployAgain+`],"NoteVerdicts":[`+keepDeploy+`]}`), "")
	s.Learned(ctx, task.ID)
	if n := learnedOf(t, s, task.ID)["deploy"]; n.Outcome != store.NoteWaiting || n.Reason != store.WaitsChange {
		t.Fatalf("the note, judged later = %+v", n)
	}
	s.Store.Finish(task.ID, store.Done, json.RawMessage(`{"Learned":[`+deployAgain+`]}`), "")
	s.Learned(ctx, task.ID)
	if n := learnedOf(t, s, task.ID)["deploy"]; n.Outcome != store.NoteWaiting {
		t.Errorf("the change that waits, once the task goes on = %+v", n)
	}
	ps, _ := s.Store.PendingOf(task.ID)
	if len(ps) != 1 {
		t.Fatalf("what waits: %+v", ps)
	}
	if _, err := s.Decide(ctx, ps[0].ID, []int{1}, false); err != nil {
		t.Fatal(err)
	}
	s.Learned(ctx, task.ID)
	if n := learnedOf(t, s, task.ID)["deploy"]; n.Outcome != store.NoteAccepted {
		t.Errorf("the change the user approved, once the task goes on = %+v", n)
	}
}

const (
	retryBudget2 = `{"name":"retry-cap","description":"Retries stop at five","kind":"pitfall","body":"Five."}`
	keepRetry2   = `{"name":"retry-cap","keep":true,"why":"true"}`
)

// keptByReviewer says that the latest version of the note at p is one the reviewer of the notes wrote, which the brain's
// history undoes back to was.
func keptByReviewer(t *testing.T, s *Strange, p, was string) {
	t.Helper()
	seq, err := s.Store.BrainLatest(p)
	if err != nil {
		t.Fatal(err)
	}
	v, _ := s.Store.BrainVersion(seq)
	if v.Machine != "reviewer" || !strings.HasPrefix(v.Op, OpReviewed+":") {
		t.Errorf("%s was written by %s in %s, not by the reviewer", p, v.Machine, v.Op)
	}
	if _, err := (memory.Brain{Store: s.Store}).Undo(seq, "PC"); err != nil {
		t.Fatalf("undoing the change from the history: %v", err)
	}
	if f, _ := s.Store.BrainFile(p); string(f.Content) != was {
		t.Errorf("undone, %s reads:\n%s", p, f.Content)
	}
}

const (
	// updated is what learning decided: an update of the note of the brain on the subject.
	updated = `{"name":"deploy","description":"Deploys on tags and on main","kind":"decision","body":"Tags, and main too.",` +
		`"sources":["file:api/deploy.yml"],"action":"update","target":"projects/api/deploy.md","why":"the brain has it; main is new"}`
	// almost is what learning did not weigh, but the brain finds on the subject of a note it has.
	almost = `{"name":"tag-deploys","description":"Deploys run on tags","kind":"decision","body":"Tags deploy, and nothing else.","sources":["file:api/deploy.yml"]}`
)

func TestAChangeToANoteTheReviewerApprovesIsKeptAndTheHistoryUndoesIt(t *testing.T) {
	s, _ := setup(t)
	task := reviewed(t, s, updated, `{"name":"deploy","keep":true,"why":"main deploys too."}`, false)
	if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
		t.Errorf("a change the reviewer approved waits for the user: %+v", ps)
	}
	if f, _ := s.Store.BrainFile("projects/api/deploy.md"); !strings.Contains(string(f.Content), "Tags, and main too.") {
		t.Errorf("the change was not written:\n%s", f.Content)
	}
	if got := learnedOf(t, s, task.ID)["deploy"]; got.Outcome != store.NoteKept || got.Path != "projects/api/deploy.md" || got.Why != "main deploys too." {
		t.Errorf("what came of the update = %+v", got)
	}
	keptByReviewer(t, s, "projects/api/deploy.md", deployNote)

	s2, _ := setup(t)
	task = reviewed(t, s2, almost, `{"name":"tag-deploys","keep":true,"why":"True."}`, false)
	if _, err := s2.Store.BrainFile("projects/api/tag-deploys.md"); err == nil {
		t.Error("a lesson almost like a note went in as a new note")
	}
	if f, _ := s2.Store.BrainFile("projects/api/deploy.md"); !strings.Contains(string(f.Content), "Tags.\n\nTags deploy, and nothing else.") ||
		!strings.Contains(string(f.Content), "file:api/deploy.yml") {
		t.Errorf("the lesson was not kept as what it adds to the note on its subject:\n%s", f.Content)
	}
	if ps, _ := s2.Store.Proposals("", true, 10); len(ps) != 0 {
		t.Errorf("what it adds waits for the user: %+v", ps)
	}
	if got := learnedOf(t, s2, task.ID)["tag-deploys"]; got.Outcome != store.NoteKept || got.Path != "projects/api/deploy.md" {
		t.Errorf("what came of the lesson = %+v", got)
	}
	keptByReviewer(t, s2, "projects/api/deploy.md", deployNote)
}

func TestAChangeToANoteNobodyJudgedWaitsAsAChangeToIt(t *testing.T) {
	s, _ := setup(t)
	task := reviewed(t, s, updated, "", false)
	ps, _ := s.Store.PendingOf(task.ID)
	if len(ps) != 1 || len(ps[0].Items) != 1 {
		t.Fatalf("what waits for the user: %+v", ps)
	}
	f, _ := s.Store.BrainFile("projects/api/deploy.md")
	if it := ps[0].Items[0]; it.Path != "projects/api/deploy.md" || it.Sha != f.Sha || !strings.Contains(it.Note, "Tags, and main too.") {
		t.Errorf("the update: %+v", it)
	}
	if got := learnedOf(t, s, task.ID)["deploy"]; got.Outcome != store.NoteWaiting || got.Reason != store.WaitsChange || got.Path != "projects/api/deploy.md" {
		t.Errorf("what came of the update = %+v", got)
	}

	s2, _ := setup(t)
	task = reviewed(t, s2, almost, `{"name":"tag-deploys","keep":true,"why":"True."}`, true)
	if _, err := s2.Store.BrainFile("projects/api/tag-deploys.md"); err == nil {
		t.Error("a lesson almost like a note went in as a new note")
	}
	ps, _ = s2.Store.PendingOf(task.ID)
	if len(ps) != 1 || len(ps[0].Items) != 1 {
		t.Fatalf("with the setting off, what waits for the user: %+v", ps)
	}
	if it := ps[0].Items[0]; it.Path != "projects/api/deploy.md" || !strings.Contains(it.Note, "Tags.\n\nTags deploy, and nothing else.") {
		t.Errorf("the lesson is not a change to the note on its subject: %+v\n%s", it, it.Note)
	}
	if got := learnedOf(t, s2, task.ID)["tag-deploys"]; got.Reason != store.WaitsChange || got.Path != "projects/api/deploy.md" {
		t.Errorf("what came of the lesson = %+v", got)
	}
}

func TestAnApprovedChangeTheBrainDoesNotTakeIsNotKeptAndSaysWhy(t *testing.T) {
	s, _ := setup(t)
	task := reviewed(t, s, updated, "", false)
	ps, _ := s.Store.PendingOf(task.ID)
	if len(ps) != 1 || len(ps[0].Items) != 1 {
		t.Fatalf("what waits for the user: %+v", ps)
	}
	f, _ := s.Store.BrainFile("projects/api/deploy.md")
	s.Store.PutBrain(f.Path, []byte(strings.Replace(string(f.Content), "Tags.", "Tags, by hand.", 1)), f.Sha, "pc", "push")
	if _, err := s.Decide(context.Background(), ps[0].ID, []int{1}, false); err != nil {
		t.Fatal(err)
	}
	n := learnedOf(t, s, task.ID)["deploy"]
	if n.Outcome != store.NoteDropped || n.Reason != store.FailsChecks || n.Why != "the note changed since this was proposed" {
		t.Errorf("the change the user approved and the brain did not take = %+v", n)
	}
	// It is not lost: when the task ends again it waits once more, over the note as it is now.
	s.Learned(context.Background(), task.ID)
	f, _ = s.Store.BrainFile("projects/api/deploy.md")
	if ps, _ := s.Store.PendingOf(task.ID); len(ps) != 1 || len(ps[0].Items) != 1 || ps[0].Items[0].Path != f.Path || ps[0].Items[0].Sha != f.Sha {
		t.Errorf("what waits once the task ends again: %+v", ps)
	}
	if n := learnedOf(t, s, task.ID)["deploy"]; n.Outcome != store.NoteWaiting || n.Unjudged {
		t.Errorf("the change, once the task ends again = %+v", n)
	}
}

func TestAProposalNoTaskLearnedTakesThePlaceOfWhatOneDid(t *testing.T) {
	fixed := strings.Replace(deployNote, "Tags.", "Tags, from main.", 1)
	for name, c := range map[string]struct {
		item    store.Item
		keep    []int
		outcome string
	}{
		"an approved fix":         {store.Item{Note: fixed, Task: "Tags, from main"}, []int{1}, "rewrote the note projects/api/deploy.md"},
		"a fix turned down":       {store.Item{Note: fixed, Task: "Tags, from main"}, nil, ""},
		"an archive turned down":  {store.Item{Archive: true, Task: "Nobody needs it"}, nil, ""},
		"an archive not done":     {store.Item{Archive: true, Task: "Nobody needs it", Sha: "of-before"}, []int{1}, "not written: "},
		"an archive of the note":  {store.Item{Archive: true, Task: "Nobody needs it"}, []int{1}, "archived the note projects/api/deploy.md"},
		"one that still waits":    {store.Item{Note: fixed, Task: "Tags, from main"}, []int{-1}, ""},
		"another work's, archive": {store.Item{Archive: true, Task: "deploy: merged"}, nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := setup(t)
			task := reviewed(t, s, updated, "", false)
			if ps, _ := s.Store.PendingOf(task.ID); len(ps) != 1 || len(ps[0].Items) != 1 {
				t.Fatalf("what waits for the user: %+v", ps)
			}
			f, _ := s.Store.BrainFile("projects/api/deploy.md")
			it := c.item
			it.Kind, it.Path, it.Sha = store.ItemNote, f.Path, cmp.Or(it.Sha, f.Sha)
			if it.Note == "" {
				it.Note = string(f.Content)
			}
			by := store.Proposal{Why: "Kamar checked a note", Items: []store.Item{it}}
			if name == "another work's, archive" {
				by.Task = "0ther"
			}
			p, err := s.propose(by)
			if err != nil {
				t.Fatal(err)
			}
			if ps, _ := s.Store.PendingOf(task.ID); len(ps) != 0 {
				t.Fatalf("the change of the task still waits: %+v", ps)
			}
			if !slices.Contains(c.keep, -1) {
				if p, err = s.Decide(context.Background(), p.ID, c.keep, false); err != nil || !strings.HasPrefix(p.Items[0].Outcome, c.outcome) {
					t.Fatalf("decided = %+v, %v", p, err)
				}
			}
			n, err := ProposedNote(s.Store, task.ID, learnedOf(t, s, task.ID)["deploy"], nil)
			if err != nil || n == nil || n.Outcome != store.NoteDropped || n.Reason != store.Replaced || n.Why == "" || n.Path != "" {
				t.Errorf("what came of the change = %+v, %v", n, err)
			}
		})
	}
}

func TestAChangeProposedAgainSaysNothingOfTheTimeBefore(t *testing.T) {
	const queue = `{"name":"queue","description":"The queue holds two hundred","kind":"pitfall","body":"Two hundred.",` +
		`"sources":["file:api/queue.go"],"action":"update","target":"projects/api/queue.md","why":"it is two hundred now"}`
	edit := func(s *Strange, p, from, to string) {
		f, _ := s.Store.BrainFile(p)
		s.Store.PutBrain(p, []byte(strings.Replace(string(f.Content), from, to, 1)), f.Sha, "pc", "push")
	}
	for name, before := range map[string]func(*testing.T, *Strange, store.Proposal){
		"approved and not written": func(t *testing.T, s *Strange, p store.Proposal) {
			edit(s, "projects/api/deploy.md", "Tags.", "Tags, by hand.")
			edit(s, "projects/api/queue.md", "A hundred.", "A hundred, by hand.")
			p, err := s.Decide(context.Background(), p.ID, []int{1, 2}, false)
			if err != nil || !strings.HasPrefix(p.Items[0].Outcome, "not written") || !strings.HasPrefix(p.Items[1].Outcome, "not written") {
				t.Fatalf("decided = %+v, %v", p, err)
			}
		},
		"a fix took their place": func(t *testing.T, s *Strange, p store.Proposal) {
			by := store.Proposal{Why: "Kamar checked two notes"}
			for _, it := range p.Items {
				f, _ := s.Store.BrainFile(it.Path)
				by.Items = append(by.Items, store.Item{Kind: store.ItemNote, Path: f.Path, Sha: f.Sha, Note: string(f.Content), Task: "It holds"})
			}
			if _, err := s.propose(by); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := setup(t)
			ctx := context.Background()
			s.Store.PutBrain("projects/api/queue.md", []byte("---\nname: queue\ndescription: The queue holds a hundred\nkind: pitfall\nscope: project:api\n---\n\nA hundred.\n"), "", "pc", "push")
			task := reviewed(t, s, updated+","+queue, "", false)
			ps, _ := s.Store.PendingOf(task.ID)
			if len(ps) != 1 || len(ps[0].Items) != 2 {
				t.Fatalf("what waits for the user: %+v", ps)
			}
			before(t, s, ps[0])
			s.Learned(ctx, task.ID)
			if ps, _ = s.Store.PendingOf(task.ID); len(ps) != 1 || len(ps[0].Items) != 2 {
				t.Fatalf("what waits once the task ends again: %+v", ps)
			}
			// Another task takes one of the two, which leaves no trace on the proposal of this one.
			other := reviewed(t, s, updated, "", false)
			if ps, _ = s.Store.PendingOf(task.ID); len(ps) != 1 || len(ps[0].Items) != 1 {
				t.Fatalf("what the other task left: %+v", ps)
			}
			took, _ := s.Store.PendingOf(other.ID)
			if len(took) != 1 {
				t.Fatalf("what the other task proposed: %+v", took)
			}
			says := func(name, outcome, proposal string) {
				t.Helper()
				n, err := ProposedNote(s.Store, task.ID, learnedOf(t, s, task.ID)[name], nil)
				if err != nil || n == nil || n.Outcome != outcome || n.Reason != "" || n.Proposal != proposal {
					t.Errorf("what came of %s = %+v, %v; want it %s", name, n, err, outcome)
				}
			}
			says("deploy", store.NoteWaiting, took[0].ID)
			says("queue", store.NoteWaiting, ps[0].ID)
			if _, err := s.Decide(ctx, took[0].ID, []int{1}, false); err != nil {
				t.Fatal(err)
			}
			says("deploy", store.NoteAccepted, "")
			says("queue", store.NoteWaiting, ps[0].ID)
		})
	}
}

func TestANoteKamarWouldKeepOnItsOwnPassesTheChecksOfTheBrain(t *testing.T) {
	for _, c := range []struct{ why, lesson, says string }{
		{"no sources", `{"name":"retry-budget","description":"Retries share one budget","kind":"pitfall","body":"No loops."}`, "A pitfall needs `sources`"},
		{"a misspelled tag", `{"name":"retry-budget","description":"Retries share one budget","kind":"pitfall","body":"No loops.",` +
			`"sources":["file:api/retry.go"],"tags":["deploys"]}`, `"deploys" is a spelling of "deploy"`},
		{"a link to no note", `{"name":"retry-budget","description":"Retries share one budget","kind":"pitfall","body":"See [[retries]].",` +
			`"sources":["file:api/retry.go"]}`, "[[retries]] reaches no note"},
	} {
		t.Run(c.why, func(t *testing.T) {
			s, _ := setup(t)
			s.Store.PutBrain("projects/api/tagged.md", []byte("---\nname: tagged\ndescription: Something tagged\nkind: preference\ntags: [deploy]\n---\n\nX.\n"), "", "pc", "push")
			task := reviewed(t, s, c.lesson, keepRetry, false)
			if _, err := s.Store.BrainFile("projects/api/retry-budget.md"); err == nil {
				t.Error("the note went into the brain")
			}
			if ps, _ := s.Store.PendingOf(task.ID); len(ps) != 0 {
				t.Errorf("the note waits for the user, who could not keep it either: %+v", ps)
			}
			if got := learnedOf(t, s, task.ID)["retry-budget"]; got.Outcome != store.NoteDropped || got.Reason != store.FailsChecks || !strings.Contains(got.Why, c.says) {
				t.Errorf("what came of the note = %+v", got)
			}
		})
	}
}

func TestStateIsDropped(t *testing.T) {
	s, _ := setup(t)
	state := `{"name":"billing-move","description":"The move to the new billing is under way","kind":"preference","body":"Half the plans are moved; the rest is not deployed yet."}`
	dated := `{"name":"cutover","description":"Cutover of the payments","kind":"preference","body":"Planned for 2027-01-15, then the old one goes."}`
	judged := `{"name":"queue-rewrite","description":"The queue rewrite","kind":"pitfall","body":"The new queue lands next.","sources":["file:api/queue.go"]}`
	brainHas := `{"name":"deploy-tags","description":"Deploys on tags","kind":"decision","body":"Tags.","sources":["file:api/deploy.yml"],` +
		`"action":"none","target":"projects/api/deploy.md","why":"deploy says it"}`
	task := reviewed(t, s, strings.Join([]string{state, dated, judged, brainHas}, ","),
		`{"name":"queue-rewrite","keep":false,"reason":"estado","why":"how the rewrite stands"}`, false)
	got := learnedOf(t, s, task.ID)
	for _, name := range []string{"billing-move", "cutover", "queue-rewrite"} {
		if n := got[name]; n.Outcome != store.NoteDropped || n.Reason != "estado" {
			t.Errorf("%s: %+v", name, n)
		}
	}
	if n := got["deploy-tags"]; n.Outcome != store.NoteDropped || n.Reason != "ya-en-cerebro" || n.Path != "projects/api/deploy.md" {
		t.Errorf("a lesson the brain has: %+v", n)
	}
	if ps, _ := s.Store.PendingOf(task.ID); len(ps) != 0 {
		t.Errorf("state waits for the user: %+v", ps)
	}
	files, _ := s.Store.BrainFiles()
	for _, f := range files {
		if strings.Contains(f.Path, "billing-move") || strings.Contains(f.Path, "cutover") || strings.Contains(f.Path, "queue-rewrite") {
			t.Errorf("state went into the brain: %s", f.Path)
		}
	}
}

func TestAPreferenceLikeOneTheUserHasWaitsAsAChangeToIt(t *testing.T) {
	s, _ := setup(t)
	s.Store.PutBrain("me/no-mocks.md", []byte("---\nname: no-mocks\ndescription: The user wants no mocks\nkind: preference\nscope: global\n---\n\nReal services.\n"), "", "pc", "push")
	update := `{"name":"no-mocks","description":"The user wants no mocks, in any project","kind":"preference","body":"Real services, sandboxes at most.",` +
		`"everywhere":true,"action":"update","target":"me/no-mocks.md","why":"the same preference, wider"}`
	task := reviewed(t, s, update, "", false)
	ps, _ := s.Store.PendingOf(task.ID)
	if len(ps) != 1 || len(ps[0].Items) != 1 || ps[0].Items[0].Path != "me/no-mocks.md" || !strings.Contains(ps[0].Items[0].Note, "scope: global") ||
		!strings.Contains(ps[0].Items[0].Note, "sandboxes at most") {
		t.Fatalf("what waits for the user: %+v", ps)
	}
	if got := learnedOf(t, s, task.ID)["no-mocks"]; got.Reason != store.WaitsChange || got.Path != "me/no-mocks.md" {
		t.Errorf("what came of the preference = %+v", got)
	}
}

func TestThePlanOfATaskFromAnIssueGetsNoneOfTheUsersOwnNotes(t *testing.T) {
	s, _ := setup(t)
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: apiSource, Project: "acme"}}})
	s.Store.PutBrain("remotes.yaml", []byte("acme/api:\n  project: api\n"), "", "pc", "push")
	s.Store.PutBrain("projects/api/deploy.md", []byte(deployNote), "", "pc", "push")
	s.Store.PutBrain("me/prefs.md", []byte("---\nname: prefs\ndescription: p\nkind: preference\nscope: global\n---\n\nP.\n"), "", "pc", "push")
	task, _ := s.Store.Add(store.Task{Source: apiSource, Text: "From an issue", Plan: true})
	for _, learn := range []bool{true, false} {
		on := learn
		s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: apiSource, Project: "acme"}}, Learn: &on})
		brain := s.BrainFor(context.Background(), task)
		if brain["projects/api/deploy.md"] != deployNote {
			t.Errorf("learn %v: the plan has no brain of its shelf: %v", learn, keys(brain))
		}
		for p := range brain {
			if strings.HasPrefix(p, "me/") {
				t.Errorf("learn %v: the plan of a task from an issue gets the user's own note %s", learn, p)
			}
		}
	}
	if prefs := s.PreferencesFor(context.Background(), task); len(prefs) != 0 {
		t.Errorf("with learning off, the task gets the user's own notes: %v", keys(prefs))
	}
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: apiSource, Project: "acme"}}})
	if prefs := s.PreferencesFor(context.Background(), task); len(prefs) != 1 || !strings.Contains(prefs["me/prefs.md"], "P.") {
		t.Errorf("learning has not the user's own notes to weigh a preference against: %v", keys(prefs))
	}
}
