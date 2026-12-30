package factory

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/store"
)

// What kamar tells the agent of a pull request that comes back, as the watcher starts it.
var (
	ciFailed   = reason.CIFailed.Text() + " #7 failed on commit abc1234. Fix what fails, commit and stop; kamar pushes it."
	conflicted = reason.BaseConflicts.Text() + " #7, main, moved on and the pull request conflicts with it on commit abc1234."
	broken     = reason.BaseBroke.Text() + ": #7, main, moved on, and your pull request fails its gates merged into it."
)

// stored is what a task that waited for a secret is told once the user stored it, and wentOn the option of a task its
// computer cut that has its agent go on, told again what follows, which it never heard.
var (
	stored = store.SecretStored + "API_KEY. It is in your environment as $API_KEY. Go on with the task."
	wentOn = store.CutGoOn + "\n\n" + unfinishedBefore + "\n\n"
)

// cameBackAnd is c in the round its CI had it go on with, which was cut, or asked something, before any review.
func (c *cameBack) cameBackAnd(cut bool) {
	c.r.Rounds = append(c.r.Rounds, Round{Number: 2, Told: ciFailed, Approved: c.at, Agent: c.r.Rounds[0].Agent, Cut: cut})
}

// stopped has c wait for the user with the option of going on, as say has it.
func (c *cameBack) stopped(say string) {
	c.r.NeedsHuman = true
	c.r.Decision = &Decision{Question: "What now?", Recommended: 1, Options: []Option{{Label: "Go on where it was", Do: DoGoOn, Say: say}, {Label: "Leave it", Do: DoLook}}}
}

// listTask is a task on list.go, which the base has with the lines a to f.
const listTask = "Add the sum and the mean.\n\n## Done when\n\n- It sums."

// cameBack is a task whose change, sum and mean in list.go, was tried and approved, ready to go on.
type cameBack struct {
	fk    fake
	f     Factory
	task  Task
	r     Report
	src   string
	at    string
	calls int
}

func approvedOnce(t *testing.T) *cameBack {
	t.Helper()
	return approvedDoing(t, "true")
}

// approvedDoing is one whose change does what script says too, as to old.go and its test, which the base has.
func approvedDoing(t *testing.T, script string) *cameBack {
	t.Helper()
	fk, src := newFake(t), source(t)
	onBase(t, src, "list.go", "a\nb\nc\nd\ne\nf\n")
	onBase(t, src, "old.go", "a\nb\n")
	onBase(t, src, "old_test.go", "package old\n\nfunc TestOld(t *testing.T) {\n\tt.Fatal()\n}\n")
	c := &cameBack{fk: fk, f: fk.factory(t, true), src: src}
	c.works(t, `printf 'a\nb\nsum\nmean\nc\nd\ne\nf\n' > list.go; `+script+`; git add .; git commit --quiet -m sum`)
	fk.set(t, "says-2", `Tried it.\n\nEVIDENCE MAP\n1: log.md\n\nVerified: summed by hand.`)
	fk.set(t, "verdict-1", `{"summary":"The sums are right.","findings":[]}`)
	c.task = Task{Source: src, Text: listTask, Verify: "run the sums", Gates: []gates.Gate{{Name: "gate", Command: `echo run >> "` + fk.state + `/gates"`}}}
	r, err := c.f.Run(context.Background(), c.task)
	if err != nil || !r.Done() || len(r.Rounds) != 1 || !r.Rounds[0].Tried {
		t.Fatalf("report = %+v, %v", r, err)
	}
	c.r, c.at = r, r.Last().Review.Head
	c.calls = c.count(t)
	return c
}

// works has the agent do what script says when it implements, and leave a log when it tries its change.
func (c *cameBack) works(t *testing.T, script string) {
	t.Helper()
	c.fk.set(t, "implementer", `S="`+c.fk.state+`"
if grep -q "Now try it end to end" "$S/prompt-$(cat "$S/count")"; then cat "$S/count" >> "$S/trials"; echo summed > "$KAMAR_EVIDENCE/log.md"; exit; fi
`+script+"\n")
}

