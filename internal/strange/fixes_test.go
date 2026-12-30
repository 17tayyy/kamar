package strange

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/wong/memory/note"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/memory/notemarks"
	"github.com/17tayyy/kamar/internal/store"
)

const (
	sentIsQueued = `{"name":"sent-is-queued","description":"A message marked sent was only queued","kind":"pitfall","body":"Look at the provider for what went out.",` +
		`"sources":["file:api/log.go"],"defect":{"title":"The log says sent before a message is sent","body":"log.go writes sent when it queues it."}}`
	sentPlain   = `{"name":"sent-is-queued","description":"A message marked sent was only queued","kind":"pitfall","body":"Look at the provider for what went out.","sources":["file:api/log.go"]}`
	keepSent    = `{"name":"sent-is-queued","keep":true,"why":"log.go does so."}`
	agreeSent   = `{"name":"sent-is-queued","keep":false,"reason":"defecto","why":"log.go does so."}`
	defectSent  = `{"name":"sent-is-queued","keep":false,"reason":"defecto","why":"log.go does so.","issue":{"title":"Mark a message sent once it is","body":"log.go marks it when it queues it."}}`
	queueLimit  = `{"name":"provider-limit","description":"The provider takes 100 messages a second","kind":"pitfall","body":"Send them in batches.","sources":["file:api/send.go"]}`
	keepLimit   = `{"name":"provider-limit","keep":true,"why":"send.go batches for it."}`
	sentPath    = "projects/api/sent-is-queued.md"
	sentTitle   = "The log says sent before a message is sent"
	reviewTitle = "Mark a message sent once it is"
)

// withDefects is a kamar whose repository acme/api has the shelf api and, unless team is empty, a Linear team, with a
// Linear that keeps the issues it is asked to create and a reviewer of the notes that answers as say has it.
func withDefects(t *testing.T, team string) (*Strange, string, *[]map[string]any) {
	t.Helper()
	s, state := librarianFixture(t, config.Config{Repos: []config.Repo{{Source: apiSource, Project: "acme", Linear: config.LinearRepo{Team: team}}}})
	s.LinearKey = func() (string, error) { return "lin_key", nil }
	putNote(t, s.Store, "remotes.yaml", "acme/api:\n  project: api\n")
	return s, state, fakeLinear(t)
}

// ends has a task of acme/api end with a report, and kamar settle what it learned as it does then.
func ends(t *testing.T, s *Strange, report string) store.Task {
	t.Helper()
	task, err := s.Store.Add(store.Task{Source: apiSource, Text: "Retry the messages"})
	if err != nil {
		t.Fatal(err)
	}
	endsAgain(t, s, task.ID, report)
	return task
}

func endsAgain(t *testing.T, s *Strange, id, report string) {
	t.Helper()
	if err := s.Store.Finish(id, store.Done, json.RawMessage(report), ""); err != nil {
		t.Fatal(err)
	}
	for _, settle := range []func(context.Context, string){s.Learned, s.Reported, s.Checks} {
		settle(context.Background(), id)
	}
}

func learnedReport(notes, verdicts string) string {
	return `{"Learned":[` + notes + `],"NoteVerdicts":[` + verdicts + `],"NoteReview":{"Subtype":"success"}}`
}

// pendingOne is the only proposal that waits, with one item.
func pendingOne(t *testing.T, s *Strange) (store.Proposal, store.Item) {
	t.Helper()
	ps, err := s.Store.Proposals("", true, 10)
	if err != nil || len(ps) != 1 || len(ps[0].Items) != 1 {
		t.Fatalf("what waits = %+v, %v", ps, err)
	}
	return ps[0], ps[0].Items[0]
}

func inBrain(s *Strange, p string) bool {
	_, err := s.Store.BrainFile(p)
	return err == nil
}

func TestAMistakeAgentsRepeatProposesTheTaskOfItsCheck(t *testing.T) {
	s, _, _ := withDefects(t, "")
	report := `{"Checks":[{"title":"A lint that fails on a bare retry","body":"retry.go had it twice. Done when the lint fails on it and says to use Budget."}]}`
	task := ends(t, s, report)
	p, it := pendingOne(t, s)
	if it.Kind != store.ItemTask || it.Source != apiSource || it.Repo != "acme/api" || it.Target != task.ID || !it.PR ||
		!strings.HasPrefix(it.Task, "A lint that fails on a bare retry\n\nretry.go had it twice.") {
		t.Errorf("the check proposed: %+v", it)
	}
	if !WaitsForUser(s.Config.Get(), p) {
		t.Error("the task of the check does not wait for the user")
	}
	if all, _ := s.Store.List(100); len(all) != 1 {
		t.Errorf("a task was made before the user approved it: %+v", all)
	}
	got, err := s.Decide(context.Background(), p.ID, []int{1}, false)
	if err != nil {
		t.Fatal(err)
	}
	if made, err := s.Store.Get(got.Items[0].TaskID); err != nil || made.State != store.Backlog || made.Text != it.Task {
		t.Errorf("the approved check made %+v, %v", made, err)
	}
	endsAgain(t, s, task.ID, report)
	if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
		t.Errorf("the task proposed its check again as it ended again: %+v", ps)
	}
}

func TestAFindingThatRepeatsANoteProposesItsCheckOnce(t *testing.T) {
	s, _, _ := withDefects(t, "")
	const path = "projects/api/retry-budget.md"
	putNote(t, s.Store, path, "---\nname: retry-budget\ndescription: Retries share one budget\nkind: pitfall\nscope: project:api\nsources: ['file:api/retry.go']\n---\n\nNo loops.\n")
	report := `{"Received":{"block":["` + path + `"]},"Rounds":[{"Number":1,"Review":{"summary":"One thing.","findings":[
		{"file":"send.go","severity":"major","problem":"The loop retries with no budget","note":"retry-budget"},
		{"file":"poll.go","severity":"major","problem":"This one too","note":"retry-budget"}]}}]}`
	first := ends(t, s, report)
	p, it := pendingOne(t, s)
	if it.Kind != store.ItemTask || it.Path != path || it.Target != first.ID || it.Source != apiSource {
		t.Errorf("the check proposed: %+v", it)
	}
	for _, want := range []string{"retry-budget", "Retries share one budget", "The loop retries with no budget", "REVIEW.md", "Done when:"} {
		if !strings.Contains(it.Task, want) {
			t.Errorf("the task of the check does not say %q:\n%s", want, it.Task)
		}
	}
	ends(t, s, report)
	if again, _ := pendingOne(t, s); again.ID != p.ID {
		t.Errorf("another task that repeats the note proposed its check again: %+v", again)
	}
	if _, err := s.Decide(context.Background(), p.ID, nil, false); err != nil {
		t.Fatal(err)
	}
	ends(t, s, report)
	if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
		t.Errorf("the check the user turned down was proposed again: %+v", ps)
	}
}

func TestOnlyANoteThatWarnedOfTheMistakeHasItsCheckProposed(t *testing.T) {
	const (
		tryAgents = "---\nname: try-other-agents\ndescription: How to try the hooks and the skills in another agent with no account\nkind: reference\nscope: project:api\n---\n\n" +
			"Run setup for the agent with a home of its own and a free model: setup writes the skills and the hooks there, and an agent already installed keeps its settings.\n"
		requeued = "---\nname: requeued-starts-alone\ndescription: A job sent back to the backlog starts alone again when manual jobs do\nkind: pitfall\nscope: project:api\n---\n\n" +
			"The terminal says that the job waits in the backlog, and the queue starts it again in seconds. Whatever sends a job back has to say that it will start alone.\n"
		weeks = "---\nname: week-replaces-the-address\ndescription: The cards of the projects show their total, also in a search\nkind: decision\nscope: project:api\n---\n\nDecided by the user.\n"
		loop  = "---\nname: loop-state-is-lost\ndescription: What the loop keeps in variables is lost when a job cut short goes on\nkind: pitfall\nscope: project:api\n---\n\nKeep it in the report.\n"
	)
	for _, c := range []struct {
		name, note, content, finding string
		proposed                     bool
	}{
		{"on the same subject, and says nothing of the mistake", "try-other-agents", tryAgents,
			`"severity":"minor","problem":"Setup only writes the skills it has and never deletes one already installed, so in another agent the skill stays there","fix":"Say who deletes the skill of the other agents"`, false},
		{"written from the finding itself", "requeued-starts-alone", requeued,
			`"severity":"major","problem":"The terminal always says that the job waits in the backlog, but the queue starts it again in seconds when manual jobs start alone","fix":"Say that the job will start alone again"`, false},
		{"a decision the task asks to change", "week-replaces-the-address", weeks,
			`"severity":"minor","problem":"The cards count only what the search finds: the task asks for it, and the decision no longer holds","note":"week-replaces-the-address"`, false},
		{"a decision the change goes against", "week-replaces-the-address", weeks,
			`"severity":"major","problem":"The cards count only what the search finds, against what the user decided","note":"week-replaces-the-address"`, true},
		{"a pitfall the change fell in", "loop-state-is-lost", loop,
			`"severity":"minor","problem":"What the user asked is forgotten when the computer stops before the round ends","note":"loop-state-is-lost"`, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, _, _ := withDefects(t, "")
			cfg := s.Config.Get()
			cfg.NoteUse.RepeatScore = config.MinRepeatScore
			s.Config = config.Fixed(cfg)
			path := "projects/api/" + c.note + ".md"
			putNote(t, s.Store, path, c.content)
			ends(t, s, `{"Received":{"block":["`+path+`"]},"Rounds":[{"Number":1,"Review":{"findings":[{"file":"cmd/run.go",`+c.finding+`}]}}]}`)
			if ps, _ := s.Store.Proposals("", true, 10); (len(ps) == 1) != c.proposed {
				t.Errorf("what waits for the user = %+v, want its check: %v", ps, c.proposed)
			}
			// How the notes are used counts the same: it also takes what only the words say.
			if of, err := notemarks.Load(s.Store, cfg.NoteUse, time.Now()); err != nil || of[path] == nil || of[path].Repeated == 0 {
				t.Errorf("the use of the note = %+v, %v, want it repeated", of[path], err)
			}
		})
	}
}

