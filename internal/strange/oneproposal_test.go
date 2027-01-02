package strange

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/exetest"
	"github.com/17tayyy/kamar/internal/linear"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/store"
)

const (
	retryPlain = `{"name":"retry-budget","description":"Retries share one budget","kind":"pitfall","body":"No loops around a send.","sources":["file:api/retry.go"]}`
	retryPath  = "projects/api/retry-budget.md"
	bareRetry  = `"Checks":[{"title":"A lint that fails on a bare retry","body":"retry.go had it twice. Done when the lint fails on it."}]`
)

// ofAll is the report of a task that learned a note, ran into a defect and says what to turn into a check.
func ofAll(notes string) string {
	return strings.TrimSuffix(learnedReport(notes, ""), "}") + "," + bareRetry + "}"
}

// onlyProposal is the only proposal that waits, with items of these kinds.
func onlyProposal(t *testing.T, s *Strange, kinds ...string) store.Proposal {
	t.Helper()
	ps, err := s.Store.Proposals("", true, 10)
	if err != nil || len(ps) != 1 {
		t.Fatalf("%d proposals wait, not one: %+v, %v", len(ps), ps, err)
	}
	var got []string
	for _, it := range ps[0].Items {
		got = append(got, it.Kind)
	}
	if !slices.Equal(got, kinds) {
		t.Fatalf("the items that wait are %v, not %v", got, kinds)
	}
	return ps[0]
}

func TestATaskHasOneProposalWithItsNotesItsIssuesAndItsChecks(t *testing.T) {
	s, _, created := withDefects(t, "OPS")
	report := ofAll(sentIsQueued + "," + retryPlain)
	task := ends(t, s, report)
	p := onlyProposal(t, s, store.ItemTask, store.ItemIssue, store.ItemNote)
	if p.Task != task.ID || !WaitsForUser(s.Config.Get(), p) || len(*created) != 0 {
		t.Errorf("the proposal of the task: %+v, with the issues %v", p, *created)
	}
	for _, says := range []string{"What task " + task.ID, "an issue for each defect", "with the note that works around it", "checks so that"} {
		if !strings.Contains(p.Why, says) {
			t.Errorf("why does not say %q: %s", says, p.Why)
		}
	}
	for name, reason := range map[string]string{"sent-is-queued": memory.Defect, "retry-budget": store.WaitsUnreviewed} {
		if n := learnedOf(t, s, task.ID)[name]; n.Outcome != store.NoteWaiting || n.Reason != reason || n.Proposal != p.ID {
			t.Errorf("what came of %s = %+v, on proposal %s", name, n, p.ID)
		}
	}

	// It ends again: nothing waits twice, and what waited goes on waiting on its one proposal.
	endsAgain(t, s, task.ID, report)
	again := onlyProposal(t, s, store.ItemTask, store.ItemIssue, store.ItemNote)
	for _, name := range []string{"sent-is-queued", "retry-budget"} {
		if n := learnedOf(t, s, task.ID)[name]; n.Outcome != store.NoteWaiting || n.Proposal != again.ID {
			t.Errorf("what came of %s after ending again = %+v, on proposal %s", name, n, again.ID)
		}
	}
	if old, _ := s.Store.GetProposal(p.ID); again.ID != p.ID && (old.State != store.Superseded || old.ReplacedBy == "") {
		t.Errorf("the proposal before = %+v", old)
	}
}

func TestSeveralIssuesOfATaskAreAllOnItsOneProposal(t *testing.T) {
	s, _, _ := withDefects(t, "OPS")
	other := lessonOn("clock-is-local", "The clock is that of the machine", "clock.go", "Read the clock in UTC", "clock.go reads the local one.")
	task := ends(t, s, learnedReport(sentIsQueued, ""))
	endsAgain(t, s, task.ID, learnedReport(sentIsQueued+","+other, ""))
	p := onlyProposal(t, s, store.ItemIssue, store.ItemIssue)
	if titles := []string{p.Items[0].Title, p.Items[1].Title}; !slices.Contains(titles, "Read the clock in UTC") || titles[0] == titles[1] {
		t.Errorf("the issues that wait: %v", titles)
	}
}

func TestTheReviewerSettlesTheNotesAndLeavesTheRestAsItWaits(t *testing.T) {
	s, state, _ := withDefects(t, "OPS")
	task := ends(t, s, ofAll(sentIsQueued+","+retryPlain))
	was := onlyProposal(t, s, store.ItemTask, store.ItemIssue, store.ItemNote)
	say(t, state, "review", map[string]any{"verdicts": []map[string]any{{"n": 1, "keep": true, "why": "it is worth it"}}})
	if _, err := s.ReviewWaiting(context.Background(), reviewBatch); err != nil {
		t.Fatal(err)
	}
	p := onlyProposal(t, s, store.ItemTask, store.ItemIssue)
	if p.ID != was.ID || p.Items[0].Task != was.Items[0].Task || p.Items[1].Title != was.Items[1].Title {
		t.Errorf("what the user decides changed as the reviewer settled a note: %+v", p)
	}
	if !inBrain(s, retryPath) || inBrain(s, sentPath) {
		t.Error("the reviewer kept other than the note that waited for it")
	}
	if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteWaiting || n.Proposal != p.ID {
		t.Errorf("what came of the note with the issue = %+v", n)
	}
}

func TestAnIssueTheReviewerFindsGoesOnTheProposalOfItsTask(t *testing.T) {
	s, state, _ := withDefects(t, "OPS")
	task := ends(t, s, ofAll(sentPlain+","+retryPlain))
	was := onlyProposal(t, s, store.ItemTask, store.ItemNote, store.ItemNote)
	n := 1 + slices.IndexFunc(was.Items[1:], func(it store.Item) bool { return strings.HasPrefix(it.Task, "sent-is-queued") })
	say(t, state, "review", map[string]any{"verdicts": []map[string]any{
		{"n": n, "keep": false, "reason": "defecto", "why": "log.go does so", "issue": map[string]string{"title": reviewTitle, "body": "log.go marks it when it queues it."}},
		{"n": 3 - n, "keep": true, "why": "it is worth it"}}})
	if _, err := s.ReviewWaiting(context.Background(), reviewBatch); err != nil {
		t.Fatal(err)
	}
	p := onlyProposal(t, s, store.ItemIssue, store.ItemTask)
	if p.Task != task.ID || p.Items[0].Title != reviewTitle || !strings.Contains(p.Items[0].Note, "Look at the provider") {
		t.Errorf("the issue the reviewer found: %+v", p)
	}
	if old, _ := s.Store.GetProposal(was.ID); old.State != store.Superseded || old.ReplacedBy != p.ID {
		t.Errorf("the proposal before = %+v", old)
	}
	learned := learnedOf(t, s, task.ID)
	if n := learned["sent-is-queued"]; n.Outcome != store.NoteWaiting || n.Reason != memory.Defect || n.Proposal != p.ID {
		t.Errorf("what came of the note of the defect = %+v", n)
	}
	if n := learned["retry-budget"]; n.Outcome != store.NoteKept || !inBrain(s, retryPath) {
		t.Errorf("what came of the note judged in the same run = %+v", n)
	}
}