func (c *cameBack) count(t *testing.T) int {
	t.Helper()
	n, err := strconv.Atoi(strings.TrimSpace(c.fk.get(t, "count")))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// goOn has the task go on with told, and gives the prompt of its first review since.
func (c *cameBack) goOn(t *testing.T, told string) string {
	t.Helper()
	// Whichever of its next runs tries the change, it gives its evidence map.
	for i := 1; i <= 4; i++ {
		c.fk.set(t, "says-"+strconv.Itoa(c.calls+i), `Settled it.\n\nEVIDENCE MAP\n1: log.md\n\nVerified: summed again.`)
	}
	c.task.Prior, c.task.Reply = &c.r, told
	r, err := c.f.Run(context.Background(), c.task)
	if err != nil {
		t.Fatal(err)
	}
	c.r = r
	for n := c.calls + 1; n <= c.count(t); n++ {
		if p := c.fk.get(t, "prompt-"+strconv.Itoa(n)); strings.Contains(p, "You are reviewing a change") {
			return p
		}
	}
	t.Fatalf("no review since: %+v", r)
	return ""
}

func (c *cameBack) trials(t *testing.T) int {
	t.Helper()
	return len(strings.Fields(c.fk.get(t, "trials")))
}

func onBase(t *testing.T, src, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(src, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, src, "add", ".")
	git(t, src, "commit", "--quiet", "-m", "base "+name)
}

// readSince is what the reviewer sees when it runs the diff its prompt gives it.
func readSince(t *testing.T, c *cameBack, prompt string) string {
	t.Helper()
	m := regexp.MustCompile(`git diff ([0-9a-f]{40}) HEAD`).FindStringSubmatch(prompt)
	if m == nil {
		t.Fatalf("the reviewer is not told what to read:\n%s", prompt)
	}
	out, err := exec.Command("git", "-C", c.r.Worktree.Dir, "diff", m[1], "HEAD").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return string(out)
}

func wholeAgain(prompt string) bool {
	return strings.Contains(prompt, "git diff origin/main...HEAD and git log") && !strings.Contains(prompt, "approved it at commit")
}

const mergeKeeping = `git merge --quiet --no-edit origin/main || true; printf 'a\nb\nsum\nmean\nmax\nc\nd\ne\nf\n' > list.go; git add .; git commit --quiet -m merge`

func TestAnApprovedChangeThatComesBackIsReviewedFromItsApproval(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, told, base, works string
	}{
		{name: "for a conflict", told: conflicted, base: "a\nb\nmax\nc\nd\ne\nf\n", works: mergeKeeping},
		{name: "for its base", told: broken, base: "a\nb\nc\nd\ne\nf\nmax\n", works: "git merge --quiet --no-edit origin/main; echo fixed > sum.go; git add .; git commit --quiet -m fix"},
		{name: "for its CI", told: ciFailed, works: "echo fixed > sum.go; git add .; git commit --quiet -m fix"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := approvedOnce(t)
			if tc.base != "" {
				onBase(t, c.src, "list.go", tc.base)
			}
			c.works(t, tc.works)
			prompt := c.goOn(t, tc.told)
			for _, want := range []string{"approved it at commit " + c.at, "The sums are right.", "It had no findings.", "Judge only what changed since", "does not block"} {
				if !strings.Contains(prompt, want) {
					t.Errorf("the reviewer is not told %q:\n%s", want, prompt)
				}
			}
			if got := strings.Contains(prompt, "What came from the base is not part of this change"); got != (tc.base != "") {
				t.Errorf("told of what came from the base = %v:\n%s", got, prompt)
			}
			if diff := readSince(t, c, prompt); strings.Contains(diff, "\n+max") || strings.Contains(diff, "\n+mean") {
				t.Errorf("what it reads has what was approved or what came from the base:\n%s", diff)
			}
			if !c.r.Done() || len(c.r.Rounds) != 2 || c.r.Last().Approved != c.at || c.r.Last().Review.Since != c.at {
				t.Errorf("report = %+v", c.r)
			}
			if got := strings.Count(c.fk.get(t, "gates"), "run"); got != 2 {
				t.Errorf("the gates ran %d times", got)
			}
			if body := c.f.PullRequest(c.r, c.task, false).Body; !strings.Contains(body, "had approved the change at commit "+short(c.at)+", and read only what changed since") {
				t.Errorf("the pull request does not say it:\n%s", body)
			}
		})
	}
}

