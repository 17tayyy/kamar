package strange

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory/check"
	"github.com/17tayyy/kamar/internal/store"
)

// librarianShelf puts on the shelf acme two notes on one subject, a note of state and a note the last check found out
// of date, and has the librarian's agents answer with a merge, a rewrite of the note of state and a fix.
func librarianShelf(t *testing.T, s *Strange, state string) {
	t.Helper()
	for p, c := range map[string]string{"cache-is-redis": cacheNote, "cache-in-redis": cacheAgain, "billing-rollout": stateNote, "queue-limits": reviewNote} {
		putNote(t, s.Store, "projects/acme/"+p+".md", c)
	}
	if err := s.saveBrainCheck(BrainCheck{At: s.clock().UTC(), Notes: 4, Findings: []check.Finding{
		{Note: "projects/acme/queue-limits.md", Severity: check.Stale, Ref: "api/queue.go", Message: "says 200 now"},
	}}); err != nil {
		t.Fatal(err)
	}
	say(t, state, "merge", map[string]string{"verdict": "merge", "keep": "projects/acme/cache-is-redis.md", "note": mergedCache, "summary": "Una sola nota de la caché"})
	say(t, state, "state", map[string]string{"verdict": "rewrite", "note": billingRule, "summary": "Queda la decisión de migrar antes"})
	say(t, state, "fix", map[string]string{"verdict": "fixed", "note": queueFixed, "summary": "Ahora son 200"})
}

func kinds(t *testing.T, state string) string {
	t.Helper()
	data, _ := os.ReadFile(filepath.Join(state, "kinds"))
	return string(data)
}

// promptOf is the prompt of the first run of an agent of a kind.
func promptOf(t *testing.T, state, kind string) (string, string) {
	t.Helper()
	for i, k := range strings.Fields(kinds(t, state)) {
		if k == kind {
			n := strconv.Itoa(i + 1)
			return readFile(t, state, "prompt-"+n), readFile(t, state, "args-"+n)
		}
	}
	t.Fatalf("no %s agent ran: %q", kind, kinds(t, state))
	return "", ""
}

func TestWhatTheReviewerApprovesOfTheLibrarianIsKeptAndItsRunUndoesIt(t *testing.T) {
	s, state := librarianFixture(t, config.Config{})
	librarianShelf(t, s, state)
	before := map[string]string{}
	for _, p := range []string{"cache-is-redis", "cache-in-redis", "billing-rollout", "queue-limits"} {
		f, _ := s.Store.BrainFile("projects/acme/" + p + ".md")
		before[f.Path] = string(f.Content)
	}
	say(t, state, "review", map[string]any{"verdicts": []map[string]any{
		{"n": 1, "keep": true, "why": "queue.go says 200"},
		{"n": 2, "keep": true, "why": "the same subject"},
		{"n": 3, "keep": false, "reason": "falsa", "why": "billing.go reads the old invoices"},
	}})

	run, err := s.Librarian(context.Background(), store.ByHand)
	if err != nil {
		t.Fatal(err)
	}
	k := run.Shelves[0]
	if k.Proposal != "" || k.Fixes+k.Merges+k.States != 0 {
		t.Errorf("the librarian proposed what the reviewer settled: %+v", k)
	}
	if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
		t.Errorf("what the reviewer settled waits for the user: %+v", ps)
	}
	if !slices.Equal(k.Reviewed, []string{"projects/acme/queue-limits.md", "projects/acme/cache-is-redis.md"}) ||
		!slices.Equal(k.Dropped, []string{"projects/acme/billing-rollout.md"}) {
		t.Errorf("the run keeps reviewed %v and dropped %v", k.Reviewed, k.Dropped)
	}
	if f, _ := s.Store.BrainFile("projects/acme/queue-limits.md"); string(f.Content) != queueFixed {
		t.Errorf("the fix was not written:\n%s", f.Content)
	}
	if n := parsed(t, s.Store, "projects/acme/cache-is-redis.md"); !slices.Equal(n.Supersedes, []string{"cache-in-redis"}) {
		t.Errorf("the merge was not written: %+v", n)
	}
	if _, err := s.Store.BrainFile("projects/acme/archive/cache-in-redis.md"); err != nil {
		t.Error("the note the merge supersedes was not archived")
	}
	if f, _ := s.Store.BrainFile("projects/acme/billing-rollout.md"); string(f.Content) != stateNote {
		t.Errorf("a rewrite the reviewer dropped was written:\n%s", f.Content)
	}
	if fix := s.BrainChecked().Fixes["projects/acme/queue-limits.md"]; fix.Outcome != FixKept || fix.Proposal != "" {
		t.Errorf("the check's fix = %+v", fix)
	}
	seq, _ := s.Store.BrainLatest("projects/acme/queue-limits.md")
	if v, _ := s.Store.BrainVersion(seq); v.Machine != "reviewer" || !slices.Contains(k.Ops, v.Op) {
		t.Errorf("the fix is in the history as %+v, not as one of the run's operations %v", v, k.Ops)
	}
	prompt, args := promptOf(t, state, "review")
	if !strings.Contains(prompt, `<change n="1">`) || !strings.Contains(prompt, "The queue takes 200 jobs at most.") ||
		!strings.Contains(prompt, "the note at projects/acme/cache-in-redis.md moves into its shelf's archive") ||
		!strings.Contains(prompt, "git -C <clone> show origin/HEAD:<path>") {
		t.Errorf("the reviewer was told:\n%s", prompt)
	}
	if !strings.Contains(args, "Bash(git -C * show *)") || !strings.Contains(args, "--effort\nxhigh\n") {
		t.Errorf("the reviewer ran with:\n%s", args)
	}

	if _, err := s.UndoLibrarian(run.At, "PC"); err != nil {
		t.Fatal(err)
	}
	for p, was := range before {
		if f, err := s.Store.BrainFile(p); err != nil || string(f.Content) != was {
			t.Errorf("undoing the run left %s as:\n%s", p, f.Content)
		}
	}
}

