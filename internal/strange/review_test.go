package strange

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/wong/memory/check"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory"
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
	} else if at, ok := approved(s.Store)[v.Op]; !ok || !at.Equal(run.At) {
		t.Errorf("once the run is gone, the fix is of the one at %v, want %v", at, run.At)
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

func TestAPreferenceIsJudgedAndWithTheSettingOffEverythingWaits(t *testing.T) {
	s, state := librarianFixture(t, config.Config{})
	putNote(t, s.Store, "projects/acme/short-answers.md", likeNote)
	if err := s.saveBrainCheck(BrainCheck{At: s.clock().UTC(), Notes: 1, Findings: []check.Finding{
		{Note: "projects/acme/short-answers.md", Severity: check.Stale, Ref: "api/x.go", Message: "gone"},
	}}); err != nil {
		t.Fatal(err)
	}
	shorter := strings.Replace(likeNote, "Short answers.", "Shorter answers.", 1)
	say(t, state, "fix", map[string]string{"verdict": "fixed", "note": shorter, "summary": "más cortas"})
	say(t, state, "review", map[string]any{"verdicts": []map[string]any{{"n": 1, "keep": true, "why": "ok"}}})
	p, _, err := s.FixBrain(context.Background(), 5, "")
	if err != nil || p.ID != "" {
		t.Fatalf("a fix of a preference = %+v, %v", p, err)
	}
	if prompt, _ := promptOf(t, state, "review"); !strings.Contains(prompt, "It keeps the user's own words.") {
		t.Errorf("the reviewer was not told whose words they are:\n%s", prompt)
	}
	if f, _ := s.Store.BrainFile("projects/acme/short-answers.md"); string(f.Content) != shorter {
		t.Errorf("the preference the reviewer approved was not written:\n%s", f.Content)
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
	if n, err := off.ReviewWaiting(context.Background(), 5); err != nil || n != 0 {
		t.Errorf("with the setting off, the reviewer looked at %d changes (%v)", n, err)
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

func TestTheReviewerSettlesWhatWaitsTheOldestFirst(t *testing.T) {
	s, state := librarianFixture(t, config.Config{})
	librarianShelf(t, s, state)
	queue, _ := s.Store.BrainFile("projects/acme/queue-limits.md")
	billing, _ := s.Store.BrainFile("projects/acme/billing-rollout.md")
	cache, _ := s.Store.BrainFile("projects/acme/cache-in-redis.md")
	pager := store.Item{Kind: store.ItemNote, Shelf: "acme", Note: pagerNote, Task: "pager-retries: retries"}
	learned, _ := s.Store.ReplacePending(store.Proposal{Task: "t1", Why: "what a task learned", Items: []store.Item{
		{Kind: store.ItemNote, Path: queue.Path, Sha: queue.Sha, Note: queueFixed, Task: "200"}}}, nil)
	s.Store.SetLearned("t1", []store.LearnedNote{{Name: "queue-limits", Shelf: "acme", Outcome: store.NoteWaiting, Path: queue.Path, Proposal: learned.ID}})
	fixed, _ := s.Store.Propose(store.Proposal{Why: "a fix", Items: []store.Item{{Kind: store.ItemNote, Path: billing.Path, Sha: billing.Sha, Note: billingRule, Task: "rule"}, pager}})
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
	if strings.Contains(prompt, "pager-retries") || strings.Contains(prompt, "cache-in-redis.md moves") {
		t.Errorf("the reviewer was given more than asked:\n%s", prompt)
	}
	if f, _ := s.Store.BrainFile(queue.Path); string(f.Content) != queueFixed {
		t.Errorf("the change the reviewer approved was not written:\n%s", f.Content)
	}
	if f, _ := s.Store.BrainFile(billing.Path); string(f.Content) != stateNote {
		t.Errorf("the change the reviewer dropped was written:\n%s", f.Content)
	}
	if got, _ := s.Store.GetProposal(learned.ID); got.State != store.Superseded || !got.Items[0].Kept || got.Items[0].Outcome != "rewrote the note "+queue.Path {
		t.Errorf("the task's proposal the reviewer emptied = %+v", got)
	}
	if got, _ := s.Store.GetProposal(fixed.ID); got.State != store.Pending || len(got.Items) != 1 || got.Items[0].Shelf != "acme" {
		t.Errorf("the proposal with a note left = %+v", got)
	}
	all, _ := s.Store.Proposals("", false, 10)
	if !slices.ContainsFunc(all, func(p store.Proposal) bool {
		return p.State == store.Superseded && p.Why == "a fix" && len(p.Items) == 1 && !p.Items[0].Kept &&
			p.Items[0].Outcome == "dropped by the reviewer of the notes: falsa: not a rule"
	}) {
		t.Errorf("what the reviewer dropped is not kept with why: %+v", all)
	}
	if got, _ := s.Store.GetProposal(later.ID); got.State != store.Pending || len(got.Items) != 1 {
		t.Errorf("a change it did not get to = %+v", got)
	}
	if n := learnedOf(t, s, "t1"); n["queue-limits"].Outcome != store.NoteKept {
		t.Errorf("what came of the task's notes = %+v", n)
	}
	keptByReviewer(t, s, queue.Path, reviewNote)
}

// approving has the reviewer of the notes approve every change of a batch.
func approving(t *testing.T, state string) {
	t.Helper()
	var all []map[string]any
	for n := range reviewBatch {
		all = append(all, map[string]any{"n": n + 1, "keep": true, "why": "it holds"})
	}
	say(t, state, "review", map[string]any{"verdicts": all})
}

func TestTheReviewerGoesThroughAllThatWaitsWhileThePlanLetsIt(t *testing.T) {
	s, state := librarianFixture(t, config.Config{})
	approving(t, state)
	var paths []string
	for i := range 30 {
		p := fmt.Sprintf("projects/acme/limit-%02d.md", i)
		content := strings.NewReplacer("queue-limits", fmt.Sprintf("limit-%02d", i)).Replace(reviewNote)
		putNote(t, s.Store, p, content)
		f, _ := s.Store.BrainFile(p)
		if _, err := s.Store.Propose(store.Proposal{Why: "a fix", Items: []store.Item{{Kind: store.ItemNote, Path: p, Sha: f.Sha,
			Note: strings.Replace(content, "100", "200", 1), Task: "200"}}}); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	waiting := func() int {
		ps, _ := s.Store.Proposals("", true, 1000)
		return len(ps)
	}
	var mu sync.Mutex
	why, looks := "the plan is at 95% of the week", 0
	s.Held = func() string {
		mu.Lock()
		defer mu.Unlock()
		looks++
		return why
	}
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		s.KeepReviewed(ctx, 0, 5*time.Millisecond)
	}()
	defer func() { cancel(); <-ended }()
	until := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: %d wait", what, waiting())
			}
		}
	}
	until("the reviewer never looked at the plan", func() bool { mu.Lock(); defer mu.Unlock(); return looks > 3 })
	if waiting() != 30 || kinds(t, state) != "" {
		t.Fatalf("with the plan over its limits %d wait and ran %q", waiting(), kinds(t, state))
	}
	mu.Lock()
	t.Logf("with the plan over its limits, after %d looks at it: %d proposals wait, 0 runs of the reviewer", looks, waiting())
	why = ""
	mu.Unlock()
	until("the reviewer did not go through what waits", func() bool { return waiting() == 0 })
	for _, p := range paths {
		if f, _ := s.Store.BrainFile(p); !strings.Contains(string(f.Content), "200") {
			t.Errorf("%s was not written:\n%s", p, f.Content)
		}
	}
	if ran := strings.Count(kinds(t, state), "review"); ran != 30/reviewBatch {
		t.Errorf("30 changes took %d runs, not %d", ran, 30/reviewBatch)
	}
	t.Logf("with the plan under them: %d proposals wait, 30 notes written in %d runs of the reviewer", waiting(), strings.Count(kinds(t, state), "review"))
}

func TestTheUsersWordsAreKeptOnTheirOwnAndUndoneFromTheHistory(t *testing.T) {
	s, state := librarianFixture(t, config.Config{Repos: []config.Repo{{Source: apiSource}}})
	approving(t, state)
	b := memory.Brain{Store: s.Store}
	putNote(t, s.Store, "me/python-with-uv.md", "---\nname: python-with-uv\ndescription: Run Python with uv\nkind: preference\nscope: global\n---\n\nNever pip.\n")
	putNote(t, s.Store, "projects/acme/queue-limits.md", reviewNote)
	id, err := s.Store.Propose(store.Proposal{Task: "t1", Why: "what a task learned", Items: []store.Item{{Kind: store.ItemNote, Shelf: "me", Note: likeNote, Task: "short-answers: short"}}})
	if err != nil {
		t.Fatal(err)
	}
	pull := store.Pull{Repo: "acme/api"}
	pull.Pull.Number, pull.Pull.URL, pull.Pull.Title = 7, "https://github.com/acme/api/pull/7", "Add a pool"
	decided, err := s.ProposeDecision(context.Background(), Decided{Pull: pull, Subject: "One pool for every worker", Kept: "One pool for every worker",
		Rejected: "A pool each", Files: []string{"pool.go"}})
	if err != nil {
		t.Fatal(err)
	}
	before, _ := s.Store.BrainCursor()
	if n, err := s.ReviewWaiting(context.Background(), reviewBatch); err != nil || n != 2 {
		t.Fatalf("ReviewWaiting = %d, %v", n, err)
	}
	if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
		t.Fatalf("the user's words wait: %+v", ps)
	}
	for _, p := range []string{id.ID, decided} {
		if got, _ := s.Store.GetProposal(p); got.State != store.Superseded || !strings.HasPrefix(got.Items[0].Outcome, "wrote the note ") {
			t.Errorf("the proposal = %+v", got)
		}
	}
	// The run that reads the user's own notes reads nothing of a repository.
	for i, k := range strings.Fields(kinds(t, state)) {
		prompt := readFile(t, state, "prompt-"+strconv.Itoa(i+1))
		if k != "review" || strings.Contains(prompt, "short-answers") && (strings.Contains(prompt, "One pool") || !strings.Contains(prompt, "(none)")) {
			t.Errorf("run %d, %s, was told:\n%s", i+1, k, prompt)
		}
	}
	changes, _ := s.Store.BrainChanges(before, 100)
	made := 0
	for _, v := range changes {
		if v.Machine != "reviewer" || !memory.IsNote(v.Path) {
			continue
		}
		made++
		if _, err := b.Undo(v.Seq, "PC"); err != nil {
			t.Errorf("undoing %s: %v", v.Path, err)
		}
		if _, err := s.Store.BrainFile(v.Path); err == nil {
			t.Errorf("%s is still there once undone", v.Path)
		}
	}
	if made != 2 {
		t.Errorf("the reviewer wrote %d notes, not 2: %+v", made, changes)
	}
}