func TestTheUserDecidesTheIssuesAndTheReviewerTheNotesOfOneProposal(t *testing.T) {
	for name, approve := range map[string]bool{"the issue approved": true, "all turned down": false} {
		t.Run(name, func(t *testing.T) {
			s, _, created := withDefects(t, "OPS")
			task := ends(t, s, learnedReport(sentIsQueued+","+retryPlain, ""))
			p := onlyProposal(t, s, store.ItemIssue, store.ItemNote)
			var keep []int
			left := 2
			if approve {
				keep, left = []int{1, 2}, 1
			}
			done, err := s.Decide(context.Background(), p.ID, keep, false)
			if err != nil {
				t.Fatal(err)
			}
			if it := done.Items[1]; it.Kept || it.Outcome != "left to the reviewer of the notes" {
				t.Errorf("the note that goes with no issue = %+v", it)
			}
			if inBrain(s, retryPath) || inBrain(s, sentPath) != approve || (len(*created) == 1) != approve {
				t.Errorf("what was written, with the issues %v", *created)
			}
			waits := onlyProposal(t, s, slices.Repeat([]string{store.ItemNote}, left)...)
			if WaitsForUser(s.Config.Get(), waits) || waits.Task != task.ID {
				t.Errorf("the notes left to the reviewer: %+v", waits)
			}
			learned := learnedOf(t, s, task.ID)
			if n := learned["retry-budget"]; n.Outcome != store.NoteWaiting || n.Proposal != waits.ID {
				t.Errorf("what came of the note with no issue = %+v, on proposal %s", n, waits.ID)
			}
			if n := learned["sent-is-queued"]; (n.Outcome == store.NoteAccepted) != approve || !approve && n.Proposal != waits.ID {
				t.Errorf("what came of the note of the issue = %+v", n)
			}
		})
	}
}

func TestWithNoReviewerTheUserDecidesTheNotesOfTheOneProposalToo(t *testing.T) {
	s, _, _ := withDefects(t, "OPS")
	cfg := s.Config.Get()
	off := false
	cfg.ReviewNotes = &off
	s.Config = config.Fixed(cfg)
	ends(t, s, learnedReport(sentIsQueued+","+retryPlain, ""))
	p := onlyProposal(t, s, store.ItemIssue, store.ItemNote)
	if !strings.Contains(p.Why, "notes to keep in your brain") {
		t.Errorf("why does not say the notes the user decides: %s", p.Why)
	}
	if _, err := s.Decide(context.Background(), p.ID, []int{1, 2}, false); err != nil {
		t.Fatal(err)
	}
	if !inBrain(s, retryPath) || !inBrain(s, sentPath) {
		t.Error("the notes the user approved are not in the brain")
	}
}

// reportOf is the report of a task that ends with it, with the issues it proposes and the notes its task learned.
func reportOf(notes, issues string) string {
	return strings.TrimSuffix(learnedReport(notes, ""), "}") + `,"ReportOnly":true,"Written":"Found some.","Issues":[` + issues + `]}`
}