func TestAPreferenceOfTheUsersHasItsCheckProposedInEachRepository(t *testing.T) {
	s, _, _ := withDefects(t, "")
	web := "https://github.com/acme/web.git"
	c := s.Config.Get()
	c.Repos = append(c.Repos, config.Repo{Source: web})
	s.Config = config.Fixed(c)
	putNote(t, s.Store, "me/no-mocks.md", "---\nname: no-mocks\ndescription: The user wants no mocks\nkind: preference\nscope: global\n---\n\nReal services.\n")
	report := `{"Received":{"block":["me/no-mocks.md"]},"Rounds":[{"Number":1,"Review":{"findings":[{"file":"a_test.go","severity":"major","problem":"It mocks the store","note":"no-mocks"}]}}]}`
	ends(t, s, report)
	ends(t, s, report)
	other, _ := s.Store.Add(store.Task{Source: web, Text: "Test the page"})
	endsAgain(t, s, other.ID, report)
	ps, _ := s.Store.Proposals("", true, 10)
	if len(ps) != 2 || ps[0].Items[0].Repo == ps[1].Items[0].Repo {
		t.Errorf("the checks proposed: %+v", ps)
	}
}

func TestADefectOfTheCodeProposesItsIssueAndTheNoteIsNotKeptAlone(t *testing.T) {
	for _, c := range []struct{ name, note, verdict, title string }{
		{"its agent says so", sentIsQueued, agreeSent, sentTitle},
		{"nobody reviewed it", sentIsQueued, "", sentTitle},
		{"the reviewer says so", sentPlain, defectSent, reviewTitle},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, _, created := withDefects(t, "OPS")
			task := ends(t, s, learnedReport(c.note, c.verdict))
			p, it := pendingOne(t, s)
			if it.Kind != store.ItemIssue || it.Title != c.title || it.Body == "" || it.Team != "OPS" || it.Target != task.ID || it.Source != apiSource ||
				it.Shelf != "api" || !strings.Contains(it.Note, "name: sent-is-queued") {
				t.Errorf("the issue proposed: %+v", it)
			}
			if inBrain(s, sentPath) || len(*created) != 0 || !WaitsForUser(s.Config.Get(), p) {
				t.Errorf("before the user decides: the note kept %v, issues %v", inBrain(s, sentPath), *created)
			}
			if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteWaiting || n.Reason != memory.Defect || n.Proposal != p.ID {
				t.Errorf("what came of the note = %+v", n)
			}
			if s.BrainFor(context.Background(), task)["waiting/sent-is-queued.md"] == "" {
				t.Error("the reviewer of the next task's notes would not see the note that waits with its issue")
			}
			if n, err := s.ReviewWaiting(context.Background(), reviewBatch); n != 0 || err != nil {
				t.Errorf("the reviewer of the notes looked at %d changes, %v", n, err)
			}
			endsAgain(t, s, task.ID, learnedReport(c.note, c.verdict))
			if again, _ := pendingOne(t, s); again.ID != p.ID {
				t.Errorf("the task proposed the issue again as it ended again: %+v", again)
			}
			other := ends(t, s, learnedReport(c.note, c.verdict))
			if again, _ := pendingOne(t, s); again.ID != p.ID {
				t.Errorf("another task proposed the issue that waits: %+v", again)
			}
			if n := learnedOf(t, s, other.ID)["sent-is-queued"]; n.Outcome != store.NoteDropped || n.Reason != "repetida" {
				t.Errorf("what came of the note of the other task = %+v", n)
			}
		})
	}
}

func TestANoteTheReviewerDropsTakesItsIssueWithIt(t *testing.T) {
	s, _, _ := withDefects(t, "OPS")
	task := ends(t, s, learnedReport(sentIsQueued, `{"name":"sent-is-queued","keep":false,"reason":"falsa","why":"log.go marks it after."}`))
	if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
		t.Errorf("the issue of a note that is not true waits: %+v", ps)
	}
	if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteDropped || n.Reason != "falsa" {
		t.Errorf("what came of the note = %+v", n)
	}
}

func TestApprovingTheIssueKeepsItsNoteUntilItCloses(t *testing.T) {
	s, _, created := withDefects(t, "OPS")
	task := ends(t, s, learnedReport(sentIsQueued, agreeSent))
	p, _ := pendingOne(t, s)
	got, err := s.Decide(context.Background(), p.ID, []int{1}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(*created) != 1 || (*created)[0]["title"] != sentTitle {
		t.Fatalf("created %v", *created)
	}
	if it := got.Items[0]; it.Outcome != "created OPS-1; wrote the note "+sentPath || it.URL != "https://linear.example/OPS-1" {
		t.Errorf("the item = %+v", it)
	}
	n := parsed(t, s.Store, sentPath)
	if !slices.Equal(n.Sources, []string{"file:api/log.go", "linear:OPS-1"}) || !strings.Contains(n.Body, "Look at the provider") ||
		!strings.Contains(n.Body, "Delete this note once OPS-1 is closed") {
		t.Errorf("the note kept with the issue: %v\n%s", n.Sources, n.Body)
	}
	if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteAccepted || n.Path != sentPath || n.Reason != "" {
		t.Errorf("what came of the note = %+v", n)
	}
	endsAgain(t, s, task.ID, learnedReport(sentIsQueued, agreeSent))
	repeats := `{"Received":{"block":["` + sentPath + `"]},"Rounds":[{"Number":1,"Review":{"findings":[{"file":"log.go","severity":"major","problem":"Sent is not sent","note":"sent-is-queued"}]}}]}`
	ends(t, s, repeats)
	if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
		t.Errorf("with the issue open, this waits: %+v", ps)
	}
}

func TestEachIssueApprovedKeepsItsOwnNote(t *testing.T) {
	const (
		flags = `{"name":"release-drops-flags","description":"release.sh takes flags it then ignores","kind":"pitfall","body":"Set the options in the environment, not as flags.",` +
			`"sources":["file:api/release.sh"],"defect":{"title":"release.sh accepts flags and drops them","body":"It should read them or refuse them."}}`
		agreeFlags = `{"name":"release-drops-flags","keep":false,"reason":"defecto","why":"release.sh reads no flag."}`
		flagsPath  = "projects/api/release-drops-flags.md"
	)
	for language, says := range map[string]string{"English": "Delete this note once OPS-", "Spanish": "Esta nota se borra al cerrarse OPS-"} {
		t.Run(language, func(t *testing.T) {
			s, _, created := withDefects(t, "OPS")
			c := s.Config.Get()
			c.Strange.Language = language
			s.Config = config.Fixed(c)
			ends(t, s, learnedReport(sentIsQueued+","+flags, agreeSent+","+agreeFlags))
			ps, err := s.Store.Proposals("", true, 10)
			if err != nil || len(ps) != 1 || len(ps[0].Items) != 2 {
				t.Fatalf("what waits = %+v, %v", ps, err)
			}
			got, err := s.Decide(context.Background(), ps[0].ID, []int{1, 2}, false)
			if err != nil || len(*created) != 2 {
				t.Fatalf("created %v, %v", *created, err)
			}
			for i, p := range []string{sentPath, flagsPath} {
				if want := "; wrote the note " + p; !strings.HasSuffix(got.Items[i].Outcome, want) {
					t.Errorf("item %d: %q, not %q", i+1, got.Items[i].Outcome, want)
				}
				if !inBrain(s, p) {
					continue
				}
				if n := parsed(t, s.Store, p); len(n.Sources) != 2 || !strings.HasPrefix(n.Sources[1], "linear:OPS-") || strings.Count(n.Body, says) != 1 {
					t.Errorf("%s: %v\n%s", p, n.Sources, n.Body)
				}
			}
			if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
				t.Errorf("this still waits: %+v", ps)
			}
		})
	}
}

func TestTurningTheIssueDownLeavesItsNoteToTheReviewer(t *testing.T) {
	for _, c := range []struct {
		name    string
		verdict map[string]any
		kept    bool
	}{
		{"which keeps it", map[string]any{"n": 1, "keep": true, "why": "log.go does so"}, true},
		{"which keeps it though it is a defect", map[string]any{"n": 1, "keep": false, "reason": "defecto", "why": "log.go does so"}, true},
		{"which drops it", map[string]any{"n": 1, "keep": false, "reason": "trivial", "why": "any agent sees it"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, state, created := withDefects(t, "OPS")
			task := ends(t, s, learnedReport(sentIsQueued, agreeSent))
			p, _ := pendingOne(t, s)
			if _, err := s.Decide(context.Background(), p.ID, nil, false); err != nil {
				t.Fatal(err)
			}
			waits, it := pendingOne(t, s)
			if it.Kind != store.ItemNote || it.Shelf != "api" || strings.Contains(it.Note, "linear:") || WaitsForUser(s.Config.Get(), waits) {
				t.Errorf("what is left to the reviewer: %+v", it)
			}
			if inBrain(s, sentPath) || len(*created) != 0 {
				t.Errorf("turning it down kept the note, %v, or created %v", inBrain(s, sentPath), *created)
			}
			if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteWaiting || n.Proposal != waits.ID {
				t.Errorf("what came of the note = %+v", n)
			}
			say(t, state, "review", map[string]any{"verdicts": []map[string]any{c.verdict}})
			if _, err := s.ReviewWaiting(context.Background(), reviewBatch); err != nil {
				t.Fatal(err)
			}
			want := map[bool]string{true: store.NoteKept, false: store.NoteDropped}[c.kept]
			if n := learnedOf(t, s, task.ID)["sent-is-queued"]; inBrain(s, sentPath) != c.kept || n.Outcome != want {
				t.Errorf("the reviewer left the note in the brain %v, as %+v", inBrain(s, sentPath), n)
			}
			endsAgain(t, s, task.ID, learnedReport(sentIsQueued, agreeSent))
			if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
				t.Errorf("the issue the user turned down was proposed again: %+v", ps)
			}
		})
	}
}