func TestAPreferenceOnTheSubjectOfANoteGoesIntoIt(t *testing.T) {
	s, state := librarianFixture(t, config.Config{})
	approving(t, state)
	putNote(t, s.Store, "me/brief-answers.md", strings.ReplaceAll(likeNote, "short-answers", "brief-answers"))
	s.Store.Propose(store.Proposal{Why: "what a task learned", Items: []store.Item{{Kind: store.ItemNote, Shelf: "me",
		Note: strings.Replace(likeNote, "Short answers.", "Short answers, and no tables.", 1), Task: "short-answers: short"}}})
	if n, err := s.ReviewWaiting(context.Background(), reviewBatch); n != 1 || err != nil {
		t.Fatalf("ReviewWaiting = %d, %v", n, err)
	}
	if n := parsed(t, s.Store, "me/brief-answers.md"); !strings.Contains(n.Body, "Short answers.") || !strings.Contains(n.Body, "no tables") {
		t.Errorf("the note = %+v", n)
	}
	// The reviewer judged the note as it would be written, not the new one alone.
	if prompt, _ := promptOf(t, state, "review"); !strings.Contains(prompt, "The note at me/brief-answers.md written again") ||
		!strings.Contains(prompt, "Short answers.\n\nShort answers, and no tables.") {
		t.Errorf("the reviewer was not shown the note it approves:\n%s", prompt)
	}
}