func TestWhatAMergeLosesOfAnApprovedChangeReachesItsReviewer(t *testing.T) {
	c := approvedOnce(t)
	onBase(t, c.src, "list.go", "a\nb\nmax\nc\nd\ne\nf\n")
	c.works(t, strings.Replace(mergeKeeping, `mean\n`, "", 1))
	prompt := c.goOn(t, conflicted)
	if !strings.Contains(prompt, "These files conflicted") || !strings.Contains(prompt, "left in their place: list.go.") || !strings.Contains(prompt, "nothing of the approved change was lost") {
		t.Errorf("the reviewer is not told of the conflict:\n%s", prompt)
	}
	diff := readSince(t, c, prompt)
	if !strings.Contains(diff, "\n-mean") || strings.Contains(diff, "\n-sum") || strings.Contains(diff, "\n-max") {
		t.Errorf("what it reads does not show just the line the merge lost:\n%s", diff)
	}
}

func TestAConflictWithNoMarksIsComparedWithBothSides(t *testing.T) {
	c := approvedDoing(t, "rm old.go")
	onBase(t, c.src, "old.go", "a\nb\nmax\n")
	c.works(t, "git merge --quiet --no-edit origin/main || true; git add old.go; git commit --quiet -m merge")
	prompt := c.goOn(t, conflicted)
	if diff := readSince(t, c, prompt); diff != "" {
		t.Fatalf("git shows it alone:\n%s", diff)
	}
	base := git(t, c.src, "rev-parse", "HEAD")
	for _, want := range []string{"that diff has no marks of it", "is binary: old.go.", "git diff " + c.at + " HEAD -- <file>", "git diff " + base + " HEAD -- <file>", "both sides meant"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the reviewer is not told %q:\n%s", want, prompt)
		}
	}
	if strings.Contains(prompt, "between its marks") {
		t.Errorf("the reviewer is told of marks there are not:\n%s", prompt)
	}
	if last := c.r.Last(); !last.Tried || last.Review.Since != c.at {
		t.Errorf("the round = %+v", last)
	}
}

func TestATestTheApprovedChangeWeakenedDoesNotBlockWhenItComesBack(t *testing.T) {
	c := approvedDoing(t, "rm old_test.go")
	weakens, judged := "- test file deleted: old_test.go\n", "was approved then, and does not block"
	if prompt := c.fk.get(t, "prompt-3"); !strings.Contains(prompt, weakens) || strings.Contains(prompt, judged) {
		t.Errorf("its first reviewer was asked as:\n%s", prompt)
	}
	c.works(t, "echo fixed > sum.go; git add .; git commit --quiet -m fix")
	if prompt := c.goOn(t, ciFailed); !strings.Contains(prompt, weakens) || !strings.Contains(prompt, "already so at commit "+c.at+" "+judged) {
		t.Errorf("the reviewer was asked as:\n%s", prompt)
	}
}