func TestADefectWhoseNoteIsNotWorthKeepingProposesItsIssueAlone(t *testing.T) {
	for _, c := range []struct {
		reason string
		issue  bool
	}{{"ya-en-docs", true}, {"trivial", true}, {"repetida", true}, {"estado", true}, {"falsa", false}, {"obsoleta", false}} {
		t.Run(c.reason, func(t *testing.T) {
			s, _, created := withDefects(t, "OPS")
			task := ends(t, s, learnedReport(sentIsQueued, `{"name":"sent-is-queued","keep":false,"reason":"`+c.reason+`","why":"README.md says it."}`))
			if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteDropped || n.Reason != c.reason {
				t.Errorf("what came of the note = %+v", n)
			}
			if !c.issue {
				if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
					t.Errorf("a defect the code denies is proposed: %+v", ps)
				}
				return
			}
			p, it := pendingOne(t, s)
			if it.Kind != store.ItemIssue || it.Title != sentTitle || it.Team != "OPS" || it.Note != "" || len(*created) != 0 {
				t.Errorf("the issue proposed: %+v", it)
			}
			got, err := s.Decide(context.Background(), p.ID, []int{1}, false)
			if err != nil || len(*created) != 1 || inBrain(s, sentPath) {
				t.Errorf("approving it: %+v, %v, issues %v", got.Items, err, *created)
			}
		})
	}
}

func TestADefectItsReviewerDeniesIsNotProposedWhateverDropsItsNote(t *testing.T) {
	state := strings.NewReplacer("Look at the provider for what went out.", "The fix is sin desplegar.", `"file:api/log.go"`, "").Replace(sentIsQueued)
	for _, c := range []struct{ name, note, reason, outcome string }{
		{"a note of how work stands", state, "falsa", memory.Stated},
		{"a note the user had forgotten", sentIsQueued, "obsoleta", store.UserForgot},
	} {
		for _, reason := range []string{c.reason, "ya-en-docs"} {
			t.Run(c.name+", "+reason, func(t *testing.T) {
				s, _, _ := withDefects(t, "OPS")
				if c.outcome == store.UserForgot {
					putNote(t, s.Store, sentPath, strings.ReplaceAll(logNote, "log-notes", "sent-is-queued"))
					if _, _, err := s.ForgetNote("phone", sentPath); err != nil {
						t.Fatal(err)
					}
				}
				task := ends(t, s, learnedReport(c.note, `{"name":"sent-is-queued","keep":false,"reason":"`+reason+`","why":"log.go says so."}`))
				if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteDropped || n.Reason != c.outcome {
					t.Fatalf("what came of the note = %+v", n)
				}
				ps, _ := s.Store.Proposals("", true, 10)
				if proposed := len(ps) == 1; proposed != (reason == "ya-en-docs") {
					t.Errorf("what waits = %+v", ps)
				}
			})
		}
	}
}

func TestANoteWhoseIssueLinearDoesNotTakeIsKeptOnceItIsTriedAgain(t *testing.T) {
	s, _, _ := withDefects(t, "OPS")
	task := ends(t, s, learnedReport(sentIsQueued, agreeSent))
	key := s.LinearKey
	s.LinearKey = nil
	p, _ := pendingOne(t, s)
	got, err := s.Decide(context.Background(), p.ID, []int{1}, false)
	if err != nil || got.Items[0].Outcome != "not created: this kamar has no Linear key" || got.Items[0].Note == "" {
		t.Fatalf("items = %+v, %v", got.Items, err)
	}
	if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 || inBrain(s, sentPath) {
		t.Errorf("the note goes on without its issue: %+v", ps)
	}
	if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteWaiting || n.Reason != memory.Defect {
		t.Errorf("what came of the note meanwhile = %+v", n)
	}
	s.LinearKey = key
	if got, err = s.WaitAgain(p.ID, nil); err == nil {
		got, err = s.CreateIssues(context.Background(), got)
	}
	if err != nil || !strings.HasSuffix(got.Items[0].Outcome, "; wrote the note "+sentPath) {
		t.Fatalf("trying it again: %+v, %v", got.Items, err)
	}
	if n := parsed(t, s.Store, sentPath); !slices.Contains(n.Sources, "linear:OPS-1") {
		t.Errorf("sources = %v", n.Sources)
	}
	if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteAccepted || n.Path != sentPath {
		t.Errorf("what came of the note = %+v", n)
	}
}

func TestWithNoLinearTeamTheNoteOfADefectIsJudgedWithTheFixInItsWhy(t *testing.T) {
	for name, c := range map[string][3]string{"its agent says so": {sentIsQueued, agreeSent, sentTitle}, "the reviewer says so": {sentPlain, defectSent, reviewTitle}} {
		t.Run(name, func(t *testing.T) {
			s, _, _ := withDefects(t, "")
			task := ends(t, s, learnedReport(c[0], c[1]))
			if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteKept || !strings.HasPrefix(n.Why, "log.go does so. The fix: "+c[2]) || !inBrain(s, sentPath) {
				t.Errorf("what came of the note = %+v", n)
			}
			if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
				t.Errorf("this waits: %+v", ps)
			}
		})
	}
	s, _, _ := withDefects(t, "")
	ends(t, s, learnedReport(sentIsQueued, ""))
	if _, it := pendingOne(t, s); it.Kind != store.ItemNote || !strings.Contains(it.Task, "The fix: "+sentTitle) {
		t.Errorf("the reviewer is not told the fix: %+v", it)
	}
}

func TestALimitOfSomethingOutsideIsKeptAsANote(t *testing.T) {
	s, _, _ := withDefects(t, "OPS")
	task := ends(t, s, learnedReport(queueLimit, keepLimit))
	if n := learnedOf(t, s, task.ID)["provider-limit"]; n.Outcome != store.NoteKept || !inBrain(s, "projects/api/provider-limit.md") {
		t.Errorf("what came of the note = %+v", n)
	}
	if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
		t.Errorf("a limit of something outside proposed: %+v", ps)
	}
}

func TestADefectTheReviewerFindsInANoteThatWaitsProposesItsIssue(t *testing.T) {
	s, state, _ := withDefects(t, "OPS")
	report := learnedReport(sentPlain, "")
	task := ends(t, s, report)
	was, _ := pendingOne(t, s)
	say(t, state, "review", map[string]any{"verdicts": []map[string]any{{"n": 1, "keep": false, "reason": "defecto", "why": "log.go does so",
		"issue": map[string]string{"title": reviewTitle, "body": "log.go marks it when it queues it."}}}})
	if _, err := s.ReviewWaiting(context.Background(), reviewBatch); err != nil {
		t.Fatal(err)
	}
	p, it := pendingOne(t, s)
	if it.Kind != store.ItemIssue || it.Title != reviewTitle || it.Team != "OPS" || it.Note == "" || inBrain(s, sentPath) {
		t.Errorf("the issue proposed: %+v", it)
	}
	if old, _ := s.Store.GetProposal(was.ID); old.State != store.Superseded || old.ReplacedBy != p.ID {
		t.Errorf("the note that waited alone = %+v", old)
	}
	if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteWaiting || n.Reason != memory.Defect || n.Proposal != p.ID {
		t.Errorf("what came of the note = %+v", n)
	}
	if prompt, _ := promptOf(t, state, "review"); !strings.Contains(prompt, "- defecto: ") {
		t.Errorf("the reviewer is not told of defects:\n%s", prompt)
	}
	endsAgain(t, s, task.ID, report)
	if again, _ := pendingOne(t, s); again.ID != p.ID {
		t.Errorf("the task proposed its note again as it ended again: %+v", again)
	}
}

func TestADefectTheReviewerSaysIsNoneIsKeptAsANoteWithNoIssue(t *testing.T) {
	s, _, _ := withDefects(t, "OPS")
	task := ends(t, s, learnedReport(sentIsQueued, keepSent))
	if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteKept || n.Why != "log.go does so." || !inBrain(s, sentPath) {
		t.Errorf("what came of the note = %+v", n)
	}
	if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
		t.Errorf("an issue the reviewer sees no defect for waits: %+v", ps)
	}
}

const (
	logPath  = "projects/api/log-notes.md"
	logNote  = "---\nname: log-notes\ndescription: What the log of the messages says\nkind: pitfall\nscope: project:api\nsources: ['file:api/log.go']\n---\n\nThe log rotates daily.\n"
	logTitle = "The log says sent before a message is sent"
	dupTitle = "Retries write a second line for one message"
)

// updates is a lesson that adds a paragraph to the note at logPath, on a defect with title.
func updates(paragraph, title string) string {
	data, _ := json.Marshal(memory.Lesson{Name: "log-notes", Description: "What the log of the messages says", Kind: "pitfall", Body: "The log rotates daily.\n\n" + paragraph,
		Sources: []string{"file:api/log.go"}, Action: memory.Update, Target: logPath, Defect: &memory.Fix{Title: title, Body: paragraph}})
	return string(data)
}

func waitingIssues(t *testing.T, s *Strange) []store.Proposal {
	t.Helper()
	ps, err := s.Store.Proposals("", true, 10)
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(ps, func(p store.Proposal) bool { return p.Items[0].Kind != store.ItemIssue })
}

