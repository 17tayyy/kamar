package factory

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/repo"
)

// confirmTurns is the most turns the second reading of a review takes: it only looks at what the findings point at.
const confirmTurns = 40

// evidenceFile is the file a reviewer puts its findings on what the agent left to show its change on.
const evidenceFile = "evidence"

const confirmSchema = `{"type":"object","additionalProperties":false,"required":["verdicts"],"properties":{` +
	`"verdicts":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["finding","stands","why"],"properties":{` +
	`"finding":{"type":"integer","description":"The finding's number in the list."},` +
	`"stands":{"type":"boolean","description":"false only when what you read shows the finding is wrong."},` +
	`"why":{"type":"string","description":"One sentence on what you read, with its file and line."}}}}}}`

// subject is what a review judged, for the second reading of its findings: what the reviewer was given besides the
// task, in the same words, whether that is a report, the folders besides the worktree, and what says whether the reader
// changed the worktree.
type subject struct {
	given    string
	report   bool
	dirs     []string
	tampered func() (bool, error)
	// stranger says what was judged is the pull request of someone else, whose code nobody vouched for.
	stranger bool
}

// confirm has another agent read the code for each finding of v that blocks, and makes minor, with why, those it shows
// to be wrong. One it says nothing of stands, and all do when it ends without a verdict. It changes no file: when it
// does, the review counts as tampered with.
func (f Factory) confirm(ctx context.Context, t Task, id string, w repo.Worktree, v *Review, n int, j subject) error {
	var blocking []int
	for i, fd := range v.Findings {
		if fd.Blocks() {
			blocking = append(blocking, i)
		}
	}
	if len(blocking) == 0 {
		return nil
	}
	res, log, err := f.run(ctx, t, id, runName(RunReview, n, "confirm"), agent.Spec{
		Prompt: confirmPrompt(w, t.Text, v.Findings, blocking, j) + f.writeIn("Write each why in %s."),
		Tools:  reviewTools, Allowed: reviewAllowed, Denied: readDenied, Schema: confirmSchema, Dirs: t.withCaptures(j.dirs),
		MaxTurns: confirmTurns, Trusted: !j.stranger,
	}, w)
	v.Confirm, v.ConfirmLog = &res, log
	tampered, rerr := j.tampered()
	if rerr != nil {
		return rerr
	}
	if tampered {
		v.Tampered = true
	}
	if err != nil {
		if ctx.Err() != nil || agent.Unavailable(err) != nil {
			return err
		}
		return nil
	}
	var verdict struct {
		Verdicts []struct {
			Finding int    `json:"finding"`
			Stands  *bool  `json:"stands"`
			Why     string `json:"why"`
		} `json:"verdicts"`
	}
	if tampered || res.IsError || json.Unmarshal(res.Structured, &verdict) != nil {
		return nil
	}
	for _, d := range verdict.Verdicts {
		why := strings.Join(strings.Fields(d.Why), " ")
		if d.Finding < 1 || d.Finding > len(blocking) || d.Stands == nil || *d.Stands || why == "" {
			continue
		}
		if fd := &v.Findings[blocking[d.Finding-1]]; fd.Blocks() {
			fd.Was, fd.Severity, fd.Unconfirmed = fd.Severity, "minor", why
		}
	}
	return nil
}

func confirmPrompt(w repo.Worktree, task string, all []Finding, blocking []int, j subject) string {
	var b strings.Builder
	what, before := "the change on the branch "+w.Branch+", made from "+w.Base+", in this git worktree", "it merges"
	whole := "round of work"
	if j.stranger {
		what, whole = "the pull request another person opened, from the branch "+w.Branch+", which this git worktree is at", "round of its author's work, who is a person"
	}
	if j.report {
		what, before = "the report another agent wrote on the repository in this git worktree", "the user reads it"
	}
	fmt.Fprintf(&b, "Confirm the findings of a review: a reviewer read %s, and says that each finding below must be fixed "+
		"before %s. You wrote neither it nor the review, and you change nothing: you only read. A wrong finding costs a whole "+
		"%s.\n\nThe task it is for:\n%s\n", what, before, whole, strings.TrimSpace(task))
	if given := strings.TrimSpace(j.given); given != "" {
		b.WriteString("\nWhat the reviewer judged it with, as it was given it. What it says to judge, or to say as a finding, was for " +
			"the reviewer, not for you:\n<given>\n" + given + "\n</given>\n")
	}
	b.WriteString("\nThe findings:\n")
	var fs []Finding
	for _, i := range blocking {
		fs = append(fs, all[i])
	}
	b.WriteString(numberFindings(fs))
	look := "open the file it names and the code that calls it or that it calls, and see the change with git diff " + w.Base + "...HEAD -- <file>; " +
		"check one on what the agent said of its change, such as its maps, what it removes or its shortcuts, against that and the diff"
	wrong := "the code does not do what it says, the case is handled elsewhere, the task asks for it as it is, or it was already so before this change"
	if j.report {
		look = "read what it is about, the report, an issue it proposes or the decision it ends with, and check that against the code, its history or what the report cites"
		wrong = "what it is about does not say what the finding says, or already has what the finding misses, or the code bears it out"
	}
	b.WriteString("\nFor each, " + look + ". Then say whether it stands:\n" +
		"- It stands when what you read, or what the task asks, bears it out, or when what you can read does not settle it.\n" +
		"- The reviewer could run the code and you cannot: what it says it saw on running it stands unless what you read shows it saw wrong.\n" +
		"- It does not stand only when what you read shows it is wrong: " + wrong + ". Say what shows it, with its file and " +
		"line.\n\nDo not look for new problems, and do not judge how much a true one matters. Keep it short.\n")
	if len(j.dirs) > 0 {
		fmt.Fprintf(&b, "\nWhat the agent left to show its work, which a finding on the file %q is about, is in %s.\n", evidenceFile, strings.Join(j.dirs, ", "))
	}
	return b.String()
}