func reports(t *testing.T, s *Strange, report string) store.Task {
	t.Helper()
	task, err := s.Store.Add(store.Task{Source: apiSource, Text: "Review production", ReportOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	endsAgain(t, s, task.ID, report)
	return task
}

// titlesOf are the titles of the issues of a proposal, those with a note marked.
func titlesOf(p store.Proposal) []string {
	var out []string
	for _, it := range p.Items {
		if it.Kind == store.ItemIssue && it.Note != "" {
			out = append(out, it.Title+" (with a note)")
		} else if it.Kind == store.ItemIssue {
			out = append(out, it.Title)
		}
	}
	slices.Sort(out)
	return out
}

const (
	rotateLogs  = `{"title":"Rotate the logs","body":"They fill the disk."}`
	expireCache = `{"title":"Expire the cache","body":"It grows without end."}`
	sentReport  = `{"title":"The log says a message is sent before it is sent","body":"log.go marks it too early: seen in production twice.","team":"web","labels":["bug"]}`
	reportTitle = "The log says a message is sent before it is sent"
)

// inTheWordsOfItsReport checks that the issue of sentReport waits on p as the report says it, with the note a task learned.
func inTheWordsOfItsReport(t *testing.T, p store.Proposal) {
	t.Helper()
	i := slices.IndexFunc(p.Items, func(it store.Item) bool { return it.Title == reportTitle })
	if i < 0 {
		t.Fatalf("the issue does not wait as its report says it: %+v", p.Items)
	}
	it := p.Items[i]
	if it.Body != "log.go marks it too early: seen in production twice." || it.Team != "WEB" || !slices.Equal(it.Labels, []string{"bug"}) {
		t.Errorf("the issue lost what its report says: %+v", it)
	}
	if !strings.Contains(it.Note, "Look at the provider") || !slices.Equal(it.Files, []string{"api/log.go"}) || it.Target != p.Task {
		t.Errorf("the issue does not have the note and the files of what task %s learned: %+v", p.Task, it)
	}
}

func TestTheIssuesOfAReportGoOnTheProposalOfWhatItsTaskLearned(t *testing.T) {
	s, _, created := withDefects(t, "OPS")
	// Its note does not pass the checks, so its issue waits with none, as those of a report do.
	broken := strings.Replace(sentIsQueued, `"file:api/log.go"`, `"no source"`, 1)
	report := reportOf(broken, rotateLogs)
	task := reports(t, s, report)
	first := onlyProposal(t, s, store.ItemIssue, store.ItemIssue)
	endsAgain(t, s, task.ID, report)
	p := onlyProposal(t, s, store.ItemIssue, store.ItemIssue)
	if got := titlesOf(p); p.Task != task.ID || !slices.Equal(got, []string{"Rotate the logs", sentTitle}) || len(*created) != 0 {
		t.Errorf("what waits of the task: %v, on %+v", got, p)
	}
	for _, says := range []string{"What task " + task.ID, "the issues of Linear its report proposes", "an issue for each defect"} {
		if !strings.Contains(first.Why, says) {
			t.Errorf("why does not say %q: %s", says, first.Why)
		}
	}

	// Another report takes the place of the one before, and leaves what the task learned.
	endsAgain(t, s, task.ID, reportOf(broken, expireCache))
	if got := titlesOf(onlyProposal(t, s, store.ItemIssue, store.ItemIssue)); !slices.Equal(got, []string{"Expire the cache", sentTitle}) {
		t.Errorf("after another report wait %v", got)
	}
	endsAgain(t, s, task.ID, reportOf(broken, ""))
	if got := titlesOf(onlyProposal(t, s, store.ItemIssue)); !slices.Equal(got, []string{sentTitle}) {
		t.Errorf("after a report with no issues wait %v", got)
	}
}

func TestADefectBothReportedAndLearnedIsOneIssue(t *testing.T) {
	ctx := context.Background()
	both := []string{"Rotate the logs", reportTitle + " (with a note)"}
	t.Run("by the same task", func(t *testing.T) {
		s, _, created := withDefects(t, "OPS")
		task := reports(t, s, reportOf(sentIsQueued, sentReport+","+rotateLogs))
		p := onlyProposal(t, s, store.ItemIssue, store.ItemIssue)
		if got := titlesOf(p); !slices.Equal(got, both) {
			t.Fatalf("the issues that wait: %v", got)
		}
		inTheWordsOfItsReport(t, p)
		endsAgain(t, s, task.ID, reportOf(sentIsQueued, sentReport+","+rotateLogs))
		p = onlyProposal(t, s, store.ItemIssue, store.ItemIssue)
		inTheWordsOfItsReport(t, p)
		if _, err := s.Decide(ctx, p.ID, []int{1, 2}, false); err != nil || len(*created) != 2 {
			t.Fatalf("created %v, %v", *created, err)
		}
		if i := slices.IndexFunc(*created, func(in map[string]any) bool { return in["title"] == reportTitle }); i < 0 || len((*created)[i]["labelIds"].([]any)) != 1 {
			t.Errorf("created without the label its report names: %v", *created)
		}
		if n := parsed(t, s.Store, sentPath); !slices.ContainsFunc(n.Sources, func(src string) bool { return strings.HasPrefix(src, "linear:OPS-") }) {
			t.Errorf("the note is not kept until its issue closes: %v", n.Sources)
		}
		endsAgain(t, s, task.ID, reportOf(sentIsQueued, sentReport))
		if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
			t.Errorf("the issue the user approved is proposed again: %+v", ps)
		}
	})
	t.Run("for a team its report names and Linear lacks", func(t *testing.T) {
		s, _, _ := withDefects(t, "OPS")
		created, _ := linearOf(t, "OPS")
		reports(t, s, reportOf(sentIsQueued, sentReport))
		p, err := s.Decide(ctx, onlyProposal(t, s, store.ItemIssue).ID, []int{1}, false)
		if err == nil {
			p, err = s.WaitAgain(p.ID, nil)
		}
		if err == nil {
			p, err = s.CreateIssues(ctx, p)
		}
		if err != nil || p.Items[0].Team != "WEB" || p.Items[0].Made.Why != store.IssueNoSuchTeam || created() != "" {
			t.Errorf("tried again, it is %+v, with %q created, %v", p.Items, created(), err)
		}
	})
	t.Run("learned once its report waits", func(t *testing.T) {
		s, _, _ := withDefects(t, "OPS")
		task := reports(t, s, reportOf("", sentReport+","+rotateLogs))
		endsAgain(t, s, task.ID, reportOf(sentIsQueued, sentReport+","+rotateLogs))
		p := onlyProposal(t, s, store.ItemIssue, store.ItemIssue)
		if got := titlesOf(p); !slices.Equal(got, both) {
			t.Errorf("the issues that wait: %v", got)
		}
		inTheWordsOfItsReport(t, p)
		if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteWaiting || n.Reason != memory.Defect {
			t.Errorf("what came of the note = %+v", n)
		}
	})
	t.Run("found by the reviewer once its report waits", func(t *testing.T) {
		s, state, _ := withDefects(t, "OPS")
		reports(t, s, reportOf(sentPlain, sentReport+","+rotateLogs))
		say(t, state, "review", map[string]any{"verdicts": []map[string]any{{"n": 1, "keep": false, "reason": "defecto", "why": "log.go does so",
			"issue": map[string]string{"title": sentTitle, "body": "log.go writes sent when it queues it."}}}})
		if _, err := s.ReviewWaiting(ctx, reviewBatch); err != nil {
			t.Fatal(err)
		}
		p := onlyProposal(t, s, store.ItemIssue, store.ItemIssue)
		if got := titlesOf(p); !slices.Equal(got, both) {
			t.Errorf("the issues that wait: %v", got)
		}
		inTheWordsOfItsReport(t, p)
	})
	t.Run("by another task while the issue is open", func(t *testing.T) {
		s, _, _ := withDefects(t, "OPS")
		ends(t, s, learnedReport(sentIsQueued, ""))
		if _, err := s.Decide(ctx, onlyProposal(t, s, store.ItemIssue).ID, []int{1}, false); err != nil {
			t.Fatal(err)
		}
		reports(t, s, reportOf("", sentReport+","+rotateLogs))
		if got := titlesOf(onlyProposal(t, s, store.ItemIssue)); !slices.Equal(got, []string{"Rotate the logs"}) {
			t.Errorf("the issues that wait: %v", got)
		}
	})
	t.Run("by the reports of two tasks", func(t *testing.T) {
		s, _, _ := withDefects(t, "OPS")
		reports(t, s, reportOf("", rotateLogs))
		reports(t, s, reportOf("", rotateLogs))
		onlyProposal(t, s, store.ItemIssue)
	})
}

// reviewer has the reviewer of the notes judge what waits, one note, with a verdict.
func reviewer(t *testing.T, s *Strange, state string, verdict map[string]any) {
	t.Helper()
	verdict["n"] = 1
	say(t, state, "review", map[string]any{"verdicts": []map[string]any{verdict}})
	if _, err := s.ReviewWaiting(context.Background(), reviewBatch); err != nil {
		t.Fatal(err)
	}
}

// aDefect is the verdict of the reviewer of the notes on a note that works around the defect of sentReport.
func aDefect() map[string]any {
	return map[string]any{"keep": false, "reason": "defecto", "why": "log.go does so", "issue": map[string]string{"title": sentTitle, "body": "log.go writes sent when it queues it."}}
}

func TestTheIssueAReportProposedTakesTheNoteAnotherTaskLearns(t *testing.T) {
	ctx := context.Background()
	for how, learns := range map[string]func(t *testing.T, s *Strange, state string) store.Task{
		"as its agent says": func(t *testing.T, s *Strange, _ string) store.Task {
			return ends(t, s, learnedReport(sentIsQueued, ""))
		},
		"as the reviewer finds": func(t *testing.T, s *Strange, state string) store.Task {
			task := ends(t, s, learnedReport(sentPlain, ""))
			reviewer(t, s, state, aDefect())
			return task
		},
	} {
		waits := func(t *testing.T, issues string) (*Strange, *[]map[string]any, store.Task, store.Proposal, store.Task) {
			t.Helper()
			s, state, created := withDefects(t, "OPS")
			first := reports(t, s, reportOf("", issues))
			was := onlyProposal(t, s, slices.Repeat([]string{store.ItemIssue}, strings.Count(issues, `"title"`))...)
			return s, created, first, was, learns(t, s, state)
		}
		t.Run(how+", approved", func(t *testing.T) {
			s, created, first, was, task := waits(t, sentReport+","+rotateLogs)
			of := map[string]store.Proposal{}
			ps, _ := s.Store.Proposals("", true, 10)
			for _, p := range ps {
				of[p.Task] = p
			}
			if len(ps) != 2 || !slices.Equal(titlesOf(of[first.ID]), []string{"Rotate the logs"}) || !slices.Equal(titlesOf(of[task.ID]), []string{reportTitle + " (with a note)"}) {
				t.Fatalf("what waits: %+v", ps)
			}
			if of[first.ID].ID == was.ID {
				t.Error("an item changed its number on the proposal the user may have seen")
			}
			inTheWordsOfItsReport(t, of[task.ID])
			if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteWaiting || n.Reason != memory.Defect || n.Proposal != of[task.ID].ID {
				t.Errorf("what came of the note = %+v", n)
			}
			// The report says it again: it waits already.
			endsAgain(t, s, first.ID, reportOf("", sentReport+","+rotateLogs))
			if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 2 {
				t.Errorf("what waits once the report says it again: %+v", ps)
			}
			if _, err := s.Decide(ctx, of[task.ID].ID, []int{1}, false); err != nil || len(*created) != 1 {
				t.Fatalf("created %v, %v", *created, err)
			}
			if n := parsed(t, s.Store, sentPath); !slices.Contains(n.Sources, "linear:OPS-1") || !strings.Contains(n.Body, issueLine("OPS-1", true, false)) {
				t.Errorf("the note is not kept until its issue closes: %v\n%s", n.Sources, n.Body)
			}
		})
		t.Run(how+", turned down", func(t *testing.T) {
			s, created, _, was, task := waits(t, sentReport)
			p := onlyProposal(t, s, store.ItemIssue)
			if old, _ := s.Store.GetProposal(was.ID); old.State != store.Superseded || old.ReplacedBy != p.ID {
				t.Errorf("the proposal of the report = %+v", old)
			}
			if _, err := s.Decide(ctx, p.ID, nil, false); err != nil || len(*created) != 0 {
				t.Fatalf("created %v, %v", *created, err)
			}
			left := onlyProposal(t, s, store.ItemNote)
			if n := learnedOf(t, s, task.ID)["sent-is-queued"]; WaitsForUser(s.Config.Get(), left) || n.Outcome != store.NoteWaiting || n.Proposal != left.ID || inBrain(s, sentPath) {
				t.Errorf("the note is not left to its reviewer: %+v, on %+v", n, left)
			}
		})
	}
}

// likeSent is a note of the brain on the subject of sentIsQueued.
var likeSent = strings.NewReplacer("log-notes", "messages-sent", "What the log of the messages says", "A message marked sent was only queued").Replace(logNote)

func TestANoteLearnedOnceItsIssueWasApprovedIsKeptUntilItCloses(t *testing.T) {
	// settles has the reviewer approve the note that waits, which it is told is kept until the issue the user approved.
	settles := func(t *testing.T, s *Strange, state string) {
		t.Helper()
		reviewer(t, s, state, map[string]any{"keep": true, "why": "log.go does so"})
		if prompt, _ := promptOf(t, state, "review"); !strings.Contains(prompt, "The user approved the issue that fixes what it works around, OPS-1,") {
			t.Errorf("the reviewer was not told of the issue:\n%s", prompt[strings.Index(prompt, "<change"):])
		}
	}
	const likePath = "projects/api/messages-sent.md"
	for how, c := range map[string]struct {
		brain, path string
		learns      func(t *testing.T, s *Strange, state string)
	}{
		"judged worth keeping": {"", sentPath, func(t *testing.T, s *Strange, _ string) { ends(t, s, learnedReport(sentIsQueued, agreeSent)) }},
		"judged later": {"", sentPath, func(t *testing.T, s *Strange, state string) {
			ends(t, s, learnedReport(sentIsQueued, ""))
			settles(t, s, state)
		}},
		"a defect the reviewer finds": {"", sentPath, func(t *testing.T, s *Strange, state string) {
			ends(t, s, learnedReport(sentPlain, ""))
			reviewer(t, s, state, aDefect())
		}},
		"in a note like it": {likeSent, likePath, func(t *testing.T, s *Strange, _ string) { ends(t, s, learnedReport(sentIsQueued, agreeSent)) }},
		"in a note like it, a defect the reviewer finds": {likeSent, likePath, func(t *testing.T, s *Strange, state string) {
			ends(t, s, learnedReport(sentPlain, ""))
			reviewer(t, s, state, aDefect())
		}},
		"in the note its reviewer says the brain has": {likeSent, likePath, func(t *testing.T, s *Strange, state string) {
			task := ends(t, s, learnedReport(sentIsQueued, `{"name":"sent-is-queued","keep":false,"reason":"ya-en-cerebro","why":"messages-sent says it."}`))
			if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteWaiting || n.Reason != store.WaitsChange || n.Path != likePath {
				t.Errorf("what came of the note = %+v", n)
			}
			settles(t, s, state)
			if n := parsed(t, s.Store, likePath); strings.Contains(n.Body, "Look at the provider") {
				t.Errorf("the note says what the brain had already:\n%s", n.Body)
			}
		}},
		"in a note like it that came while it waited": {"", likePath, func(t *testing.T, s *Strange, state string) {
			ends(t, s, learnedReport(sentIsQueued, ""))
			if p := onlyProposal(t, s, store.ItemNote); !strings.Contains(p.Items[0].Note, issueLine("OPS-1", true, false)) {
				t.Errorf("the note that waits = %s", p.Items[0].Note)
			}
			putNote(t, s.Store, likePath, likeSent)
			settles(t, s, state)
			if n := parsed(t, s.Store, likePath); !strings.Contains(n.Body, "The log rotates daily.") || !strings.Contains(n.Body, "Look at the provider") {
				t.Errorf("the note lost what it said, or what the task learned:\n%s", n.Body)
			}
		}},
		"in the note of its name": {strings.Replace(logNote, "log-notes", "sent-is-queued", 1), sentPath, func(t *testing.T, s *Strange, state string) {
			ends(t, s, learnedReport(sentIsQueued, ""))
			settles(t, s, state)
			if n := parsed(t, s.Store, sentPath); !strings.Contains(n.Body, "The log rotates daily.") || !strings.Contains(n.Body, "Look at the provider") {
				t.Errorf("the note lost what it said, or what the task learned:\n%s", n.Body)
			}
		}},
		"in the note of the brain it is on": {strings.Replace(logNote, "log-notes", "messages-sent", 1), likePath, func(t *testing.T, s *Strange, state string) {
			ends(t, s, learnedReport(strings.Replace(sentIsQueued, `"body":"Look at the provider for what went out."`, `"body":"Look at the provider for what went out.","action":"none","target":"`+likePath+`"`, 1), ""))
			settles(t, s, state)
		}},
	} {
		t.Run(how, func(t *testing.T) {
			s, state, created := withDefects(t, "OPS")
			if c.brain != "" {
				putNote(t, s.Store, c.path, c.brain)
			}
			reports(t, s, reportOf("", sentReport))
			if _, err := s.Decide(context.Background(), onlyProposal(t, s, store.ItemIssue).ID, []int{1}, false); err != nil || len(*created) != 1 {
				t.Fatalf("created %v, %v", *created, err)
			}
			c.learns(t, s, state)
			kept := func() {
				t.Helper()
				if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
					t.Errorf("an issue the user approved, or its note, still waits: %+v", ps)
				}
				n := parsed(t, s.Store, c.path)
				whole := c.brain == "" && c.path == sentPath
				if !slices.Contains(n.Sources, "linear:OPS-1") || strings.Count(n.Body, issueLine("OPS-1", whole, false)) != 1 || strings.Count(n.Body, "OPS-1") != 1 {
					t.Errorf("the note is not kept until its issue closes: %v\n%s", n.Sources, n.Body)
				}
			}
			kept()
			// Said again while the issue is open, by a report or by another task, it is not proposed again.
			reports(t, s, reportOf("", sentReport))
			ends(t, s, learnedReport(sentIsQueued, `{"name":"sent-is-queued","keep":false,"reason":"ya-en-cerebro","why":"the brain says so."}`))
			kept()

			// Once it closed, and the note went with it, the defect is one to propose.
			if err := (memory.Brain{Store: s.Store}).Remove(c.path, "a computer"); err != nil {
				t.Fatal(err)
			}
			ends(t, s, learnedReport(sentIsQueued, ""))
			if p := onlyProposal(t, s, store.ItemIssue); p.Items[0].Note == "" || strings.Contains(p.Items[0].Note, "OPS-1") {
				t.Errorf("the issue of the defect that came back: %+v", p.Items[0])
			}
		})
	}
}