func TestTwoIssuesOnOneNoteAreBothKeptInIt(t *testing.T) {
	const queued, twice = "Sent means queued: look at the provider.", "Count the messages by id, not by line."
	check := func(t *testing.T, s *Strange) {
		t.Helper()
		n := parsed(t, s.Store, logPath)
		if !slices.Equal(n.Sources, []string{"file:api/log.go", "linear:OPS-1", "linear:OPS-2"}) {
			t.Errorf("sources = %v", n.Sources)
		}
		for _, says := range []string{"The log rotates daily.", queued, twice, "Once OPS-1 is closed, delete what", "Once OPS-2 is closed, delete what"} {
			if strings.Count(n.Body, says) != 1 {
				t.Errorf("the note says %q %d times:\n%s", says, strings.Count(n.Body, says), n.Body)
			}
		}
	}
	t.Run("of two tasks", func(t *testing.T) {
		s, _, _ := withDefects(t, "OPS")
		putNote(t, s.Store, logPath, logNote)
		first := ends(t, s, learnedReport(updates(queued, logTitle), ""))
		second := ends(t, s, learnedReport(updates(twice, dupTitle), ""))
		ends(t, s, learnedReport(updates(queued, "The log says a message is sent before it is sent"), ""))
		ps := waitingIssues(t, s)
		if len(ps) != 2 {
			t.Fatalf("two defects on one note, one of them found twice, leave waiting %+v", ps)
		}
		for _, p := range slices.Backward(ps) {
			if got, err := s.Decide(context.Background(), p.ID, []int{1}, false); err != nil || !strings.HasSuffix(got.Items[0].Outcome, "; rewrote the note "+logPath) {
				t.Errorf("approving it: %+v, %v", got.Items, err)
			}
		}
		check(t, s)
		for _, id := range []string{first.ID, second.ID} {
			if n := learnedOf(t, s, id)["log-notes"]; n.Outcome != store.NoteAccepted || n.Path != logPath {
				t.Errorf("what came of the note = %+v", n)
			}
		}
		if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
			t.Errorf("this still waits: %+v", ps)
		}
	})
	t.Run("of one task", func(t *testing.T) {
		s, _, _ := withDefects(t, "OPS")
		putNote(t, s.Store, logPath, logNote)
		ends(t, s, learnedReport(updates(queued, logTitle)+","+updates(twice, dupTitle), ""))
		ps := waitingIssues(t, s)
		if len(ps) != 1 || len(ps[0].Items) != 2 {
			t.Fatalf("what waits = %+v", ps)
		}
		if _, err := s.Decide(context.Background(), ps[0].ID, []int{1, 2}, false); err != nil {
			t.Fatal(err)
		}
		check(t, s)
	})
	t.Run("turned down, both go to the reviewer", func(t *testing.T) {
		s, _, _ := withDefects(t, "OPS")
		putNote(t, s.Store, logPath, logNote)
		ends(t, s, learnedReport(updates(queued, logTitle)+","+updates(twice, dupTitle), ""))
		if _, err := s.Decide(context.Background(), waitingIssues(t, s)[0].ID, nil, false); err != nil {
			t.Fatal(err)
		}
		if _, it := pendingOne(t, s); it.Kind != store.ItemNote || it.Path != logPath || !strings.Contains(it.Note, queued) || !strings.Contains(it.Note, twice) {
			t.Errorf("what is left to the reviewer: %+v", it)
		}
	})
	t.Run("one approved, the other turned down", func(t *testing.T) {
		s, state, _ := withDefects(t, "OPS")
		putNote(t, s.Store, logPath, logNote)
		task := ends(t, s, learnedReport(updates(queued, logTitle)+","+updates(twice, dupTitle), ""))
		if _, err := s.Decide(context.Background(), waitingIssues(t, s)[0].ID, []int{1}, false); err != nil {
			t.Fatal(err)
		}
		if notes, _ := s.Store.LearnedOf(task.ID); len(notes) != 2 || notes[0].Outcome != store.NoteAccepted || notes[1].Outcome != store.NoteWaiting {
			t.Errorf("what came of the notes = %+v", notes)
		}
		say(t, state, "review", map[string]any{"verdicts": []map[string]any{{"n": 1, "keep": true, "why": "log.go does so"}}})
		if _, err := s.ReviewWaiting(context.Background(), reviewBatch); err != nil {
			t.Fatal(err)
		}
		if n := parsed(t, s.Store, logPath); !slices.Contains(n.Sources, "linear:OPS-1") || !strings.Contains(n.Body, queued) || !strings.Contains(n.Body, twice) {
			t.Errorf("the note: %v\n%s", n.Sources, n.Body)
		}
	})
}

func TestANoteThatChangedWhileItsIssueWaitedKeepsBothChanges(t *testing.T) {
	const queued, zone = "Sent means queued: look at the provider.", "Its times are in UTC."
	for _, c := range []struct {
		name, now string
		lesson    string
		says      []string
		outcome   string
	}{
		{"it says more now", strings.Replace(logNote, "The log rotates daily.", "The log rotates hourly.\n\n"+zone, 1), updates(queued, logTitle),
			[]string{"rotates hourly", zone, queued, "Once OPS-1 is closed"}, "; rewrote the note " + logPath},
		{"it is gone", "", updates(queued, logTitle), []string{queued, "Delete this note once OPS-1 is closed"}, "; wrote the note " + logPath},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, _, _ := withDefects(t, "OPS")
			putNote(t, s.Store, logPath, logNote)
			task := ends(t, s, learnedReport(c.lesson, ""))
			p, _ := pendingOne(t, s)
			if c.now == "" {
				if err := (memory.Brain{Store: s.Store}).Remove(logPath, "a computer"); err != nil {
					t.Fatal(err)
				}
			} else {
				f, err := s.Store.BrainFile(logPath)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := s.Store.PutBrain(logPath, []byte(c.now), f.Sha, "PC", "edit"); err != nil {
					t.Fatal(err)
				}
			}
			got, err := s.Decide(context.Background(), p.ID, []int{1}, false)
			if err != nil || got.Items[0].Outcome != "created OPS-1"+c.outcome {
				t.Fatalf("approving it: %+v, %v", got.Items, err)
			}
			n := parsed(t, s.Store, logPath)
			if !slices.Contains(n.Sources, "linear:OPS-1") || strings.Contains(n.Body, "rotates daily") {
				t.Errorf("the note: %v\n%s", n.Sources, n.Body)
			}
			for _, says := range c.says {
				if !strings.Contains(n.Body, says) {
					t.Errorf("the note does not say %q:\n%s", says, n.Body)
				}
			}
			if n := learnedOf(t, s, task.ID)["log-notes"]; n.Outcome != store.NoteAccepted {
				t.Errorf("what came of the note = %+v", n)
			}
		})
	}
	t.Run("its name was taken", func(t *testing.T) {
		s, _, _ := withDefects(t, "OPS")
		task := ends(t, s, learnedReport(sentIsQueued, agreeSent))
		p, _ := pendingOne(t, s)
		putNote(t, s.Store, sentPath, "---\nname: sent-is-queued\ndescription: The queue is not the provider\nkind: pitfall\nscope: project:api\nsources: ['file:api/queue.go']\n---\n\nThe queue keeps a day.\n")
		if got, err := s.Decide(context.Background(), p.ID, []int{1}, false); err != nil || got.Items[0].Outcome != "created OPS-1; rewrote the note "+sentPath {
			t.Fatalf("approving it: %+v, %v", got.Items, err)
		}
		n := parsed(t, s.Store, sentPath)
		if !slices.Equal(n.Sources, []string{"file:api/queue.go", "file:api/log.go", "linear:OPS-1"}) || !strings.Contains(n.Body, "keeps a day") || !strings.Contains(n.Body, "Look at the provider") {
			t.Errorf("the note: %v\n%s", n.Sources, n.Body)
		}
		if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteAccepted || n.Path != sentPath {
			t.Errorf("what came of the note = %+v", n)
		}
	})
}

// known is a lesson the brain has at logPath already, on a defect with a title and a body.
func known(title, body string) string {
	return strings.Replace(updates(body, title), `"action":"update"`, `"action":"none"`, 1)
}