func TestAnApprovedChangeIsTriedAgainOnlyWhenWhatMayRunChanged(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, told, base, works string
		tried                   bool
	}{
		{name: "only tests", told: ciFailed, works: "echo t > list_test.go"},
		{name: "only texts", told: ciFailed, works: "echo t > notes.md; mkdir docs; echo t > docs/use.txt"},
		{name: "nothing", told: ciFailed, works: "true"},
		{name: "code", told: ciFailed, works: "echo t > list_test.go; echo x > sum.go", tried: true},
		{name: "a file kamar cannot tell", told: ciFailed, works: "echo x > limits.dat", tried: true},
		{name: "a base that leaves its files alone", told: broken, base: "other.go", works: "git merge --quiet --no-edit origin/main; echo t > list_test.go"},
		{name: "a base that changes one of them", told: broken, base: "list.go", works: "git merge --quiet --no-edit origin/main; echo t > list_test.go", tried: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := approvedOnce(t)
			if tc.base != "" {
				onBase(t, c.src, tc.base, "a\nb\nc\nd\ne\nf\nmax\n")
			}
			c.works(t, tc.works+"; git add .; git diff --cached --quiet || git commit --quiet -m fix")
			prompt := c.goOn(t, tc.told)
			last := c.r.Last()
			if !c.r.Done() || last.Tried != tc.tried || last.Kept == 1 == tc.tried || c.trials(t) > 1 != tc.tried {
				t.Fatalf("tried in %d runs; the round = %+v", c.trials(t), last)
			}
			if len(last.Gates) != 1 || !last.Gates[0].OK {
				t.Errorf("its gates = %+v", last.Gates)
			}
			if stands := strings.Contains(prompt, "that trial, with its evidence, stands"); stands == tc.tried || !strings.Contains(prompt, "summed by hand.") {
				t.Errorf("the reviewer was told of the trial as:\n%s", prompt)
			}
			if p := c.r.Proven(); p.Number != map[bool]int{true: 2, false: 1}[tc.tried] || len(p.Proofs) != 1 || p.Unproven != nil {
				t.Errorf("the evidence map that stands is of round %d: %+v", p.Number, p.Proofs)
			}
			if verified, since := c.r.Verified(); !tc.tried && (verified != "summed by hand." || since != "summed again.") {
				t.Errorf("verified = %q, %q", verified, since)
			}
			if tc.tried {
				trial := c.fk.get(t, "prompt-"+strconv.Itoa(c.calls+2))
				if !strings.Contains(trial, "Try only what is affected by what changed since") || strings.Contains(trial, "- list_test.go\n") {
					t.Errorf("the trial was asked as:\n%s", trial)
				}
			}
		})
	}
}

func TestAChangeThatComesBackIsReviewedWholeWhenItsApprovalIsNoStart(t *testing.T) {
	t.Parallel()
	fix := "echo fixed > sum.go; git add .; git commit --quiet -m fix"
	for _, tc := range []struct {
		name, told, works string
		before            func(c *cameBack)
	}{
		{name: "the approval has no commit", told: ciFailed, works: fix, before: func(c *cameBack) { c.r.Rounds[0].Review.Head = "" }},
		{name: "the branch was rewritten", told: ciFailed, works: "git commit --quiet --amend -m again"},
		{name: "the user asked for changes", told: "Add the median too.", works: fix},
		{name: "the user asked for changes while kamar's round was cut", told: ComputerBack + ".\n\n" + unfinishedBefore + "\n\nAdd the median too.", works: fix},
		{name: "the user asked for changes since the approval", told: ciFailed, works: fix, before: func(c *cameBack) {
			c.r.Rounds = append(c.r.Rounds, Round{Number: 2, Told: "Add the median too.", Agent: c.r.Rounds[0].Agent})
		}},
		{name: "the user asked for changes while it worked", told: ciFailed, works: `until [ -f "$S/heard" ]; do sleep 0.05; done; ` + fix, before: func(c *cameBack) {
			heard := filepath.Join(c.fk.state, "heard")
			c.task.Inbox = func() []string {
				if _, err := os.Stat(heard); err == nil || os.WriteFile(heard, nil, 0o644) != nil {
					return nil
				}
				return []string{"Add the median too."}
			}
		}},
		{name: "more changed than was approved", told: ciFailed, works: `printf '1\n2\n3\n' > sum.go; git add .; git commit --quiet -m fix`},
		{name: "the last review did not approve it", told: ciFailed, works: fix, before: func(c *cameBack) {
			c.r.Rounds[0].Review.Findings = []Finding{{File: "list.go", Severity: "major", Problem: "wrong"}}
		}},
		{name: "the user asked for changes once they stored its secret", told: stored + "\n\nThe user also says:\nAdd the median too.", works: fix,
			before: func(c *cameBack) { c.cameBackAnd(false) }},
		{name: "the user asked for changes it never heard", told: store.UserChose + "Go on where it was\n\n" + wentOn + "Add the median too.", works: fix,
			before: func(c *cameBack) {
				c.cameBackAnd(true)
				c.stopped(wentOn + "Add the median too.")
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := approvedOnce(t)
			if tc.before != nil {
				tc.before(c)
			}
			c.works(t, tc.works)
			prompt := c.goOn(t, tc.told)
			if !wholeAgain(prompt) && !strings.Contains(prompt, "Read the whole change with git diff origin/main...HEAD") {
				t.Errorf("the reviewer was asked as:\n%s", prompt)
			}
			if last := c.r.Last(); last.Kept > 0 || last.Review.Since != "" || c.trials(t) != 2 {
				t.Errorf("tried in %d runs; the round = %+v", c.trials(t), last)
			}
			if trial := c.fk.get(t, "prompt-"+strconv.Itoa(c.calls+2)); strings.Contains(trial, "Try only what") {
				t.Errorf("it was not tried whole:\n%s", trial)
			}
		})
	}
}