func TestADefectThatComesBackOnceItsIssueClosedIsProposed(t *testing.T) {
	for name, closed := range map[string]func(t *testing.T, s *Strange, created *[]map[string]any){
		"done":      func(_ *testing.T, _ *Strange, created *[]map[string]any) { (*created)[0]["state"] = "completed" },
		"cancelled": func(_ *testing.T, _ *Strange, created *[]map[string]any) { (*created)[0]["state"] = "canceled" },
		"which Linear cannot say": func(_ *testing.T, s *Strange, _ *[]map[string]any) {
			s.LinearKey = func() (string, error) { return "", nil }
		},
	} {
		for how, learns := range map[string]func(t *testing.T, s *Strange, state string) store.Task{
			"as its agent says": func(t *testing.T, s *Strange, _ string) store.Task {
				return ends(t, s, learnedReport(sentIsQueued, agreeSent))
			},
			"as the reviewer finds": func(t *testing.T, s *Strange, state string) store.Task {
				task := ends(t, s, learnedReport(sentPlain, ""))
				reviewer(t, s, state, aDefect())
				return task
			},
		} {
			t.Run(name+", "+how, func(t *testing.T) {
				s, state, created := withDefects(t, "OPS")
				reports(t, s, reportOf("", sentReport))
				if _, err := s.Decide(context.Background(), onlyProposal(t, s, store.ItemIssue).ID, []int{1}, false); err != nil || len(*created) != 1 {
					t.Fatalf("created %v, %v", *created, err)
				}
				key := s.LinearKey
				closed(t, s, created)
				task := learns(t, s, state)
				p := onlyProposal(t, s, store.ItemIssue)
				if it := p.Items[0]; it.Title != sentTitle || it.Note == "" || strings.Contains(it.Note, "OPS-1") || inBrain(s, sentPath) {
					t.Errorf("the issue of the defect that came back: %+v", it)
				}
				if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteWaiting || n.Reason != memory.Defect || n.Proposal != p.ID {
					t.Errorf("what came of the note = %+v", n)
				}
				s.LinearKey = key
				if _, err := s.Decide(context.Background(), p.ID, []int{1}, false); err != nil || len(*created) != 2 {
					t.Fatalf("created %v, %v", *created, err)
				}
				if n := parsed(t, s.Store, sentPath); !slices.Contains(n.Sources, "linear:OPS-2") || strings.Contains(n.Body, "OPS-1") {
					t.Errorf("the note is not kept until the new issue closes: %v\n%s", n.Sources, n.Body)
				}
				ends(t, s, learnedReport(sentIsQueued, agreeSent))
				if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
					t.Errorf("the defect is proposed again while its issue is open: %+v", ps)
				}
			})
		}
	}
}