func TestADefectTheBrainHasANoteOnProposesItsIssue(t *testing.T) {
	t.Run("approved, the note has it", func(t *testing.T) {
		s, _, _ := withDefects(t, "OPS")
		putNote(t, s.Store, logPath, logNote)
		task := ends(t, s, learnedReport(known(logTitle, "log.go writes sent when it queues it."), ""))
		p, it := pendingOne(t, s)
		if it.Kind != store.ItemIssue || it.Title != logTitle || it.Path != logPath || it.Note != logNote {
			t.Fatalf("the issue proposed: %+v", it)
		}
		if n := learnedOf(t, s, task.ID)["log-notes"]; n.Outcome != store.NoteWaiting || n.Reason != memory.Defect || n.Proposal != p.ID {
			t.Errorf("what came of the note = %+v", n)
		}
		if _, err := s.Decide(context.Background(), p.ID, []int{1}, false); err != nil {
			t.Fatal(err)
		}
		if n := parsed(t, s.Store, logPath); !slices.Contains(n.Sources, "linear:OPS-1") || !strings.Contains(n.Body, "rotates daily") || !strings.Contains(n.Body, "Once OPS-1 is closed") {
			t.Errorf("the note: %v\n%s", n.Sources, n.Body)
		}
		other := ends(t, s, learnedReport(known(logTitle, "log.go writes sent when it queues it."), ""))
		if n := learnedOf(t, s, other.ID)["log-notes"]; n.Outcome != store.NoteDropped || n.Reason != inBrainAlready {
			t.Errorf("what came of the note of the next task = %+v", n)
		}
		if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
			t.Errorf("the issue that is open was proposed again: %+v", ps)
		}
	})
	t.Run("turned down, the note stays as it was", func(t *testing.T) {
		s, _, created := withDefects(t, "OPS")
		putNote(t, s.Store, logPath, logNote)
		task := ends(t, s, learnedReport(known(logTitle, "log.go writes sent when it queues it."), ""))
		p, _ := pendingOne(t, s)
		if _, err := s.Decide(context.Background(), p.ID, nil, false); err != nil {
			t.Fatal(err)
		}
		if n := learnedOf(t, s, task.ID)["log-notes"]; n.Outcome != store.NoteDropped || n.Reason != inBrainAlready || n.Proposal != "" {
			t.Errorf("what came of the note = %+v", n)
		}
		ends(t, s, learnedReport(known(logTitle, "log.go writes sent when it queues it."), ""))
		if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 || len(*created) != 0 {
			t.Errorf("the issue turned down was proposed again, or its note waits: %+v, %v", ps, *created)
		}
		ends(t, s, learnedReport(known(dupTitle, "retry.go logs each try as if it were new."), ""))
		if _, it := pendingOne(t, s); it.Title != dupTitle {
			t.Errorf("another defect of the note proposed %+v", it)
		}
	})
	t.Run("as the reviewer says", func(t *testing.T) {
		s, _, _ := withDefects(t, "OPS")
		content := strings.NewReplacer("log-notes", "messages-sent", "What the log of the messages says", "A message marked sent was only queued").Replace(logNote)
		putNote(t, s.Store, "projects/api/messages-sent.md", content)
		task := ends(t, s, learnedReport(sentIsQueued, `{"name":"sent-is-queued","keep":false,"reason":"ya-en-cerebro","why":"messages-sent says it."}`))
		if _, it := pendingOne(t, s); it.Kind != store.ItemIssue || it.Title != sentTitle || it.Path != "projects/api/messages-sent.md" || it.Note != content {
			t.Errorf("the issue proposed: %+v", it)
		}
		if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteWaiting || n.Reason != memory.Defect || n.Why != "messages-sent says it." || inBrain(s, sentPath) {
			t.Errorf("what came of the note = %+v", n)
		}
	})
	t.Run("with an issue already", func(t *testing.T) {
		s, _, _ := withDefects(t, "OPS")
		putNote(t, s.Store, logPath, strings.Replace(logNote, "'file:api/log.go'", "'file:api/log.go', 'linear:OPS-9'", 1))
		ends(t, s, learnedReport(known(logTitle, "log.go writes sent when it queues it."), ""))
		if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
			t.Errorf("an issue was proposed for a note that has one: %+v", ps)
		}
	})
	t.Run("a note that fails the checks leaves its issue", func(t *testing.T) {
		s, _, _ := withDefects(t, "OPS")
		task := ends(t, s, learnedReport(strings.Replace(sentIsQueued, `"sources":["file:api/log.go"],`, "", 1), agreeSent))
		p, it := pendingOne(t, s)
		if it.Kind != store.ItemIssue || it.Title != sentTitle || it.Note != "" || strings.Contains(p.Why, "with the note") {
			t.Errorf("the issue proposed: %q, %+v", p.Why, it)
		}
		if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteDropped {
			t.Errorf("what came of the note = %+v", n)
		}
		if _, err := s.Decide(context.Background(), p.ID, []int{1}, false); err != nil {
			t.Fatal(err)
		}
	})
}

func TestACheckLikeOneThatWaitsIsNotProposedAgain(t *testing.T) {
	const (
		first = `{"Checks":[{"title":"A test that fails on a text with no Spanish","body":"The strings of the page had it. Done when the test names each text with no translation."}]}`
		again = `{"Checks":[{"title":"Add a test that fails when a text has no Spanish translation","body":"It happened in the strings of settings."}]}`
		other = `{"Checks":[{"title":"A lint that fails on a bare retry","body":"retry.go had it twice."}]}`
	)
	s, _, _ := withDefects(t, "")
	ends(t, s, first)
	p, _ := pendingOne(t, s)
	ends(t, s, again)
	if now, _ := pendingOne(t, s); now.ID != p.ID {
		t.Errorf("another task proposed the check that waits: %+v", now)
	}
	got, err := s.Decide(context.Background(), p.ID, []int{1}, false)
	if err != nil {
		t.Fatal(err)
	}
	ends(t, s, again)
	if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
		t.Errorf("a check whose task is not over was proposed again: %+v", ps)
	}
	ends(t, s, other)
	turned, it := pendingOne(t, s)
	if !strings.HasPrefix(it.Task, "A lint that fails on a bare retry") {
		t.Errorf("the other check: %+v", it)
	}
	if _, err := s.Decide(context.Background(), turned.ID, nil, false); err != nil {
		t.Fatal(err)
	}
	ends(t, s, other)
	if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
		t.Errorf("a check the user turned down was proposed again: %+v", ps)
	}
	if err := s.Store.Finish(got.Items[0].TaskID, store.Done, json.RawMessage(`{}`), ""); err != nil {
		t.Fatal(err)
	}
	ends(t, s, again)
	if _, it := pendingOne(t, s); !strings.HasPrefix(it.Task, "Add a test that fails when a text") {
		t.Errorf("a mistake that comes back once its check is over: %+v", it)
	}
}

