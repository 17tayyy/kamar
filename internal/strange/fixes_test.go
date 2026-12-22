package strange

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/store"
)

const (
	sentIsQueued = `{"name":"sent-is-queued","description":"A message marked sent was only queued","kind":"pitfall","body":"Look at the provider for what went out.",` +
		`"sources":["file:api/log.go"],"defect":{"title":"The log says sent before a message is sent","body":"log.go writes sent when it queues it."}}`
	sentPlain   = `{"name":"sent-is-queued","description":"A message marked sent was only queued","kind":"pitfall","body":"Look at the provider for what went out.","sources":["file:api/log.go"]}`
	keepSent    = `{"name":"sent-is-queued","keep":true,"why":"log.go does so."}`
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
		{"its agent says so", sentIsQueued, keepSent, sentTitle},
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
	task := ends(t, s, learnedReport(sentIsQueued, keepSent))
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
	endsAgain(t, s, task.ID, learnedReport(sentIsQueued, keepSent))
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
		keepFlags = `{"name":"release-drops-flags","keep":true,"why":"release.sh reads no flag."}`
		flagsPath = "projects/api/release-drops-flags.md"
	)
	for language, says := range map[string]string{"English": "Delete this note once OPS-", "Spanish": "Esta nota se borra al cerrarse OPS-"} {
		t.Run(language, func(t *testing.T) {
			s, _, created := withDefects(t, "OPS")
			c := s.Config.Get()
			c.Strange.Language = language
			s.Config = config.Fixed(c)
			ends(t, s, learnedReport(sentIsQueued+","+flags, keepSent+","+keepFlags))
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
			task := ends(t, s, learnedReport(sentIsQueued, keepSent))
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
			endsAgain(t, s, task.ID, learnedReport(sentIsQueued, keepSent))
			if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
				t.Errorf("the issue the user turned down was proposed again: %+v", ps)
			}
		})
	}
}

func TestANoteWhoseIssueLinearDoesNotTakeIsLeftToTheReviewer(t *testing.T) {
	s, _, _ := withDefects(t, "OPS")
	ends(t, s, learnedReport(sentIsQueued, keepSent))
	s.LinearKey = nil
	p, _ := pendingOne(t, s)
	got, err := s.Decide(context.Background(), p.ID, []int{1}, false)
	if err != nil || got.Items[0].Outcome != "not created: this kamar has no Linear key" {
		t.Fatalf("items = %+v, %v", got.Items, err)
	}
	if _, it := pendingOne(t, s); it.Kind != store.ItemNote || !it.NoIssue || inBrain(s, sentPath) {
		t.Errorf("what is left to the reviewer: %+v", it)
	}
}

func TestWithNoLinearTeamTheNoteOfADefectIsJudgedWithTheFixInItsWhy(t *testing.T) {
	for name, c := range map[string][3]string{"its agent says so": {sentIsQueued, keepSent, sentTitle}, "the reviewer says so": {sentPlain, defectSent, reviewTitle}} {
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
	if old, _ := s.Store.GetProposal(was.ID); old.State != store.Superseded || !strings.Contains(old.Items[0].Outcome, p.ID) {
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