func TestTheChecksFixTheReviewerApprovesIsKeptAndOneItDropsIsNot(t *testing.T) {
	for _, keep := range []bool{true, false} {
		s, state := librarianFixture(t, config.Config{})
		librarianShelf(t, s, state)
		say(t, state, "review", map[string]any{"verdicts": []map[string]any{{"n": 1, "keep": keep, "reason": "falsa", "why": "queue.go"}}})
		p, looked, err := s.FixBrain(context.Background(), 5, "")
		if err != nil || looked != 1 || p.ID != "" {
			t.Fatalf("keep %v: FixBrain = %+v, %d, %v", keep, p, looked, err)
		}
		if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
			t.Errorf("keep %v: the fix waits for the user: %+v", keep, ps)
		}
		f, _ := s.Store.BrainFile("projects/acme/queue-limits.md")
		fix := s.BrainChecked().Fixes["projects/acme/queue-limits.md"]
		if keep && (string(f.Content) != queueFixed || fix.Outcome != FixKept) {
			t.Errorf("an approved fix = %+v, the note:\n%s", fix, f.Content)
		}
		if !keep && (string(f.Content) != reviewNote || fix.Outcome != FixDropped || fix.Why != "queue.go") {
			t.Errorf("a dropped fix = %+v, the note:\n%s", fix, f.Content)
		}
	}
}