func TestWhatTheUserAsksWhileItWorksCountsWhenItsRunDies(t *testing.T) {
	t.Parallel()
	for name, told := range map[string]string{"its computer is back": ComputerBack + ". Go on.", "its computer is resumed": PausedBack + ". Go on.", "its CI fails": ciFailed} {
		t.Run(name, func(t *testing.T) {
			c := approvedOnce(t)
			state := c.fk.state
			asked, died := false, make(chan Report, 1)
			c.task.Inbox = func() []string {
				if asked {
					return nil
				}
				asked = true
				return []string{"Add the median too."}
			}
			c.task.Progress = func(r Report) {
				// The last kamar knows of a run that dies as soon as its agent hears the user.
				if rd := r.Last(); asked && rd.Cut && len(died) == 0 {
					died <- r
					if err := os.WriteFile(filepath.Join(state, "heard"), nil, 0o644); err != nil {
						t.Error(err)
					}
				}
			}
			c.works(t, `for i in $(seq 100); do [ -f "$S/heard" ] && break; sleep 0.05; done; echo t > list_test.go; git add .; git commit --quiet -m fix`)
			c.goOn(t, ciFailed)
			select {
			case c.r = <-died:
			default:
				t.Fatal("kamar did not hear that the user asked for something until the agent ended")
			}
			if last := c.r.Last(); last.Approved != "" || last.Told != ciFailed || last.Agent.SessionID == "" {
				t.Errorf("the round it died in = %+v", last)
			}
			c.task.Inbox, c.task.Progress = nil, nil
			c.calls = c.count(t)
			c.works(t, "true")
			if prompt := c.goOn(t, told); !wholeAgain(prompt) {
				t.Errorf("the reviewer was asked as:\n%s", prompt)
			}
			if last := c.r.Last(); last.Kept > 0 || !last.Tried || last.Review.Since != "" {
				t.Errorf("the round = %+v", last)
			}
		})
	}
}

func TestATrialStandsOnlyWhenThereWasOne(t *testing.T) {
	r := Report{Rounds: []Round{{Number: 1, Tried: true, Verified: "summed by hand."}, {Number: 2, Kept: 1}, {Number: 3}, {Number: 4, Kept: 3},
		{Number: 5, Tried: true, Verified: "Not run: the port was taken."}, {Number: 6, Kept: 5}, {Number: 7, Tried: true}, {Number: 8, Kept: 7}}}
	for at, want := range []bool{false, true, false, false, false, false, false, false} {
		if got := r.TrialStands(at); got != want {
			t.Errorf("the trial stands for round %d = %v", at+1, got)
		}
	}
}