// undoChanges puts the worktree back at head when a reader, who may change nothing, changed it, and reports whether
// it did.
func undoChanges(ctx context.Context, w repo.Worktree, head string) (bool, error) {
	after, err := w.Head(ctx)
	if err != nil {
		return false, nil
	}
	dirty, derr := w.Dirty(ctx)
	if after == head && !dirty && derr == nil {
		return false, nil
	}
	return true, w.Restore(ctx, head)
}

// Open says the finding is one for the agent to fix or say why not: no second reading showed it wrong.
func (f Finding) Open() bool { return f.Unconfirmed == "" }

// Open are the findings of the review that no second reading showed wrong.
func (v Review) Open() []Finding {
	var open []Finding
	for _, f := range v.Findings {
		if f.Open() {
			open = append(open, f)
		}
	}
	return open
}

// asksForCode reports whether something that blocks asks for a change in the branch, and not only for better evidence,
// which a round can give without touching it.
func asksForCode(fs []Finding) bool {
	return slices.ContainsFunc(fs, func(f Finding) bool { return f.Blocks() && f.File != evidenceFile })
}

// leaves says an agent's reply names a finding of v by where it is, as it is asked to for each it leaves with why: a
// reason its reviewer has yet to judge.
func leaves(reply string, v Review) bool {
	return slices.ContainsFunc(v.Open(), func(f Finding) bool {
		where := f.File
		if f.Line > 0 {
			where += fmt.Sprintf(":%d", f.Line)
		}
		return where != "" && strings.Contains(withoutShortcuts(withoutVerified(reply)), where)
	})
}

// againOf are the findings of a verdict, with Again only where it names one of last, the review its reviewer was given,
// by its number in the whole of that review.
func againOf(fs []Finding, last *Review) []Finding {
	for i := range fs {
		switch n := fs[i].Again; {
		case last == nil || n < 1 || n > len(last.Findings):
			fs[i].Again = 0
		case last.numbers != nil:
			fs[i].Again = last.numbers[n-1]
		}
	}
	return fs
}

// repeated is the first finding that blocks in the review of the last round and that the agent already had a round to
// fix, whatever came between: one the reviewer says again, in whatever file it is now, or the same words on the same
// file. One that did not block before, as when a second reading showed it wrong, was never the agent's to fix.
func repeated(rounds []Round) (Finding, bool) {
	last := len(rounds) - 1
	for _, f := range rounds[last].Review.Findings {
		if f.Blocks() && (blockedBefore(rounds[:last], f) || sentBefore(rounds, f)) {
			return f, true
		}
	}
	return Finding{}, false
}

// blockedBefore follows what the reviewer says f says again, from a review to the one before it, to one that blocked.
func blockedBefore(before []Round, f Finding) bool {
	for i := len(before) - 1; i >= 0 && f.Again > 0; i-- {
		v := before[i].Review
		if v == nil || v.Summary == "" && len(v.Findings) == 0 {
			// None, or one that did not finish: no reviewer was given it.
			continue
		}
		if f.Again > len(v.Findings) {
			return false
		}
		if f = v.Findings[f.Again-1]; f.Blocks() {
			return true
		}
	}
	return false
}

// sentBefore reports whether a finding with the words and the file of f blocked in a round before the last and the next
// one was at it: a round the user started with words of their own is only at what those say.
func sentBefore(rounds []Round, f Finding) bool {
	for i, rd := range rounds[:len(rounds)-1] {
		if told := plain(rounds[i+1].Told); rd.Review == nil || told != "" && !strings.Contains(told, plain(f.Problem)) {
			continue
		}
		if slices.ContainsFunc(rd.Review.Findings, func(l Finding) bool {
			return l.Blocks() && l.File == f.File && plain(l.Problem) == plain(f.Problem)
		}) {
			return true
		}
	}
	return false
}

// anotherRound says the user had the task go on with the option of its decision that gives the agent another round at
// what stopped it, and whether the reply says something else besides, such as a note of theirs.
func (r Report) anotherRound(reply string) (picked, adds bool) {
	if r.Decision == nil {
		return false, false
	}
	for i, o := range r.Decision.Options {
		if say := strings.TrimSpace(o.Say); o.Do == DoGoOn && say != "" && strings.Contains(reply, say) {
			return true, strings.TrimSpace(strings.Replace(reply, r.Decision.Chosen(i+1, ""), "", 1)) != ""
		}
	}
	return false, false
}

// owes is what another round of a task that stopped goes on from: the review whose findings it is at, what it has to
// change in the branch, and the feedback with it. It owes nothing when the branch, now at head, moved since it stopped:
// what changed then is not what was judged.
func (r Report) owes(head string) (last *Review, owed int, feedback string) {
	j := r.Judged()
	lacks := len(j.Unproven) > 0 || len(j.Undone) > 0
	if r.ReportOnly {
		if lacks {
			return nil, owesMaps, ""
		}
		if j.Review == nil || j.Review.Approved() {
			return nil, owesNothing, ""
		}
		return j.Review, owesNothing, reportFeedback(*j.Review)
	}
	switch n := len(r.Log); {
	case n == 0 || r.Log[n-1].SHA != head:
		return nil, owesNothing, ""
	case !gates.Passed(j.Gates):
		return nil, owesGates, gateFeedback(j.Gates)
	case lacks:
		return nil, owesMaps, ""
	case j.Review == nil || j.Review.Approved():
		return nil, owesNothing, ""
	case asksForCode(j.Review.Findings):
		owed = owesReview
	}
	return j.Review, owed, reviewFeedback(*j.Review)
}

func plain(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