func TestTwoNotesOnTheSubjectOfOneOfTheBrainGoIntoItOneAfterTheOther(t *testing.T) {
	s, state := librarianFixture(t, config.Config{})
	approving(t, state)
	putNote(t, s.Store, "me/brief-answers.md", strings.ReplaceAll(likeNote, "short-answers", "brief-answers"))
	for _, add := range []string{"Short answers, and no tables.", "Short answers, and no emojis."} {
		s.Store.Propose(store.Proposal{Why: "what a task learned", Items: []store.Item{{Kind: store.ItemNote, Shelf: "me",
			Note: strings.Replace(likeNote, "Short answers.", add, 1), Task: "short-answers: short"}}})
	}
	if n, err := s.ReviewWaiting(context.Background(), reviewBatch); n != 2 || err != nil {
		t.Fatalf("ReviewWaiting = %d, %v", n, err)
	}
	if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 1 {
		t.Fatalf("the note written in the same pass did not leave the other for the next one: %+v", ps)
	}
	// The next pass judges it at once, against the note as the first left it.
	if n, err := s.ReviewWaiting(context.Background(), reviewBatch); n != 1 || err != nil {
		t.Fatalf("the next pass: ReviewWaiting = %d, %v", n, err)
	}
	if n := parsed(t, s.Store, "me/brief-answers.md"); !strings.Contains(n.Body, "no tables") || !strings.Contains(n.Body, "no emojis") {
		t.Errorf("the note = %+v", n)
	}
	ps, _ := s.Store.Proposals("", false, 10)
	for _, p := range ps {
		for _, it := range p.Items {
			if !it.Kept {
				t.Errorf("dropped: %+v", it)
			}
		}
	}
	if prompt, _ := promptOf(t, state, "review"); strings.Count(prompt, "<change n=") != 2 {
		t.Errorf("the first pass did not judge both:\n%s", prompt)
	}
}