func TestADefectWhoseIssueClosesWhileItsNoteWaitsIsProposed(t *testing.T) {
	const likePath = "projects/api/messages-sent.md"
	keeps := func(t *testing.T, s *Strange, state string) {
		reviewer(t, s, state, map[string]any{"keep": true, "why": "log.go does so"})
	}
	for how, c := range map[string]struct {
		brain, verdict, path string
		settles              func(t *testing.T, s *Strange, state string)
	}{
		"approved by the reviewer":                    {"", "", sentPath, keeps},
		"a defect to the reviewer":                    {"", "", sentPath, func(t *testing.T, s *Strange, state string) { reviewer(t, s, state, aDefect()) }},
		"in the note its reviewer says the brain has": {likeSent, `{"name":"sent-is-queued","keep":false,"reason":"ya-en-cerebro","why":"messages-sent says it."}`, likePath, keeps},
		"in a note like it that came while it waited": {"", "", likePath, func(t *testing.T, s *Strange, state string) {
			putNote(t, s.Store, likePath, likeSent)
			keeps(t, s, state)
		}},
		"approved by the user": {"", "", sentPath, func(t *testing.T, s *Strange, _ string) {
			on, off := s.Config, false
			cfg := on.Get()
			cfg.ReviewNotes = &off
			s.Config = config.Fixed(cfg)
			p, err := s.Decide(context.Background(), onlyProposal(t, s, store.ItemNote).ID, []int{1}, false)
			if err != nil || !strings.Contains(p.Items[0].Outcome, "OPS-1 closed while it waited") {
				t.Errorf("what came of the note: %+v, %v", p.Items, err)
			}
			s.Config = on
		}},
	} {
		t.Run(how, func(t *testing.T) {
			s, state, created := withDefects(t, "OPS")
			if c.brain != "" {
				putNote(t, s.Store, c.path, c.brain)
			}
			reports(t, s, reportOf("", sentReport))
			if _, err := s.Decide(context.Background(), onlyProposal(t, s, store.ItemIssue).ID, []int{1}, false); err != nil || len(*created) != 1 {
				t.Fatalf("created %v, %v", *created, err)
			}
			task := ends(t, s, learnedReport(sentIsQueued, c.verdict))
			if p := onlyProposal(t, s, store.ItemNote); !strings.Contains(p.Items[0].Note, "linear:OPS-1") {
				t.Fatalf("the note that waits = %s", p.Items[0].Note)
			}
			(*created)[0]["state"] = "completed"
			c.settles(t, s, state)

			p := onlyProposal(t, s, store.ItemIssue)
			if it := p.Items[0]; p.Task != task.ID || it.Title != reportTitle || it.Note == "" || strings.Contains(it.Note, "OPS-1") {
				t.Errorf("the issue of the defect that came back: %+v", it)
			}
			if f, err := s.Store.BrainFile(c.path); err == nil && (c.path != likePath || string(f.Content) != likeSent) {
				t.Errorf("the note was written with no issue open:\n%s", f.Content)
			}
			if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteWaiting || n.Reason != memory.Defect || n.Proposal != p.ID {
				t.Errorf("what came of the note = %+v", n)
			}
			if _, err := s.Decide(context.Background(), p.ID, []int{1}, false); err != nil || len(*created) != 2 {
				t.Fatalf("created %v, %v", *created, err)
			}
			if n := parsed(t, s.Store, c.path); !slices.Contains(n.Sources, "linear:OPS-2") || strings.Contains(n.Body, "OPS-1") || strings.Count(n.Body, "OPS-2") != 1 {
				t.Errorf("the note is not kept until the new issue closes: %v\n%s", n.Sources, n.Body)
			}
		})
	}
	t.Run("dropped by the reviewer", func(t *testing.T) {
		s, state, created := withDefects(t, "OPS")
		reports(t, s, reportOf("", sentReport))
		if _, err := s.Decide(context.Background(), onlyProposal(t, s, store.ItemIssue).ID, []int{1}, false); err != nil {
			t.Fatal(err)
		}
		ends(t, s, learnedReport(sentIsQueued, ""))
		(*created)[0]["state"] = "completed"
		reviewer(t, s, state, map[string]any{"keep": false, "reason": "obsoleta", "why": "log.go was fixed"})
		if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 || inBrain(s, sentPath) {
			t.Errorf("a defect that is fixed is proposed again: %+v", ps)
		}
	})
}