func TestWhatCameOfANoteThatWentIntoOneLikeItReachesItsTask(t *testing.T) {
	const likePath = "projects/api/messages-sent.md"
	like := strings.NewReplacer("log-notes", "messages-sent", "What the log of the messages says", "A message marked sent was only queued").Replace(logNote)
	t.Run("turned down", func(t *testing.T) {
		s, state, _ := withDefects(t, "OPS")
		task := ends(t, s, learnedReport(sentIsQueued, agreeSent))
		p, _ := pendingOne(t, s)
		if _, err := s.Decide(context.Background(), p.ID, nil, false); err != nil {
			t.Fatal(err)
		}
		// Another task's note on the subject is kept before the reviewer gets to this one.
		putNote(t, s.Store, likePath, like)
		say(t, state, "review", map[string]any{"verdicts": []map[string]any{{"n": 1, "keep": true, "why": "log.go does so"}}})
		if _, err := s.ReviewWaiting(context.Background(), reviewBatch); err != nil {
			t.Fatal(err)
		}
		if n := parsed(t, s.Store, likePath); !strings.Contains(n.Body, "Look at the provider") {
			t.Fatalf("the note like it does not have it:\n%s", n.Body)
		}
		if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteKept || n.Path != likePath {
			t.Errorf("what came of the note = %+v", n)
		}
	})
	for name, keep := range map[string]bool{"turned down with it in the brain, which the reviewer keeps": true, "turned down with it in the brain, which the reviewer drops": false} {
		t.Run(name, func(t *testing.T) {
			s, state, _ := withDefects(t, "OPS")
			task := ends(t, s, learnedReport(sentIsQueued, agreeSent))
			p, _ := pendingOne(t, s)
			putNote(t, s.Store, likePath, like)
			if _, err := s.Decide(context.Background(), p.ID, nil, false); err != nil {
				t.Fatal(err)
			}
			waits, it := pendingOne(t, s)
			if n := learnedOf(t, s, task.ID)["sent-is-queued"]; it.Path != likePath || n.Outcome != store.NoteWaiting || n.Reason != store.WaitsChange || n.Path != likePath || n.Proposal != waits.ID {
				t.Fatalf("what waits %+v, and what came of the note %+v", it, n)
			}
			say(t, state, "review", map[string]any{"verdicts": []map[string]any{{"n": 1, "keep": keep, "reason": "trivial", "why": "log.go does so"}}})
			if _, err := s.ReviewWaiting(context.Background(), reviewBatch); err != nil {
				t.Fatal(err)
			}
			want := map[bool]string{true: store.NoteKept, false: store.NoteDropped}[keep]
			if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != want || n.Path != likePath || n.Proposal != "" {
				t.Errorf("what came of the note = %+v", n)
			}
			if n := parsed(t, s.Store, likePath); strings.Contains(n.Body, "Look at the provider") != keep {
				t.Errorf("the note like it:\n%s", n.Body)
			}
		})
	}
	t.Run("turned down once it is gone", func(t *testing.T) {
		s, state, _ := withDefects(t, "OPS")
		putNote(t, s.Store, likePath, like)
		task := ends(t, s, learnedReport(sentIsQueued, agreeSent))
		p, it := pendingOne(t, s)
		if it.Kind != store.ItemIssue || it.Path != likePath {
			t.Fatalf("what waits: %+v", it)
		}
		if err := (memory.Brain{Store: s.Store}).Remove(likePath, "a computer"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Decide(context.Background(), p.ID, nil, false); err != nil {
			t.Fatal(err)
		}
		say(t, state, "review", map[string]any{"verdicts": []map[string]any{{"n": 1, "keep": true, "why": "log.go does so"}}})
		if _, err := s.ReviewWaiting(context.Background(), reviewBatch); err != nil {
			t.Fatal(err)
		}
		if n := learnedOf(t, s, task.ID)["sent-is-queued"]; !inBrain(s, likePath) || n.Outcome != store.NoteKept || n.Path != likePath {
			t.Errorf("what came of the note = %+v", n)
		}
	})
	t.Run("a defect", func(t *testing.T) {
		s, state, _ := withDefects(t, "OPS")
		task := ends(t, s, learnedReport(sentPlain, ""))
		putNote(t, s.Store, likePath, like)
		say(t, state, "review", map[string]any{"verdicts": []map[string]any{{"n": 1, "keep": false, "reason": "defecto", "why": "log.go does so", "issue": map[string]string{"title": reviewTitle, "body": "x"}}}})
		if _, err := s.ReviewWaiting(context.Background(), reviewBatch); err != nil {
			t.Fatal(err)
		}
		p, it := pendingOne(t, s)
		if n := learnedOf(t, s, task.ID)["sent-is-queued"]; it.Kind != store.ItemIssue || n.Outcome != store.NoteWaiting || n.Reason != memory.Defect || n.Proposal != p.ID {
			t.Fatalf("the issue %+v, and what came of the note %+v", it, n)
		}
		if _, err := s.Decide(context.Background(), p.ID, []int{1}, false); err != nil {
			t.Fatal(err)
		}
		if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteAccepted || n.Path != likePath {
			t.Errorf("what came of the note once approved = %+v", n)
		}
	})
}

// lessonOn is a lesson with a note of its own, on a defect of file.
func lessonOn(name, description, file, title, body string) string {
	data, _ := json.Marshal(memory.Lesson{Name: name, Description: description, Kind: "pitfall", Body: description + ".",
		Sources: []string{"file:api/" + file}, Defect: &memory.Fix{Title: title, Body: body}})
	return string(data)
}

func TestTwoDefectsWithTitlesAlikeInTwoNotesAreTwoIssues(t *testing.T) {
	const drops = "It takes --dry-run and ignores it. It should fail on a flag it does not read."
	for _, c := range []struct {
		name          string
		first, second string
		title         string
		one           bool
	}{
		{"their titles name the files", lessonOn("release-flags", "Publishing takes options in the environment", "release.sh", "release.sh accepts flags and drops them", drops),
			lessonOn("deploy-options", "Rolling out reads a config", "deploy.sh", "deploy.sh accepts flags and drops them", drops), "deploy.sh accepts flags and drops them", false},
		{"only their notes do", lessonOn("release-flags", "Publishing takes options in the environment", "release.sh", "The release accepts flags and drops them", drops),
			lessonOn("deploy-options", "Rolling out reads a config", "deploy.sh", "The deploy accepts flags and drops them", drops), "The deploy accepts flags and drops them", false},
		{"they are one, in the same file", lessonOn("release-flags", "Publishing takes options in the environment", "release.sh", "The release accepts flags and drops them", drops),
			lessonOn("silent-options", "Nothing says that a dry run was not one", "release.sh", "The release drops the flags it accepts", drops), "", true},
	} {
		for _, decide := range []string{"waits", "approved", "turned down"} {
			t.Run(c.name+", the first "+decide, func(t *testing.T) {
				s, _, _ := withDefects(t, "OPS")
				ends(t, s, learnedReport(c.first, ""))
				p, _ := pendingOne(t, s)
				if decide != "waits" {
					var picked []int
					if decide == "approved" {
						picked = []int{1}
					}
					if _, err := s.Decide(context.Background(), p.ID, picked, false); err != nil {
						t.Fatal(err)
					}
				}
				task := ends(t, s, learnedReport(c.second, ""))
				var found *store.Item
				for _, o := range waitingIssues(t, s) {
					if o.ID != p.ID {
						found = &o.Items[0]
					}
				}
				if c.one {
					if found != nil {
						t.Errorf("the same defect was proposed again: %+v", found)
					}
					return
				}
				if found == nil || found.Title != c.title || !strings.Contains(found.Note, "name: deploy-options") {
					t.Fatalf("the second defect's issue = %+v", found)
				}
				if n := learnedOf(t, s, task.ID)["deploy-options"]; n.Outcome != store.NoteWaiting || n.Reason != memory.Defect || inBrain(s, "projects/api/deploy-options.md") {
					t.Errorf("what came of the second note = %+v", n)
				}
			})
		}
	}
	t.Run("in one note", func(t *testing.T) {
		s, _, _ := withDefects(t, "OPS")
		putNote(t, s.Store, logPath, logNote)
		ends(t, s, learnedReport(updates("release.sh ignores --dry-run.", "release.sh accepts flags and drops them"), ""))
		ends(t, s, learnedReport(updates("deploy.sh ignores --force.", "deploy.sh accepts flags and drops them"), ""))
		if ps := waitingIssues(t, s); len(ps) != 2 {
			t.Errorf("the issues of two files with one note = %+v", ps)
		}
	})
}

func TestANoteWithAnIssueThatGoesIntoAnotherRepeatsNoneOfItsList(t *testing.T) {
	const (
		list   = "Before a release:\n- The log rotates daily.\n- The queue keeps a day."
		queued = "- Sent means queued."
	)
	lesson := func(name, description string, defect *memory.Fix) string {
		data, _ := json.Marshal(memory.Lesson{Name: name, Description: description, Kind: "pitfall", Body: list + "\n" + queued, Sources: []string{"file:api/log.go"}, Defect: defect})
		return string(data)
	}
	fix := &memory.Fix{Title: logTitle, Body: "log.go writes sent when it queues it."}
	in := strings.Replace(logNote, "The log rotates daily.", list, 1)
	approve := func(t *testing.T, s *Strange) {
		t.Helper()
		p, it := pendingOne(t, s)
		if it.Kind != store.ItemIssue || it.Path != "" && strings.Count(it.Note, "keeps a day") != 1 {
			t.Errorf("the issue proposed: %+v", it)
		}
		if _, err := s.Decide(context.Background(), p.ID, []int{1}, false); err != nil {
			t.Fatal(err)
		}
		if n := parsed(t, s.Store, logPath); !strings.HasPrefix(strings.TrimSpace(n.Body), list+"\n"+queued+"\n\nOnce OPS-1") || strings.Count(n.Body, "keeps a day") != 1 {
			t.Errorf("the note:\n%s", n.Body)
		}
	}
	for name, l := range map[string]string{"of its name": lesson("log-notes", "What the log of the messages says", fix), "like it": lesson("notes-of-the-log", "What the log of the messages says", fix)} {
		t.Run(name, func(t *testing.T) {
			s, _, _ := withDefects(t, "OPS")
			putNote(t, s.Store, logPath, in)
			ends(t, s, learnedReport(l, ""))
			approve(t, s)
		})
		t.Run(name+", written while it waited", func(t *testing.T) {
			s, _, _ := withDefects(t, "OPS")
			ends(t, s, learnedReport(l, ""))
			putNote(t, s.Store, logPath, in)
			approve(t, s)
		})
	}
	t.Run("whose defect the reviewer found", func(t *testing.T) {
		s, state, _ := withDefects(t, "OPS")
		ends(t, s, learnedReport(lesson("notes-of-the-log", "What the log of the messages says", nil), ""))
		putNote(t, s.Store, logPath, in)
		say(t, state, "review", map[string]any{"verdicts": []map[string]any{{"n": 1, "keep": false, "reason": "defecto", "why": "log.go does so", "issue": map[string]string{"title": reviewTitle, "body": "x"}}}})
		if _, err := s.ReviewWaiting(context.Background(), reviewBatch); err != nil {
			t.Fatal(err)
		}
		approve(t, s)
	})
}

func TestTwoIssuesThatAddToOneListLeaveItOnce(t *testing.T) {
	const list = "Before a release:\n- The log rotates daily.\n- The queue keeps a day."
	content := strings.Replace(logNote, "The log rotates daily.", list, 1)
	adds := func(item, title string) string {
		data, _ := json.Marshal(memory.Lesson{Name: "log-notes", Description: "What the log of the messages says", Kind: "pitfall", Body: list + "\n" + item,
			Sources: []string{"file:api/log.go"}, Action: memory.Update, Target: logPath, Defect: &memory.Fix{Title: title, Body: item}})
		return string(data)
	}
	const queued, twice = "- Sent means queued.", "- Count by id."
	s, _, _ := withDefects(t, "OPS")
	putNote(t, s.Store, logPath, content)
	ends(t, s, learnedReport(adds(queued, logTitle), ""))
	ends(t, s, learnedReport(adds(twice, dupTitle), ""))
	for _, p := range slices.Backward(waitingIssues(t, s)) {
		if _, err := s.Decide(context.Background(), p.ID, []int{1}, false); err != nil {
			t.Fatal(err)
		}
	}
	if n := parsed(t, s.Store, logPath); !strings.HasPrefix(strings.TrimSpace(n.Body), list+"\n"+queued+"\n"+twice+"\n\nOnce OPS-1") || strings.Count(n.Body, "keeps a day") != 1 {
		t.Errorf("the note:\n%s", n.Body)
	}
}

func TestADefectIsKnownByItsFilesHoweverItIsTold(t *testing.T) {
	const near = "The log says a message is sent before it is sent"
	lesson := func(name, description, body, action, target, title, told string, files ...string) string {
		data, _ := json.Marshal(memory.Lesson{Name: name, Description: description, Kind: "pitfall", Body: body, Sources: files, Action: action, Target: target,
			Defect: &memory.Fix{Title: title, Body: told}})
		return string(data)
	}
	// The link of the first is to no note of the brain, so its issue goes with no note.
	noNote := lesson("sent-is-queued", "A message marked sent was only queued", "See [[the-queue]].", "", "", sentTitle, "The line is written when it goes in the queue.", "file:api/log.go")
	own := lesson("count-by-provider", "The provider alone has the total of the day", "Ask it for the total.", "", "", near, "Counting lines gives more than what went out.", "file:api/log.go")
	inBrainNote := lesson("log-notes", "What the log of the messages says", "The log rotates daily.", memory.None, logPath, near, "Whoever reads it thinks it went out.", "file:api/queue.go")
	elsewhere := lesson("count-by-provider", "The provider alone has the total of the day", "Ask it for the total.", "", "", near, "Counting lines gives more than what went out.", "file:api/other.go")
	for _, c := range []struct {
		name, first, second string
		note                bool
		again               bool
	}{
		{"whose issue goes with no note", noNote, own, false, false},
		{"whose second issue goes with no note", own, noNote, false, false},
		{"on which the brain has a note", own, inBrainNote, true, false},
		{"on which the brain had a note", inBrainNote, own, true, false},
		{"in another file", noNote, elsewhere, false, true},
	} {
		for _, decide := range []string{"waits", "approved", "turned down"} {
			t.Run(c.name+", the first "+decide, func(t *testing.T) {
				s, _, _ := withDefects(t, "OPS")
				if c.note {
					putNote(t, s.Store, logPath, logNote)
				}
				ends(t, s, learnedReport(c.first, ""))
				p, it := pendingOne(t, s)
				if it.Kind != store.ItemIssue || len(it.Files) == 0 || (it.Note == "") != (c.first == noNote) {
					t.Fatalf("the first issue: %+v", it)
				}
				if decide != "waits" {
					if _, err := s.Decide(context.Background(), p.ID, map[string][]int{"approved": {1}}[decide], false); err != nil {
						t.Fatal(err)
					}
				}
				ends(t, s, learnedReport(c.second, ""))
				var wait []store.Item
				for _, o := range waitingIssues(t, s) {
					wait = append(wait, o.Items...)
				}
				if again := len(wait) > 1 || len(wait) == 1 && decide != "waits"; again != c.again {
					t.Errorf("proposed again: %v, want %v", again, c.again)
				}
				// The one that waited is there still, with the note either task learned.
				if decide == "waits" && !slices.ContainsFunc(wait, func(o store.Item) bool { return o.Title == it.Title && (o.Note != "" || c.again) }) {
					t.Errorf("the first issue no longer waits, or has no note: %+v", wait)
				}
			})
		}
	}
	t.Run("on which its reviewer says the brain has a note", func(t *testing.T) {
		s, _, _ := withDefects(t, "OPS")
		content := strings.NewReplacer("log-notes", "messages-sent", "What the log of the messages says", "A message marked sent was only queued").Replace(logNote)
		putNote(t, s.Store, "projects/api/messages-sent.md", content)
		ends(t, s, learnedReport(own, ""))
		p, _ := pendingOne(t, s)
		if _, err := s.Decide(context.Background(), p.ID, nil, false); err != nil {
			t.Fatal(err)
		}
		again := lesson("sent-is-queued", "A message marked sent was only queued", "Look at the queue.", "", "", sentTitle, "The line is written when it goes in the queue.", "file:api/queue.go")
		ends(t, s, learnedReport(again, `{"name":"sent-is-queued","keep":false,"reason":"ya-en-cerebro","why":"messages-sent says it."}`))
		if ps := waitingIssues(t, s); len(ps) != 0 {
			t.Errorf("the issue turned down was proposed again: %+v", ps)
		}
	})
}

func TestADefectOnANoteThatCitesMoreFilesIsProposedOnce(t *testing.T) {
	const about = "What the log of the messages says"
	lesson := func(name, description, action, file, told string) string {
		l := memory.Lesson{Name: name, Description: description, Kind: "pitfall", Body: "Look at the provider: " + told, Sources: []string{"file:api/" + file}, Action: action,
			Defect: &memory.Fix{Title: sentTitle, Body: told}}
		if action != "" {
			l.Target = logPath
		}
		data, _ := json.Marshal(l)
		return string(data)
	}
	const written, queued = "The line is written too soon.", "Whoever reads it thinks it went out."
	content := strings.Replace(logNote, "file:api/log.go", "file:api/queue.go", 1)
	for name, c := range map[string][2]string{
		"changes to the note":               {lesson("log-notes", about, memory.Update, "log.go", written), lesson("log-notes", about, memory.Update, "queue.go", queued)},
		"changes to it, the other first":    {lesson("log-notes", about, memory.Update, "queue.go", queued), lesson("log-notes", about, memory.Update, "log.go", written)},
		"a new note of its name":            {lesson("log-notes", about, "", "log.go", written), lesson("log-notes", about, memory.Update, "queue.go", queued)},
		"a new note on its subject":         {lesson("log-says", about, "", "log.go", written), lesson("log-notes", about, memory.Update, "queue.go", queued)},
		"a change, then one on its subject": {lesson("log-notes", about, memory.Update, "queue.go", queued), lesson("log-says", about, "", "log.go", written)},
	} {
		for _, decide := range []string{"waits", "approved", "turned down"} {
			t.Run(name+", the first "+decide, func(t *testing.T) {
				s, _, _ := withDefects(t, "OPS")
				putNote(t, s.Store, logPath, content)
				ends(t, s, learnedReport(c[0], ""))
				p, it := pendingOne(t, s)
				if it.Kind != store.ItemIssue || it.Path != logPath {
					t.Fatalf("the first issue: %+v", it)
				}
				if decide != "waits" {
					if _, err := s.Decide(context.Background(), p.ID, map[string][]int{"approved": {1}}[decide], false); err != nil {
						t.Fatal(err)
					}
				}
				ends(t, s, learnedReport(c[1], ""))
				if ps := waitingIssues(t, s); slices.ContainsFunc(ps, func(o store.Proposal) bool { return o.ID != p.ID }) {
					t.Errorf("the same defect was proposed again: %+v", ps)
				}
			})
		}
	}
}

func TestTwoDefectsOnOneNoteInFilesItDoesNotCiteAreTwoIssues(t *testing.T) {
	const drops = "It takes --dry-run and ignores it. It should fail on a flag it does not read."
	lesson := func(name, action, what string, files ...string) string {
		l := memory.Lesson{Name: name, Description: "What the log of the messages says", Kind: "pitfall", Body: "The log rotates daily.\n\nGive the " + what + " no flags: it ignores them.", Sources: files, Action: action,
			Defect: &memory.Fix{Title: "The " + what + " accepts flags and drops them", Body: drops}}
		if action != "" {
			l.Target = logPath
		}
		data, _ := json.Marshal(l)
		return string(data)
	}
	const log, release, deploy = "file:api/log.go", "file:api/release.sh", "file:api/deploy.sh"
	for name, c := range map[string][2]string{
		"changes to the note":                      {lesson("log-notes", memory.Update, "release", release), lesson("log-notes", memory.Update, "deploy", deploy)},
		"changes that say what the note cites too": {lesson("log-notes", memory.Update, "release", log, release), lesson("log-notes", memory.Update, "deploy", log, deploy)},
		"new notes on its subject":                 {lesson("log-release", "", "release", release), lesson("log-deploy", "", "deploy", deploy)},
		"notes the brain has already":              {lesson("log-notes", memory.Update, "release", release), lesson("log-notes", memory.None, "deploy", deploy)},
	} {
		for _, decide := range []string{"waits", "approved", "turned down"} {
			if name == "notes the brain has already" && decide == "approved" {
				continue // Such a note has an issue by then, which is not proposed another.
			}
			t.Run(name+", the first "+decide, func(t *testing.T) {
				s, _, _ := withDefects(t, "OPS")
				putNote(t, s.Store, logPath, logNote)
				ends(t, s, learnedReport(c[0], ""))
				p, it := pendingOne(t, s)
				if it.Kind != store.ItemIssue || it.Path != logPath {
					t.Fatalf("the first issue: %+v", it)
				}
				if decide != "waits" {
					if _, err := s.Decide(context.Background(), p.ID, map[string][]int{"approved": {1}}[decide], false); err != nil {
						t.Fatal(err)
					}
				}
				ends(t, s, learnedReport(c[1], ""))
				if ps := waitingIssues(t, s); !slices.ContainsFunc(ps, func(o store.Proposal) bool { return o.ID != p.ID && strings.Contains(o.Items[0].Title, "deploy") }) {
					t.Errorf("the second defect has no issue: %+v", ps)
				}
			})
		}
	}
}

func TestADefectTheReviewerFindsIsInTheFilesOfTheNoteItGoesInto(t *testing.T) {
	lesson := func(name, action, file string, defect *memory.Fix) string {
		l := memory.Lesson{Name: name, Description: "What the log of the messages says", Kind: "pitfall", Body: "The log rotates daily.\n\nLook at the provider.", Sources: []string{"file:api/" + file}, Action: action, Defect: defect}
		if action != "" {
			l.Target = logPath
		}
		data, _ := json.Marshal(l)
		return string(data)
	}
	for _, approve := range []bool{true, false} {
		t.Run(map[bool]string{true: "approved", false: "waits"}[approve], func(t *testing.T) {
			s, state, _ := withDefects(t, "OPS")
			ends(t, s, learnedReport(lesson("log-says", "", "log.go", nil), ""))
			putNote(t, s.Store, logPath, strings.Replace(logNote, "file:api/log.go", "file:api/queue.go", 1))
			say(t, state, "review", map[string]any{"verdicts": []map[string]any{{"n": 1, "keep": false, "reason": "defecto", "why": "log.go does so", "issue": map[string]string{"title": reviewTitle, "body": "It is marked too soon."}}}})
			if _, err := s.ReviewWaiting(context.Background(), reviewBatch); err != nil {
				t.Fatal(err)
			}
			p, it := pendingOne(t, s)
			if it.Kind != store.ItemIssue || it.Path != logPath {
				t.Fatalf("the issue proposed: %+v", it)
			}
			if approve {
				if _, err := s.Decide(context.Background(), p.ID, []int{1}, false); err != nil {
					t.Fatal(err)
				}
			}
			ends(t, s, learnedReport(lesson("log-notes", memory.Update, "queue.go", &memory.Fix{Title: reviewTitle, Body: "Whoever reads it thinks it went out."}), ""))
			if ps := waitingIssues(t, s); slices.ContainsFunc(ps, func(o store.Proposal) bool { return o.ID != p.ID }) {
				t.Errorf("the same defect was proposed again: %+v", ps)
			}
		})
	}
}

func TestTwoDefectsAreOneOrTwo(t *testing.T) {
	const title = "The worker stops without closing the queue"
	exits, sends := "It calls os.Exit where it should return.", "Whoever runs it loses what queue.Push had not written, or mail.send."
	for _, c := range []struct {
		name string
		a, b defect
		same bool
	}{
		{"told with other functions, in the same note", defect{Path: "a.md", Title: title, Body: exits}, defect{Path: "a.md", Title: title, Body: sends}, true},
		{"told with other functions, in two notes", defect{Path: "a.md", Title: title, Body: exits}, defect{Path: "b.md", Title: title, Body: sends}, true},
		{"the files of one are known", defect{Path: "a.md", Title: title, Body: exits, Files: []string{"worker.go"}}, defect{Path: "a.md", Title: title, Body: sends}, true},
		{"a title with a function and a known file", defect{Path: "a.md", Title: title + " with os.exit", Body: exits}, defect{Path: "a.md", Title: title, Body: sends, Files: []string{"worker.go"}}, true},
		{"alike, their bodies on the same file", defect{Path: "a.md", Title: title, Body: "See api/worker.go."}, defect{Path: "b.md", Title: title + " first", Body: "It is worker.go that does."}, true},
		{"alike, with nothing more in common", defect{Path: "a.md", Title: title, Body: exits}, defect{Path: "b.md", Title: title + " first", Body: sends}, false},
		{"found in other files", defect{Path: "a.md", Title: title, Files: []string{"worker.go"}}, defect{Path: "a.md", Title: title, Files: []string{"cron.go"}}, false},
		{"in other files, on a note that cites a third", defect{Path: "a.md", Title: title, Files: []string{"worker.go"}, Cited: []string{"log.go"}}, defect{Path: "a.md", Title: title + " first", Files: []string{"cron.go"}, Cited: []string{"log.go"}}, false},
		{"one in the file the note cites", defect{Path: "a.md", Title: title, Files: []string{"log.go"}, Cited: []string{"log.go"}}, defect{Path: "a.md", Title: title + " first", Files: []string{"cron.go"}, Cited: []string{"log.go"}}, true},
		{"in other files, on a note that cites one for the other", defect{Path: "a.md", Title: title, Files: []string{"worker.go"}, Cited: []string{"log.go"}}, defect{Path: "a.md", Title: title + " first", Files: []string{"cron.go"}, Cited: []string{"log.go", "worker.go"}}, false},
		{"the same title, on a note that cites one for the other", defect{Path: "a.md", Title: title, Files: []string{"worker.go"}}, defect{Path: "a.md", Title: title, Files: []string{"cron.go"}, Cited: []string{"worker.go"}}, true},
	} {
		if c.a.same(c.b) != c.same || c.b.same(c.a) != c.same {
			t.Errorf("%s: want the same %v", c.name, c.same)
		}
	}
}

func TestANoteOfTheBrainThatCannotBeReadIsNotWrittenOver(t *testing.T) {
	const broken = "---\nname: [sent-is-queued\n---\n\nThe user's own words.\n"
	for name, before := range map[string]bool{"broken when the task learns": true, "broken while the issue waits": false} {
		for _, approve := range []bool{true, false} {
			t.Run(name+map[bool]string{true: ", approved", false: ", turned down"}[approve], func(t *testing.T) {
				s, state, created := withDefects(t, "OPS")
				if before {
					putNote(t, s.Store, sentPath, broken)
				}
				task := ends(t, s, learnedReport(sentIsQueued, agreeSent))
				p, it := pendingOne(t, s)
				if it.Kind != store.ItemIssue || it.Path != "" || !strings.Contains(it.Note, "Look at the provider") {
					t.Fatalf("the issue proposed: %+v", it)
				}
				if !before {
					putNote(t, s.Store, sentPath, broken)
				}
				var picked []int
				if approve {
					picked = []int{1}
				}
				got, err := s.Decide(context.Background(), p.ID, picked, false)
				if err != nil {
					t.Fatal(err)
				}
				if approve && (len(*created) != 1 || !strings.Contains(got.Items[0].Outcome, "its note was not written: "+sentPath+" already exists")) {
					t.Errorf("approving it: %+v, issues %v", got.Items, *created)
				}
				if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteWaiting {
					t.Errorf("what came of the note = %+v", n)
				}
				say(t, state, "review", map[string]any{"verdicts": []map[string]any{{"n": 1, "keep": true, "why": "log.go does so"}}})
				if _, err := s.ReviewWaiting(context.Background(), reviewBatch); err != nil {
					t.Fatal(err)
				}
				if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteDropped || n.Reason != store.FailsChecks {
					t.Errorf("what came of the note once reviewed = %+v", n)
				}
				if f, err := s.Store.BrainFile(sentPath); err != nil || string(f.Content) != broken {
					t.Errorf("the note that cannot be read is now %q, %v", f.Content, err)
				}
			})
		}
	}
}

func TestANoteKeptUntilItsIssueClosesKeepsItWhenAnotherTaskLearnsIt(t *testing.T) {
	approved := func(t *testing.T) (*Strange, string, string) {
		t.Helper()
		s, state, _ := withDefects(t, "OPS")
		ends(t, s, learnedReport(sentIsQueued, ""))
		p, _ := pendingOne(t, s)
		if _, err := s.Decide(context.Background(), p.ID, []int{1}, false); err != nil {
			t.Fatal(err)
		}
		f, err := s.Store.BrainFile(sentPath)
		if err != nil || !strings.Contains(string(f.Content), "linear:OPS-1") {
			t.Fatalf("the note of the issue = %s, %v", f.Content, err)
		}
		return s, state, string(f.Content)
	}
	stays := func(t *testing.T, s *Strange, line string) string {
		t.Helper()
		n := parsed(t, s.Store, sentPath)
		if !slices.Contains(n.Sources, "linear:OPS-1") || strings.Count(n.Body, "OPS-1") != 1 || !strings.Contains(n.Body, line) {
			t.Errorf("the note is no longer kept until its issue closes: %v\n%s", n.Sources, n.Body)
		}
		ends(t, s, learnedReport(sentIsQueued, agreeSent))
		ps, _ := s.Store.Proposals("", true, 10)
		for _, p := range ps {
			if len(p.Items) > 0 && p.Items[0].Kind == store.ItemIssue {
				t.Errorf("the defect is proposed again while its issue is open: %+v", p)
			}
		}
		return n.Body
	}
	t.Run("that says the same", func(t *testing.T) {
		s, _, was := approved(t)
		task := ends(t, s, learnedReport(sentIsQueued, agreeSent))
		if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
			t.Errorf("a note the brain has waits: %+v", ps)
		}
		if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteDropped || n.Reason != inBrainAlready {
			t.Errorf("what came of it = %+v", n)
		}
		if f, _ := s.Store.BrainFile(sentPath); string(f.Content) != was {
			t.Errorf("the note changed:\n%s", f.Content)
		}
		stays(t, s, issueLine("OPS-1", true, false))
	})
	t.Run("that says something else", func(t *testing.T) {
		s, state, _ := approved(t)
		ends(t, s, learnedReport(strings.Replace(sentIsQueued, "Look at the provider for what went out.", "Ask the provider: the log lies.", 1), agreeSent))
		say(t, state, "review", map[string]any{"verdicts": []map[string]any{{"n": 1, "keep": true, "why": "it says it better"}}})
		if _, err := s.ReviewWaiting(context.Background(), reviewBatch); err != nil {
			t.Fatal(err)
		}
		if body := stays(t, s, issueLine("OPS-1", false, false)); !strings.Contains(body, "Ask the provider") {
			t.Errorf("the change was not kept:\n%s", body)
		}
	})
	t.Run("that rewrites it", func(t *testing.T) {
		s, state, _ := approved(t)
		ends(t, s, learnedReport(strings.Replace(sentPlain, `"body":"Look at the provider for what went out."`, `"body":"Look at the provider, and at its bill.","action":"update","target":"`+sentPath+`"`, 1), ""))
		say(t, state, "review", map[string]any{"verdicts": []map[string]any{{"n": 1, "keep": true, "why": "it says more"}}})
		if _, err := s.ReviewWaiting(context.Background(), reviewBatch); err != nil {
			t.Fatal(err)
		}
		if body := stays(t, s, issueLine("OPS-1", false, false)); !strings.Contains(body, "at its bill") {
			t.Errorf("the change was not kept:\n%s", body)
		}
	})
	added := func(t *testing.T, body string) {
		t.Helper()
		if strings.Contains(body, issueLine("OPS-1", true, false)) || !strings.Contains(body, "Look at the provider") || !strings.Contains(body, "The bill counts them too.") {
			t.Errorf("the note goes whole with its issue, with what was added to it:\n%s", body)
		}
	}
	t.Run("that rewrites it with its line", func(t *testing.T) {
		s, _, was := approved(t)
		n, err := note.Parse([]byte(was))
		if err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal(memory.Lesson{Name: "sent-is-queued", Description: n.Description, Kind: "pitfall", Body: "The bill counts them too.\n\n" + n.Body,
			Sources: n.Sources, Action: memory.Update, Target: sentPath})
		ends(t, s, learnedReport(string(data), keepSent))
		added(t, stays(t, s, issueLine("OPS-1", false, false)))
	})
	const like = `{"name":"queued-is-sent","description":"A message marked sent was only queued","kind":"pitfall","body":"The bill counts them too.","sources":["file:api/bill.go"]}`
	t.Run("in a note like it", func(t *testing.T) {
		s, _, _ := approved(t)
		ends(t, s, learnedReport(like, `{"name":"queued-is-sent","keep":true,"why":"bill.go counts them."}`))
		added(t, stays(t, s, issueLine("OPS-1", false, false)))
	})
	t.Run("in a note like it that waited", func(t *testing.T) {
		s, state, _ := withDefects(t, "OPS")
		ends(t, s, learnedReport(like, ""))
		ends(t, s, learnedReport(sentIsQueued, ""))
		ps := waitingIssues(t, s)
		if len(ps) != 1 {
			t.Fatalf("the issues that wait: %+v", ps)
		}
		if _, err := s.Decide(context.Background(), ps[0].ID, []int{1}, false); err != nil {
			t.Fatal(err)
		}
		say(t, state, "review", map[string]any{"verdicts": []map[string]any{{"n": 1, "keep": true, "why": "bill.go counts them"}}})
		if _, err := s.ReviewWaiting(context.Background(), reviewBatch); err != nil {
			t.Fatal(err)
		}
		added(t, stays(t, s, issueLine("OPS-1", false, false)))
	})
}