func TestAnApprovedChangeItsAgentDidNotTryIsTriedWhole(t *testing.T) {
	t.Parallel()
	c := approvedOnce(t)
	for name, verified := range map[string]string{"it says so": "not run: the port was taken.", "it does not say": ""} {
		t.Run(name, func(t *testing.T) {
			c := *c
			c.r.Rounds = slices.Clone(c.r.Rounds)
			c.r.Rounds[0].Verified = verified
			trials := c.trials(t)
			c.calls = c.count(t)
			c.works(t, "echo t >> list_test.go; git add .; git commit --quiet -m fix")
			prompt := c.goOn(t, ciFailed)
			if last := c.r.Last(); last.Kept > 0 || !last.Tried || last.TriedSince != "" || last.Review.Since != c.at || c.trials(t) != trials+1 {
				t.Errorf("tried in %d runs; the round = %+v", c.trials(t)-trials, last)
			}
			if trial := c.fk.get(t, "prompt-"+strconv.Itoa(c.calls+2)); strings.Contains(trial, "was tried whole") {
				t.Errorf("the trial was asked as:\n%s", trial)
			}
			if strings.Contains(prompt, "it tried the change as approved") || !strings.Contains(prompt, "The agent says it tried the change this way: summed again.") {
				t.Errorf("the reviewer was told of the trial as:\n%s", prompt)
			}
		})
	}
}

func TestANewTaskIsReviewedWhole(t *testing.T) {
	c := approvedOnce(t)
	if prompt := c.fk.get(t, "prompt-3"); !wholeAgain(prompt) {
		t.Errorf("the reviewer was asked as:\n%s", prompt)
	}
	if rd := c.r.Last(); rd.Approved != "" || rd.Kept > 0 || rd.Review.Since != "" {
		t.Errorf("the round = %+v", rd)
	}
}

func TestARoundThatCameBackAndWasCutGoesOnFromTheApproval(t *testing.T) {
	t.Parallel()
	for name, back := range map[string]string{
		"its computer is back":                       ComputerBack + ". Go on.",
		"its computer is resumed":                    PausedBack + ". Go on.",
		"its computer is resumed, told its CI again": PausedBack + ".\n\n" + unfinishedBefore + "\n\n" + ciFailed,
	} {
		t.Run(name, func(t *testing.T) {
			c := approvedOnce(t)
			c.works(t, "echo t > list_test.go; git add .; git commit --quiet -m fix")
			c.goOn(t, ciFailed)
			last := &c.r.Rounds[1]
			last.Cut, last.Review = true, nil
			c.calls = c.count(t)
			c.works(t, "true")
			prompt := c.goOn(t, back)
			if !strings.Contains(prompt, "approved it at commit "+c.at) || !strings.Contains(readSince(t, c, prompt), "list_test.go") {
				t.Errorf("the reviewer was asked as:\n%s", prompt)
			}
			if got := c.r.Last(); !c.r.Done() || got.Kept != 1 || got.Review.Since != c.at || c.trials(t) != 1 {
				t.Errorf("tried in %d runs; the round = %+v", c.trials(t), got)
			}
		})
	}
}

func TestWhatIsNotTheUsersLeavesTheApprovalStanding(t *testing.T) {
	t.Parallel()
	for name, told := range map[string]string{
		"its secret is stored":           stored,
		"it goes on":                     store.UserChose + "Go on where it was\n\n" + store.CutGoOn,
		"it goes on, told its CI again":  store.UserChose + "Go on where it was\n\n" + wentOn + ciFailed,
		"it goes on, its secret unheard": store.UserChose + "Go on where it was\n\n" + wentOn + stored,
	} {
		t.Run(name, func(t *testing.T) {
			c := approvedOnce(t)
			c.cameBackAnd(true)
			if _, say, ok := strings.Cut(told, "Go on where it was\n\n"); ok {
				c.stopped(say)
			}
			c.works(t, "echo t > list_test.go; git add .; git commit --quiet -m fix")
			if prompt := c.goOn(t, told); !strings.Contains(prompt, "approved it at commit "+c.at) {
				t.Errorf("the reviewer was asked as:\n%s", prompt)
			}
			if last := c.r.Last(); last.Kept != 1 || last.Review.Since != c.at {
				t.Errorf("the round = %+v", last)
			}
		})
	}
}