func TestAPreferenceGoesOnlyIntoAPreferenceOfTheUser(t *testing.T) {
	s, state := librarianFixture(t, config.Config{})
	approving(t, state)
	mine := strings.Replace(reviewNote, "kind: pitfall", "kind: decision", 1)
	putNote(t, s.Store, "me/queue-limits.md", mine)
	pref := strings.NewReplacer("name: queue-limits", "name: queue-size", "kind: decision", "kind: preference",
		"The queue takes 100 jobs at most.\n", "The queue takes 100 jobs at most, as the user likes it.\n").Replace(mine)
	if _, _, err := (memory.Brain{Store: s.Store}).Vet("me", []byte(pref)); !errors.Is(err, memory.ErrSimilar) {
		t.Fatalf("the preference is not on the subject of the decision: %v", err)
	}
	s.Store.Propose(store.Proposal{Why: "what a task learned", Items: []store.Item{{Kind: store.ItemNote, Shelf: "me", Note: pref, Task: "queue-size: 100"}}})
	if _, err := s.ReviewWaiting(context.Background(), reviewBatch); err != nil {
		t.Fatal(err)
	}
	prompt, _ := promptOf(t, state, "review")
	if strings.Contains(prompt, "The note at me/queue-limits.md written again") || !strings.Contains(prompt, "A new note at") {
		t.Errorf("the preference went into a decision of the user's:\n%s", prompt)
	}
	if f, _ := s.Store.BrainFile("me/queue-limits.md"); string(f.Content) != mine {
		t.Errorf("the decision changed:\n%s", f.Content)
	}
}