func TestADefectDecidedWithTheNoteThatWaitedForItsOldIssueIsNotProposedAgain(t *testing.T) {
	ctx := context.Background()
	for how, c := range map[string]struct {
		keep  []int
		until string
	}{
		"its issue and the note approved": {[]int{1, 2}, "OPS-2"},
		"only the note approved":          {[]int{2}, ""},
	} {
		t.Run(how, func(t *testing.T) {
			s, _, created := withDefects(t, "OPS")
			off, cfg := false, s.Config.Get()
			cfg.ReviewNotes = &off
			s.Config = config.Fixed(cfg)
			reports(t, s, reportOf("", sentReport))
			if _, err := s.Decide(ctx, onlyProposal(t, s, store.ItemIssue).ID, []int{1}, false); err != nil || len(*created) != 1 {
				t.Fatalf("created %v, %v", *created, err)
			}
			task := ends(t, s, learnedReport(sentIsQueued, ""))
			onlyProposal(t, s, store.ItemNote)
			// The task learns it again once the issue closed, while the note that was to be kept until then waits.
			(*created)[0]["state"] = "completed"
			endsAgain(t, s, task.ID, learnedReport(sentIsQueued, ""))
			got, err := s.Decide(ctx, onlyProposal(t, s, store.ItemIssue, store.ItemNote).ID, c.keep, false)
			if err != nil || len(*created) != len(c.keep) {
				t.Fatalf("created %v, %v", *created, err)
			}
			if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
				t.Errorf("the defect is proposed again: %+v, after %+v", ps, got.Items)
			}
			n := parsed(t, s.Store, sentPath)
			if until := strings.Join(linearIn(n), ","); until != c.until || strings.Contains(n.Body, "OPS-1") {
				t.Errorf("the note is kept until %q closes:\n%s", until, n.Body)
			}
		})
	}
}

func TestTheNoteOfAClosedIssueIsKeptUntilTheOneItsReportProposesCloses(t *testing.T) {
	ctx := context.Background()
	for how, c := range map[string]struct {
		off   bool
		keep  []int
		until string
	}{
		"both approved by the user":                   {true, []int{1, 2}, "OPS-2"},
		"the note approved by its reviewer":           {false, []int{1}, "OPS-2"},
		"the note approved and the issue turned down": {true, []int{2}, ""},
	} {
		t.Run(how, func(t *testing.T) {
			s, state, created := withDefects(t, "OPS")
			cfg := s.Config.Get()
			on := !c.off
			cfg.ReviewNotes = &on
			s.Config = config.Fixed(cfg)
			reports(t, s, reportOf("", sentReport))
			if _, err := s.Decide(ctx, onlyProposal(t, s, store.ItemIssue).ID, []int{1}, false); err != nil || len(*created) != 1 {
				t.Fatalf("created %v, %v", *created, err)
			}
			// A report says the defect again, with no note, and its task learns the note, kept until the issue that is open.
			reports(t, s, reportOf(sentIsQueued, sentReport))
			p := onlyProposal(t, s, store.ItemIssue, store.ItemNote)
			if p.Items[0].Note != "" || !strings.Contains(p.Items[1].Note, "linear:OPS-1") {
				t.Fatalf("what waits: %+v", p.Items)
			}
			(*created)[0]["state"] = "completed"
			want := 1
			if c.until != "" {
				want = 2
			}
			if got, err := s.Decide(ctx, p.ID, c.keep, false); err != nil || len(*created) != want {
				t.Fatalf("created %v: %+v, %v", *created, got.Items, err)
			}
			if !c.off {
				reviewer(t, s, state, map[string]any{"keep": true, "why": "log.go does so"})
			}
			n := parsed(t, s.Store, sentPath)
			if until := strings.Join(linearIn(n), ","); until != c.until || strings.Contains(n.Body, "OPS-1") ||
				strings.Contains(n.Body, issueLine("OPS-2", true, false)) != (c.until != "") {
				t.Errorf("the note is kept until %q closes:\n%s", until, n.Body)
			}
			// Neither now nor once a task learns it again is the defect proposed: its issue is open, or was turned down.
			ends(t, s, learnedReport(sentIsQueued, `{"name":"sent-is-queued","keep":false,"reason":"ya-en-cerebro","why":"the brain says so."}`))
			if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
				t.Errorf("what waits: %+v", ps)
			}
		})
	}
}