func TestAPreferenceStillWaitsAndWithTheSettingOffEverythingWaits(t *testing.T) {
	s, state := librarianFixture(t, config.Config{})
	putNote(t, s.Store, "projects/acme/short-answers.md", likeNote)
	if err := s.saveBrainCheck(BrainCheck{At: s.clock().UTC(), Notes: 1, Findings: []check.Finding{
		{Note: "projects/acme/short-answers.md", Severity: check.Stale, Ref: "api/x.go", Message: "gone"},
	}}); err != nil {
		t.Fatal(err)
	}
	say(t, state, "fix", map[string]string{"verdict": "fixed", "note": strings.Replace(likeNote, "Short answers.", "Shorter answers.", 1), "summary": "más cortas"})
	say(t, state, "review", map[string]any{"verdicts": []map[string]any{{"n": 1, "keep": true, "why": "ok"}}})
	p, _, err := s.FixBrain(context.Background(), 5, "")
	if err != nil || len(p.Items) != 1 || p.Items[0].Path != "projects/acme/short-answers.md" {
		t.Fatalf("a fix of a preference = %+v, %v", p, err)
	}
	if strings.Contains(kinds(t, state), "review") {
		t.Error("the reviewer judged a change to one of the user's preferences")
	}
	if f, _ := s.Store.BrainFile("projects/acme/short-answers.md"); string(f.Content) != likeNote {
		t.Errorf("the preference changed without the user:\n%s", f.Content)
	}

	no := false
	off, state := librarianFixture(t, config.Config{ReviewNotes: &no})
	librarianShelf(t, off, state)
	say(t, state, "review", map[string]any{"verdicts": []map[string]any{{"n": 1, "keep": true, "why": "ok"}, {"n": 2, "keep": true, "why": "ok"}}})
	run, err := off.Librarian(context.Background(), store.ByHand)
	if err != nil {
		t.Fatal(err)
	}
	if k := run.Shelves[0]; k.Proposal == "" || k.Fixes != 1 || k.Merges != 1 || k.States != 1 || len(k.Reviewed) != 0 {
		t.Errorf("with the setting off the librarian did %+v", k)
	}
	if strings.Contains(kinds(t, state), "review") {
		t.Error("the reviewer ran with the setting off")
	}
	if ps, _ := off.Store.Proposals("", true, 10); len(ps) != 1 || len(ps[0].Items) != 4 {
		t.Errorf("with the setting off, what waits: %+v", ps)
	}
	if n, err := off.ReviewWaiting(context.Background(), 5); err != nil || n != 0 || off.ReviewsLeft() != 0 {
		t.Errorf("with the setting off, the reviewer looked at %d changes (%v), with %d left", n, err, off.ReviewsLeft())
	}
}