func TestAPreferenceOnTheSubjectOfANoteTheReviewerDropsLeavesThatNote(t *testing.T) {
	s, state := librarianFixture(t, config.Config{})
	say(t, state, "review", map[string]any{"verdicts": []map[string]any{{"n": 1, "keep": false, "reason": "contradicts", "why": "it says the opposite"}}})
	brief := strings.ReplaceAll(likeNote, "short-answers", "brief-answers")
	putNote(t, s.Store, "me/brief-answers.md", brief)
	s.Store.Propose(store.Proposal{Why: "what a task learned", Items: []store.Item{{Kind: store.ItemNote, Shelf: "me",
		Note: strings.Replace(likeNote, "Short answers.", "Short answers, and no tables.", 1), Task: "short-answers: short"}}})
	if n, err := s.ReviewWaiting(context.Background(), reviewBatch); n != 1 || err != nil {
		t.Fatalf("ReviewWaiting = %d, %v", n, err)
	}
	if f, _ := s.Store.BrainFile("me/brief-answers.md"); string(f.Content) != brief {
		t.Errorf("the note the reviewer did not approve changed:\n%s", f.Content)
	}
	ps, _ := s.Store.Proposals("", false, 10)
	if len(ps) != 1 || len(ps[0].Items) != 1 || !strings.HasPrefix(ps[0].Items[0].Outcome, "dropped by the reviewer of the notes: ") || !strings.Contains(ps[0].Items[0].Outcome, "it says the opposite") {
		t.Errorf("what came of it: %+v", ps)
	}
}

func TestTheReviewerOfTheUsersNotesReadsOnlyTheirPreferencesAndNothingStays(t *testing.T) {
	s, state := librarianFixture(t, config.Config{})
	approving(t, state)
	putNote(t, s.Store, "me/brief-answers.md", strings.ReplaceAll(likeNote, "short-answers", "brief-answers"))
	putNote(t, s.Store, "me/queue-limits.md", reviewNote)
	s.Store.Propose(store.Proposal{Why: "what a task learned", Items: []store.Item{{Kind: store.ItemNote, Shelf: "me",
		Note: strings.ReplaceAll(strings.ReplaceAll(likeNote, "short-answers", "prose-only"), "short answers", "prose and no tables"), Task: "prose-only: prose"}}})
	if n, err := s.ReviewWaiting(context.Background(), reviewBatch); n != 1 || err != nil {
		t.Fatalf("ReviewWaiting = %d, %v", n, err)
	}
	n := "0"
	for i, k := range strings.Fields(kinds(t, state)) {
		if k == "review" {
			n = strconv.Itoa(i + 1)
		}
	}
	if files := readFile(t, state, "files-"+n); !strings.Contains(files, "me/brief-answers.md") || strings.Contains(files, "queue-limits") {
		t.Errorf("the reviewer of the user's notes read:\n%s", files)
	}
	if _, err := os.Stat(filepath.Join(s.Data, "notes-review", "brain")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the copy of the brain stayed after the run: %v", err)
	}
}

