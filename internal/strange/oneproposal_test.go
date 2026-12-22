package strange

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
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
	sentReport  = `{"title":"The log says sent before a message is sent","body":"Marked too early: seen in production twice."}`
)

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
	both := []string{"Rotate the logs", sentTitle + " (with a note)"}
	t.Run("by the same task", func(t *testing.T) {
		s, _, created := withDefects(t, "OPS")
		task := reports(t, s, reportOf(sentIsQueued, sentReport+","+rotateLogs))
		p := onlyProposal(t, s, store.ItemIssue, store.ItemIssue)
		if got := titlesOf(p); !slices.Equal(got, both) {
			t.Fatalf("the issues that wait: %v", got)
		}
		if _, err := s.Decide(ctx, p.ID, []int{1, 2}, false); err != nil || len(*created) != 2 {
			t.Fatalf("created %v, %v", *created, err)
		}
		endsAgain(t, s, task.ID, reportOf(sentIsQueued, sentReport))
		if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
			t.Errorf("the issue the user approved is proposed again: %+v", ps)
		}
	})
	t.Run("learned once its report waits", func(t *testing.T) {
		s, _, _ := withDefects(t, "OPS")
		task := reports(t, s, reportOf("", sentReport+","+rotateLogs))
		endsAgain(t, s, task.ID, reportOf(sentIsQueued, sentReport+","+rotateLogs))
		if got := titlesOf(onlyProposal(t, s, store.ItemIssue, store.ItemIssue)); !slices.Equal(got, both) {
			t.Errorf("the issues that wait: %v", got)
		}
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
		if got := titlesOf(onlyProposal(t, s, store.ItemIssue, store.ItemIssue)); !slices.Equal(got, both) {
			t.Errorf("the issues that wait: %v", got)
		}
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
	if err := os.WriteFile(slow, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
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