func TestANewProposalSupersedesWhatWaitsOnTheSameNoteWhateverProposedIt(t *testing.T) {
	no := false
	s, state := librarianFixture(t, config.Config{ReviewNotes: &no})
	librarianShelf(t, s, state)
	queue, _ := s.Store.BrainFile("projects/acme/queue-limits.md")
	change := store.Item{Kind: store.ItemNote, Path: queue.Path, Sha: queue.Sha, Note: strings.Replace(reviewNote, "100", "150", 2), Task: "150"}
	other := store.Item{Kind: store.ItemNote, Shelf: "acme", Note: pagerNote, Task: "pager-retries: retries"}
	learned, err := s.Store.ReplacePending(store.Proposal{Task: "t1", Why: "what a task learned", Items: []store.Item{change, other}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	checked, _ := s.Store.Propose(store.Proposal{Why: "an older fix", Items: []store.Item{change}})

	p, _, err := s.FixBrain(context.Background(), 5, queue.Path)
	if err != nil || p.ID == "" {
		t.Fatalf("FixBrain = %+v, %v", p, err)
	}
	if got, _ := s.Store.GetProposal(learned.ID); got.State != store.Pending || len(got.Items) != 1 || got.Items[0].Shelf != "acme" {
		t.Errorf("the task's proposal still waits on the note: %+v", got)
	}
	if got, _ := s.Store.GetProposal(checked.ID); got.State != store.Superseded || got.State == store.Rejected || got.ReplacedBy != p.ID {
		t.Errorf("the proposal left with nothing = %+v", got)
	}
	if got, _ := s.Store.GetProposal(p.ID); got.State != store.Pending || len(got.Items) != 1 || got.Items[0].Note != queueFixed {
		t.Errorf("the newest = %+v", got)
	}
}

func TestStartingLeavesOneItemWaitingForEachNote(t *testing.T) {
	s, state := librarianFixture(t, config.Config{})
	librarianShelf(t, s, state)
	queue, _ := s.Store.BrainFile("projects/acme/queue-limits.md")
	billing, _ := s.Store.BrainFile("projects/acme/billing-rollout.md")
	fix := func(p store.BrainFile, text string) store.Item {
		return store.Item{Kind: store.ItemNote, Path: p.Path, Sha: p.Sha, Note: strings.Replace(string(p.Content), "\n\n", "\n\n"+text+" ", 1), Task: text}
	}
	var made []store.Proposal
	for _, items := range [][]store.Item{
		{fix(queue, "one"), fix(billing, "one")},
		{fix(queue, "two")},
		{fix(queue, "three"), fix(billing, "three")},
	} {
		p, err := s.Store.Propose(store.Proposal{Why: "w", Items: items})
		if err != nil {
			t.Fatal(err)
		}
		made = append(made, p)
	}
	n, err := s.OnePerNote()
	if err != nil || n != 2 {
		t.Fatalf("OnePerNote = %d, %v", n, err)
	}
	for _, old := range made[:2] {
		if got, _ := s.Store.GetProposal(old.ID); got.State != store.Superseded || got.ReplacedBy != made[2].ID {
			t.Errorf("an older proposal = %+v", got)
		}
	}
	if got, _ := s.Store.GetProposal(made[2].ID); got.State != store.Pending || len(got.Items) != 2 {
		t.Errorf("the newest = %+v", got)
	}
	if n, err := s.OnePerNote(); err != nil || n != 0 {
		t.Errorf("a second time = %d, %v", n, err)
	}
}

func TestTheReviewerSettlesWhatWaitsWithinTheDay(t *testing.T) {
	s, state := librarianFixture(t, config.Config{Brain: config.BrainUpkeep{FixesPerDay: 3}})
	librarianShelf(t, s, state)
	queue, _ := s.Store.BrainFile("projects/acme/queue-limits.md")
	billing, _ := s.Store.BrainFile("projects/acme/billing-rollout.md")
	cache, _ := s.Store.BrainFile("projects/acme/cache-in-redis.md")
	mine := store.Item{Kind: store.ItemNote, Shelf: "me", Note: likeNote, Task: "short-answers: short"}
	learned, _ := s.Store.ReplacePending(store.Proposal{Task: "t1", Why: "what a task learned", Items: []store.Item{
		{Kind: store.ItemNote, Path: queue.Path, Sha: queue.Sha, Note: queueFixed, Task: "200"}, mine}}, nil)
	s.Store.SetLearned("t1", []store.LearnedNote{{Name: "queue-limits", Shelf: "acme", Outcome: store.NoteWaiting, Path: queue.Path, Proposal: learned.ID},
		{Name: "short-answers", Shelf: "me", Outcome: store.NoteWaiting, Proposal: learned.ID}})
	fixed, _ := s.Store.Propose(store.Proposal{Why: "a fix", Items: []store.Item{{Kind: store.ItemNote, Path: billing.Path, Sha: billing.Sha, Note: billingRule, Task: "rule"}}})
	later, _ := s.Store.Propose(store.Proposal{Why: "an archive", Items: []store.Item{{Kind: store.ItemNote, Path: cache.Path, Sha: cache.Sha, Note: cacheAgain, Archive: true, Task: "gone"}}})
	say(t, state, "review", map[string]any{"verdicts": []map[string]any{
		{"n": 1, "keep": true, "why": "200 in queue.go"},
		{"n": 2, "keep": false, "reason": "falsa", "why": "not a rule"},
	}})

	looked, err := s.ReviewWaiting(context.Background(), 2)
	if err != nil || looked != 2 {
		t.Fatalf("ReviewWaiting = %d, %v", looked, err)
	}
	prompt, _ := promptOf(t, state, "review")
	if strings.Contains(prompt, "short-answers") || strings.Contains(prompt, "cache-in-redis.md moves") {
		t.Errorf("the reviewer was given the user's preference or more than the day allows:\n%s", prompt)
	}
	if f, _ := s.Store.BrainFile(queue.Path); string(f.Content) != queueFixed {
		t.Errorf("the change the reviewer approved was not written:\n%s", f.Content)
	}
	if f, _ := s.Store.BrainFile(billing.Path); string(f.Content) != stateNote {
		t.Errorf("the change the reviewer dropped was written:\n%s", f.Content)
	}
	if got, _ := s.Store.GetProposal(learned.ID); got.State != store.Pending || len(got.Items) != 1 || got.Items[0].Shelf != "me" {
		t.Errorf("the task's proposal = %+v, want only the preference waiting", got)
	}
	if got, _ := s.Store.GetProposal(fixed.ID); got.State != store.Superseded || got.State == store.Rejected {
		t.Errorf("the proposal the reviewer emptied = %+v", got)
	}
	if got, _ := s.Store.GetProposal(later.ID); got.State != store.Pending || len(got.Items) != 1 {
		t.Errorf("a change past the day's = %+v", got)
	}
	if n := learnedOf(t, s, "t1"); n["queue-limits"].Outcome != store.NoteKept || n["short-answers"].Outcome != store.NoteWaiting {
		t.Errorf("what came of the task's notes = %+v", n)
	}
	if left := s.ReviewsLeft(); left != 1 {
		t.Errorf("changes left to review today = %d", left)
	}
	keptByReviewer(t, s, queue.Path, reviewNote)
}