func TestADecisionThatRenamesANoteIsKeptAsOneChangeThatUndoes(t *testing.T) {
	s, state := librarianFixture(t, config.Config{Repos: []config.Repo{{Source: apiSource}}})
	approving(t, state)
	putNote(t, s.Store, "projects/acme/queue-limits.md", reviewNote)
	f, _ := s.Store.BrainFile("projects/acme/queue-limits.md")
	if _, err := s.Store.Propose(store.Proposal{Why: "what you decided", Items: []store.Item{{Kind: store.ItemNote, Shelf: "acme", Path: f.Path, Sha: f.Sha,
		Note: queueFixed, Rename: "queue-takes-200", Task: "queue-takes-200: 200", Mine: true}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReviewWaiting(context.Background(), reviewBatch); err != nil {
		t.Fatal(err)
	}
	n := parsed(t, s.Store, "projects/acme/queue-takes-200.md")
	if n.Name != "queue-takes-200" || !strings.Contains(n.Body, "200") {
		t.Errorf("the note renamed = %+v", n)
	}
	seq, _ := s.Store.BrainLatest("projects/acme/queue-takes-200.md")
	if _, err := (memory.Brain{Store: s.Store}).Undo(seq, "PC"); err != nil {
		t.Fatal(err)
	}
	if was, err := s.Store.BrainFile(f.Path); err != nil || string(was.Content) != reviewNote {
		t.Errorf("undone, the note reads:\n%s (%v)", was.Content, err)
	}
}

func TestAChangeTheReviewerGivesNoVerdictIsLeftForLater(t *testing.T) {
	s, state := librarianFixture(t, config.Config{})
	putNote(t, s.Store, "projects/acme/queue-limits.md", reviewNote)
	f, _ := s.Store.BrainFile("projects/acme/queue-limits.md")
	s.Store.Propose(store.Proposal{Why: "a fix", Items: []store.Item{{Kind: store.ItemNote, Path: f.Path, Sha: f.Sha, Note: queueFixed, Task: "200"}}})
	say(t, state, "review", map[string]any{"verdicts": []map[string]any{}})
	at := s.clock()
	s.now = func() time.Time { return at }
	for _, wait := range []time.Duration{restFirst, 2 * restFirst} {
		if n, err := s.ReviewWaiting(context.Background(), reviewBatch); n != 1 || err == nil || !strings.Contains(err.Error(), "gave no verdict") {
			t.Fatalf("ReviewWaiting = %d, %v", n, err)
		}
		at = at.Add(wait - time.Second)
		if n, _ := s.ReviewWaiting(context.Background(), reviewBatch); n != 0 {
			t.Errorf("the reviewer looked again within %s at what it gave no verdict", wait)
		}
		at = at.Add(time.Second)
	}
	approving(t, state)
	if n, err := s.ReviewWaiting(context.Background(), reviewBatch); n != 1 || err != nil {
		t.Fatalf("once it waited, ReviewWaiting = %d, %v", n, err)
	}
	if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
		t.Errorf("it still waits: %+v", ps)
	}
}

func TestWhatWasApprovedInTheRunsOfBeforeStaysOfThem(t *testing.T) {
	s, _ := librarianFixture(t, config.Config{})
	acmeShelf(t, s)
	now := s.clock().UTC()
	// Runs written down when kamar did not keep yet which changes were approved in them, one of them about to go.
	recent, old := now.Add(-24*time.Hour), now.Add(-librarianRunsFor-time.Hour)
	ls := loadLibrarian(s.Store)
	ls.Runs = []LibrarianRun{
		{At: old, Shelves: []ShelfKept{{Shelf: "acme", Ops: []string{"librarian:1", "reviewed:1"}}}},
		{At: recent, Shelves: []ShelfKept{{Shelf: "acme", Ops: []string{"reviewed:2"}}}},
	}
	if err := s.saveLibrarian(ls); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Librarian(context.Background(), store.ByHand); err != nil {
		t.Fatal(err)
	}
	if runs := loadLibrarian(s.Store).Runs; len(runs) != 2 || !runs[0].At.Equal(recent) {
		t.Fatalf("the runs kept are %+v", runs)
	}
	ops := LibrarianOps(s.Store)
	for op, at := range map[string]time.Time{"reviewed:1": old, "reviewed:2": recent} {
		if !ops[op].Equal(at) {
			t.Errorf("%s is of the run at %v, want %v", op, ops[op], at)
		}
	}
}