func TestANoteKeptUntilAnIssueClosesWaitsForLinearToSayItIsOpen(t *testing.T) {
	ctx := context.Background()
	keep := map[string]any{"keep": true, "why": "log.go does so", "n": 1}
	// waits is a kamar with the note of an issue approved with no note, which waits, and that Linear cannot be asked of.
	waits := func(t *testing.T, silence func(t *testing.T, s *Strange)) (*Strange, string, *[]map[string]any, store.Proposal) {
		t.Helper()
		s, state, created := withDefects(t, "OPS")
		reports(t, s, reportOf("", sentReport))
		if _, err := s.Decide(ctx, onlyProposal(t, s, store.ItemIssue).ID, []int{1}, false); err != nil || len(*created) != 1 {
			t.Fatalf("created %v, %v", *created, err)
		}
		ends(t, s, learnedReport(sentIsQueued, ""))
		say(t, state, "review", map[string]any{"verdicts": []map[string]any{keep}})
		silence(t, s)
		return s, state, created, onlyProposal(t, s, store.ItemNote)
	}
	written := func(t *testing.T, s *Strange) {
		t.Helper()
		if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
			t.Errorf("what waits: %+v", ps)
		}
		if n := parsed(t, s.Store, sentPath); !slices.Contains(n.Sources, "linear:OPS-1") || !strings.Contains(n.Body, issueLine("OPS-1", true, false)) {
			t.Errorf("the note is not kept until its issue closes: %v\n%s", n.Sources, n.Body)
		}
	}
	key := func() (string, error) { return "lin_key", nil }
	for name, silence := range map[string]func(t *testing.T, s *Strange){
		"with no key": func(_ *testing.T, s *Strange) { s.LinearKey = func() (string, error) { return "", nil } },
		"with Linear failing": func(t *testing.T, _ *Strange) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{"errors":[{"message":"down"}]}`)) }))
			t.Cleanup(srv.Close)
			t.Setenv(linear.EndpointEnv, srv.URL)
		},
	} {
		t.Run(name+", for its reviewer", func(t *testing.T) {
			linearAt := ""
			s, state, created, was := waits(t, func(t *testing.T, s *Strange) {
				linearAt = os.Getenv(linear.EndpointEnv)
				silence(t, s)
			})
			ran := kinds(t, state)
			if n, err := s.ReviewWaiting(ctx, reviewBatch); err != nil || n != 0 || kinds(t, state) != ran {
				t.Errorf("a run went on a note that could not be written: %d looked at, %v", n, err)
			}
			if p := onlyProposal(t, s, store.ItemNote); p.ID != was.ID || p.Items[0].Note != was.Items[0].Note || inBrain(s, sentPath) || len(*created) != 1 {
				t.Errorf("what waits: %+v", p)
			}
			t.Setenv(linear.EndpointEnv, linearAt)
			s.LinearKey = key
			if _, err := s.ReviewWaiting(ctx, reviewBatch); err != nil {
				t.Fatal(err)
			}
			written(t, s)
		})
		t.Run(name+", approved by the user", func(t *testing.T) {
			s, _, created, p := waits(t, silence)
			off, cfg := false, s.Config.Get()
			cfg.ReviewNotes = &off
			s.Config = config.Fixed(cfg)
			if got, err := s.Decide(ctx, p.ID, []int{1}, false); err != nil || got.Items[0].Outcome != "wrote the note "+sentPath || len(*created) != 1 {
				t.Errorf("what came of the note: %+v, %v", got.Items, err)
			}
			written(t, s)
		})
	}
	t.Run("silent as its reviewer answers", func(t *testing.T) {
		asked := 0
		s, _, _, was := waits(t, func(_ *testing.T, s *Strange) {
			s.LinearKey = func() (string, error) {
				if asked++; asked == 2 {
					return "", nil
				}
				return key()
			}
		})
		if _, err := s.ReviewWaiting(ctx, reviewBatch); err != nil || asked != 2 {
			t.Fatalf("asked %d times, %v", asked, err)
		}
		if p := onlyProposal(t, s, store.ItemNote); p.ID != was.ID || inBrain(s, sentPath) {
			t.Errorf("what waits: %+v", p)
		}
		if _, err := s.ReviewWaiting(ctx, reviewBatch); err != nil {
			t.Fatal(err)
		}
		written(t, s)
	})
}

func TestTheIssueOfALearnedDefectGoesToLinearAlone(t *testing.T) {
	for name, c := range map[string]struct {
		repo   config.Repo
		linear bool
	}{
		"a repository with a team":                       {config.Repo{Linear: config.LinearRepo{Team: "OPS"}}, true},
		"one whose issues come from GitHub all the same": {config.Repo{Issues: config.IssuesGitHub, Linear: config.LinearRepo{Team: "OPS"}}, false},
		"one with no team":                               {config.Repo{}, false},
	} {
		t.Run(name, func(t *testing.T) {
			s, _, created := withDefects(t, "OPS")
			cfg := s.Config.Get()
			c.repo.Source, c.repo.Project = apiSource, "acme"
			cfg.Repos = []config.Repo{c.repo}
			s.Config = config.Fixed(cfg)
			onGitHub := fakeGitHub(t, s, false)
			task := ends(t, s, learnedReport(sentIsQueued, agreeSent))
			if !c.linear {
				if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteKept || !strings.Contains(n.Why, "The fix: "+sentTitle) {
					t.Errorf("the note is not judged with the fix in its why: %+v", n)
				}
				if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
					t.Errorf("what waits: %+v", ps)
				}
				return
			}
			p := onlyProposal(t, s, store.ItemIssue)
			got, err := s.Decide(context.Background(), p.ID, []int{1}, false)
			if err != nil || len(*created) != 1 || len(*onGitHub) != 0 || !strings.HasPrefix(got.Items[0].Outcome, "created OPS-1; wrote the note") {
				t.Fatalf("created %v in Linear and %v on GitHub: %+v, %v", *created, *onGitHub, got.Items, err)
			}
			if n := parsed(t, s.Store, sentPath); !slices.Contains(n.Sources, "linear:OPS-1") {
				t.Errorf("the note is not kept until its issue closes: %v", n.Sources)
			}
		})
	}
}

func TestAReportWithIssuesForGitHubKeepsThemOnTheOneProposal(t *testing.T) {
	s, _, created := withDefects(t, "")
	onGitHub := fakeGitHub(t, s, false)
	task := reports(t, s, reportOf(retryPlain, `{"title":"Rotate the logs","body":"They fill the disk."},{"title":"Expire the cache","team":"ops"}`))
	p := onlyProposal(t, s, store.ItemIssue, store.ItemIssue, store.ItemNote)
	if p.Task != task.ID || p.Items[0].Repo != "acme/api" || p.Items[1].Team != "OPS" || p.Items[1].Repo != "" ||
		!strings.Contains(p.Why, "Issues of GitHub (acme/api) and Linear the report of task "+task.ID) || !strings.Contains(p.Why, "acme/api is public") {
		t.Errorf("the proposal = %+v", p)
	}
	if _, err := s.Decide(context.Background(), p.ID, []int{1, 2}, false); err != nil || len(*created) != 1 || len(*onGitHub) != 1 {
		t.Errorf("created %v in Linear and %v on GitHub, %v", *created, *onGitHub, err)
	}
}

func TestAReportFromBeforeItWentOnTheOneProposalLeavesForTheNext(t *testing.T) {
	s, _, _ := withDefects(t, "OPS")
	task := reports(t, s, reportOf("", ""))
	old, err := s.Store.Propose(store.Proposal{Why: "Issues of the report", Items: []store.Item{{Kind: store.ItemIssue, Target: task.ID, Title: "Old"}}})
	if err != nil {
		t.Fatal(err)
	}
	endsAgain(t, s, task.ID, reportOf("", rotateLogs))
	if p := onlyProposal(t, s, store.ItemIssue); p.ID == old.ID || p.Items[0].Title != "Rotate the logs" {
		t.Errorf("what waits = %+v", p)
	}
}

func TestApprovingOnlyWhatTheReviewerSettlesDecidesNothing(t *testing.T) {
	s, _, created := withDefects(t, "OPS")
	ends(t, s, learnedReport(sentIsQueued+","+retryPlain, ""))
	p := onlyProposal(t, s, store.ItemIssue, store.ItemNote)
	if _, err := s.Decide(context.Background(), p.ID, []int{2}, false); err == nil || !strings.Contains(err.Error(), "its reviewer settles") {
		t.Errorf("approving only the reviewer's note: %v", err)
	}
	if again := onlyProposal(t, s, store.ItemIssue, store.ItemNote); again.ID != p.ID || inBrain(s, retryPath) || len(*created) != 0 {
		t.Errorf("what waits after it = %+v", again)
	}
}

// inMidReview has during happen while the reviewer of the notes judges what waits. The reviewer settles it once during
// calls settle, or else after it.
func inMidReview(t *testing.T, s *Strange, during func(settle func())) {
	t.Helper()
	dir := t.TempDir()
	asked, answer := filepath.Join(dir, "asked"), filepath.Join(dir, "answer")
	slow := filepath.Join(dir, "claude")
	script := fmt.Sprintf("#!/bin/sh\ntouch '%s'\nwhile [ ! -f '%s' ]; do sleep 0.02; done\nexec '%s' \"$@\"\n", asked, answer, s.Runner.Binary)
	exetest.Write(t, slow, script)
	was := s.Runner.Binary
	s.Runner.Binary = slow
	done := make(chan error, 1)
	go func() {
		_, err := s.ReviewWaiting(context.Background(), reviewBatch)
		done <- err
	}()
	for i := 0; ; i++ {
		if _, err := os.Stat(asked); err == nil {
			break
		}
		if i == 500 {
			t.Fatal("the reviewer was not asked in ten seconds")
		}
		time.Sleep(20 * time.Millisecond)
	}
	settle := sync.OnceFunc(func() {
		if err := os.WriteFile(answer, nil, 0o644); err != nil {
			t.Error(err)
		}
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	during(settle)
	settle()
	s.Runner.Binary = was
}

func TestANoteJudgedAsTheRestOfItsProposalIsDecidedIsSettledOnce(t *testing.T) {
	kept := map[string]any{"verdicts": []map[string]any{{"n": 1, "keep": true, "why": "it is worth it"}}}
	report := learnedReport(sentIsQueued+","+retryPlain, "")
	settledOnce := func(t *testing.T, s *Strange, task string) {
		t.Helper()
		all, err := s.Store.Proposals("", false, 100)
		if err != nil {
			t.Fatal(err)
		}
		var came []string
		for _, p := range all {
			for _, it := range p.Items {
				if it.Kind != store.ItemNote || !strings.HasPrefix(it.Task, "retry-budget") {
					continue
				}
				if p.State == store.Pending {
					t.Errorf("the note the reviewer kept waits again on proposal %s", p.ID)
				}
				if strings.Contains(it.Outcome, "dropped") {
					t.Errorf("the note the reviewer kept says %q", it.Outcome)
				}
				if it.Kept {
					came = append(came, it.Outcome)
				}
			}
		}
		if len(came) > 1 || !inBrain(s, retryPath) {
			t.Errorf("the note was written as %q", came)
		}
		if n := learnedOf(t, s, task)["retry-budget"]; n.Outcome != store.NoteKept {
			t.Errorf("what came of the note = %+v", n)
		}
	}
	t.Run("the user turns the issue down as the reviewer judges", func(t *testing.T) {
		s, state, _ := withDefects(t, "OPS")
		task := ends(t, s, report)
		p := onlyProposal(t, s, store.ItemIssue, store.ItemNote)
		say(t, state, "review", kept)
		inMidReview(t, s, func(func()) {
			if _, err := s.Decide(context.Background(), p.ID, nil, false); err != nil {
				t.Fatal(err)
			}
		})
		settledOnce(t, s, task.ID)
		if waits := onlyProposal(t, s, store.ItemNote); !strings.HasPrefix(waits.Items[0].Task, "sent-is-queued") {
			t.Errorf("what waits for the reviewer = %+v", waits)
		}
	})
	t.Run("the task ends again as the reviewer judges", func(t *testing.T) {
		s, state, _ := withDefects(t, "OPS")
		task := ends(t, s, report)
		say(t, state, "review", kept)
		inMidReview(t, s, func(func()) { endsAgain(t, s, task.ID, report) })
		settledOnce(t, s, task.ID)
		onlyProposal(t, s, store.ItemIssue)
	})
	t.Run("the reviewer keeps it as Linear creates the issue", func(t *testing.T) {
		s, state, created := withDefects(t, "OPS")
		task := ends(t, s, report)
		p := onlyProposal(t, s, store.ItemIssue, store.ItemNote)
		say(t, state, "review", kept)
		inMidReview(t, s, func(settle func()) {
			s.LinearKey = func() (string, error) {
				settle()
				return "lin_key", nil
			}
			if _, err := s.Decide(context.Background(), p.ID, []int{1}, false); err != nil {
				t.Fatal(err)
			}
		})
		settledOnce(t, s, task.ID)
		if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 || len(*created) != 1 {
			t.Errorf("what waits = %+v, with the issues %v", ps, *created)
		}
	})
}