func TestAnotherRoundOfAChangeThatCameBackKeepsToWhatChanged(t *testing.T) {
	t.Parallel()
	c := approvedOnce(t)
	c.f.Limits.Rounds = 1
	c.works(t, "echo x > sum.go; git add .; git commit --quiet -m fix")
	c.fk.set(t, "verdict-2", "major")
	c.goOn(t, ciFailed)
	if !c.r.NeedsHuman || c.r.Decision == nil {
		t.Fatalf("report = %+v", c.r)
	}
	c.calls = c.count(t)
	c.works(t, "echo y > sum.go; git add .; git commit --quiet -m fix")
	prompt := c.goOn(t, c.r.Decision.Chosen(1, ""))
	if !strings.Contains(prompt, "approved it at commit "+c.at) || !strings.Contains(prompt, "the major problem") {
		t.Errorf("the reviewer was asked as:\n%s", prompt)
	}
	if got := c.r.Last(); !c.r.Done() || got.Review.Since != c.at {
		t.Errorf("the round = %+v", got)
	}
}

func TestALaterRoundOfAChangeThatCameBackIsReviewedWholeOnceItsApprovalIsNoStart(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, verdict, second string
		says                  bool
	}{
		{name: "more changed than was approved", verdict: "major", second: `printf '1\n2\n3\n' > sum.go`},
		{name: "the user asked for changes", verdict: "major", second: "echo y > sum.go", says: true},
		{name: "the user asked for changes at its minor findings", verdict: "minor", second: "echo y > sum.go", says: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := approvedOnce(t)
			second, heard := filepath.Join(c.fk.state, "second"), filepath.Join(c.fk.state, "heard")
			wait := ""
			if tc.says {
				wait = `touch "$S/second"; until [ -f "$S/heard" ]; do sleep 0.05; done; `
				c.task.Inbox = func() []string {
					if _, err := os.Stat(second); err != nil {
						return nil
					}
					if _, err := os.Stat(heard); err == nil || os.WriteFile(heard, nil, 0o644) != nil {
						return nil
					}
					return []string{"Add the median too."}
				}
			}
			c.works(t, `if [ -f sum.go ]; then `+wait+tc.second+`; else echo x > sum.go; fi; git add .; git commit --quiet -m fix`)
			c.fk.set(t, "verdict-2", tc.verdict)
			if first := c.goOn(t, ciFailed); !strings.Contains(first, "approved it at commit "+c.at) {
				t.Fatalf("its first reviewer was asked as:\n%s", first)
			}
			var prompt string
			for n := c.calls + 1; n <= c.count(t); n++ {
				if p := c.fk.get(t, "prompt-"+strconv.Itoa(n)); strings.Contains(p, "You are reviewing a change") {
					prompt = p
				}
			}
			if !strings.Contains(prompt, "Read the whole change with git diff origin/main...HEAD") || !strings.Contains(prompt, "the "+tc.verdict+" problem") ||
				strings.Contains(prompt, "do not raise new points") || strings.Contains(prompt, "approved it at commit") {
				t.Errorf("the reviewer was asked as:\n%s", prompt)
			}
			if last := c.r.Last(); !c.r.Done() || len(c.r.Rounds) != 3 || c.r.Rounds[1].Review.Since != c.at || last.Review.Since != "" || last.Kept > 0 {
				t.Errorf("report = %+v", c.r)
			}
		})
	}
}

func TestATrialOfOnlyWhatChangedAddsToTheOneOfTheApprovedChange(t *testing.T) {
	t.Parallel()
	c := approvedOnce(t)
	c.works(t, "echo x > sum.go; git add .; git commit --quiet -m fix")
	c.goOn(t, ciFailed)
	for language, want := range map[string]string{
		"":        "## Verified\n\nsummed by hand.\n\nWhat changed since was tried on its own: summed again.\n",
		"español": "\n\nsummed by hand.\n\nLo que cambió después se probó aparte: summed again.\n",
	} {
		if body := prBody(c.r, c.task, language, "", nil); !strings.Contains(body, want) {
			t.Errorf("the pull request says:\n%s", body)
		}
	}
	// The one that comes back again stands on both, for its reviewer too.
	c.calls = c.count(t)
	c.works(t, "echo t > list_test.go; git add .; git commit --quiet -m again")
	if prompt := c.goOn(t, ciFailed); !strings.Contains(prompt, "stands, since nothing that runs changed in it since: summed by hand.\nsummed again.\n") {
		t.Errorf("the reviewer was told of the trials as:\n%s", prompt)
	}
}

func TestATrialOfOnlyWhatChangedSaysSoWhenItHasTheChangeReadWhole(t *testing.T) {
	c := approvedOnce(t)
	c.fk.set(t, "implementer", `S="`+c.fk.state+`"
if grep -q "Now try it end to end" "$S/prompt-$(cat "$S/count")"; then
	echo summed > "$KAMAR_EVIDENCE/log.md"; printf '1\n2\n3\n4\n' > sum.go; git add .; git commit --quiet -m more; exit
fi
echo x > sum.go; git add .; git commit --quiet -m fix
`)
	prompt := c.goOn(t, ciFailed)
	if trial := c.fk.get(t, "prompt-"+strconv.Itoa(c.calls+2)); !strings.Contains(trial, "Try only what is affected by what changed since") {
		t.Fatalf("the trial was asked as:\n%s", trial)
	}
	if last := c.r.Last(); !wholeAgain(prompt) || last.Review.Since != "" || last.TriedSince != c.at {
		t.Errorf("the round = %+v; its reviewer was asked as:\n%s", last, prompt)
	}
	if !strings.Contains(prompt, "as approved at commit "+c.at+" this way: summed by hand.\nIts last trial was not of the whole change, only of what changed since. It says of it: summed again.\n") {
		t.Errorf("the reviewer was told of the trials as:\n%s", prompt)
	}
	if body := prBody(c.r, c.task, "", "", nil); !strings.Contains(body, "## Verified\n\nsummed by hand.\n\nWhat changed since was tried on its own: summed again.\n") {
		t.Errorf("the pull request says:\n%s", body)
	}
}

func TestAChangeThatComesBackTwiceStandsOnItsLastTrial(t *testing.T) {
	t.Parallel()
	c := approvedOnce(t)
	c.works(t, "echo t > list_test.go; git add .; git commit --quiet -m fix")
	c.goOn(t, ciFailed)
	at := c.r.Last().Review.Head
	c.calls = c.count(t)
	c.works(t, "echo t >> list_test.go; git add .; git commit --quiet -m again")
	c.fk.set(t, "verdict-3", "minor")
	prompt := c.goOn(t, ciFailed)
	if !strings.Contains(prompt, "approved it at commit "+at) || !strings.Contains(prompt, "summed by hand.") {
		t.Errorf("the reviewer was asked as:\n%s", prompt)
	}
	if len(c.r.Rounds) != 4 || !c.r.Done() || c.r.Rounds[2].Kept != 1 || !c.r.Last().Minors || c.r.Last().Review.Since != at || c.trials(t) != 1 {
		t.Fatalf("report = %+v", c.r)
	}
	if p := c.r.Proven(); p.Number != 1 {
		t.Errorf("the evidence map that stands is of round %d", p.Number)
	}
}

func TestWhichFilesMayRun(t *testing.T) {
	for file, want := range map[string]bool{
		"a/b.go": true, "a/b_test.go": false, "web/x.test.tsx": false, "api/openapi.spec.yaml": true, "tests/data.json": false,
		"test_x.py": false, "src/latest.py": true, "README.md": false, "docs/a/shot.png": false, "web/logo.png": true,
		"requirements.txt": true, "docs/notes.txt": false, "plugin/skills/x/SKILL.md": true, "CLAUDE.md": true, "LICENSE": false,
		"cmd/test/main.go": true, "app/tests/page.tsx": true, "web/e2e/server.js": true, "web/e2e/login.spec.ts": false, "e2e/login.js": false,
		"internal/x/testdata/in.json": false, "ui/src/__tests__/setup.ts": false,
		"src/content/blog/post.md": true, "internal/assistant/system.md": true, "content/docs/start.md": true, "AGENTS.md": true, "web/SKILL.md": true,
		"NOTES.md": false, "docs/a/guide.md": false, "web/README.md": false, "web/CHANGELOG.md": false, "plugin/skills/x/README.md": true,
		"Makefile": true, ".env": true, "strings/es.json": true, ".github/workflows/ci.yml": true,
	} {
		if got := mayRun(file); got != want {
			t.Errorf("mayRun(%q) = %v", file, got)
		}
	}
}
