package factory

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/17tayyy/kamar/internal/agent"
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

// confirm has another agent read the code for each finding of v that blocks, and makes minor, with why, those it shows
// to be wrong. One it says nothing of stands, and all do when it ends without a verdict. It changes no file: what it
// changes is undone, and the review counts as tampered with.
func (f Factory) confirm(ctx context.Context, t Task, id string, w repo.Worktree, head string, v *Review, said []string, round Round, dirs []string) error {
	var blocking []int
	for i, fd := range v.Findings {
		if fd.Blocks() {
			blocking = append(blocking, i)
		}
	}
	if len(blocking) == 0 {
		return nil
	}
	res, log, err := f.run(ctx, t, id, fmt.Sprintf("review-%d-confirm", round.Number), agent.Spec{
		Prompt: confirmPrompt(w, t.Text, v.Findings, blocking, said, dirs) + f.writeIn("Write each why in %s."),
		Tools:  reviewTools, Allowed: reviewAllowed, Denied: readDenied, Schema: confirmSchema, Dirs: dirs,
		MaxTurns: confirmTurns, Trusted: true,
	}, w)
	v.Confirm, v.ConfirmLog = &res, log
	tampered, rerr := undoChanges(ctx, w, head)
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

func confirmPrompt(w repo.Worktree, task string, all []Finding, blocking []int, said, dirs []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Confirm the findings of a review: a reviewer read the change on the branch %s, made from %s, in this git "+
		"worktree, and says that each finding below must be fixed before it merges. You wrote neither the change nor the "+
		"review, and you change nothing: you only read. A wrong finding costs a whole round of work.\n\nThe task the change "+
		"is for:\n%s\n", w.Branch, w.Base, strings.TrimSpace(task))
	if len(said) > 0 {
		b.WriteString("\nWhat the user said after it, in this order, which wins where it differs:\n")
		for _, s := range said {
			b.WriteString("- " + strings.ReplaceAll(strings.TrimSpace(s), "\n", "\n  ") + "\n")
		}
	}
	b.WriteString("\nThe findings:\n")
	for n, i := range blocking {
		fmt.Fprintf(&b, "%d. %s", n+1, strings.TrimPrefix(listFindings(all[i:i+1]), "- "))
	}
	fmt.Fprintf(&b, "\nFor each, open the file it names and the code that calls it or that it calls, and see the change with "+
		"git diff %s...HEAD -- <file>. Then say whether it stands:\n"+
		"- It stands when the code, or what the task asks, bears it out, or when what you can read does not settle it.\n"+
		"- It does not stand only when what you read shows it is wrong: the code does not do what it says, the case is "+
		"handled elsewhere, the task asks for it as it is, or it was already so before this change. Say what shows it, with "+
		"its file and line.\n\nDo not look for new problems, and do not judge how much a true one matters. Keep it short.\n", w.Base)
	if len(dirs) > 0 {
		fmt.Fprintf(&b, "\nWhat the agent left to show its change, which a finding on the file %q is about, is in %s.\n", evidenceFile, strings.Join(dirs, ", "))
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

// open says the finding is one for the agent to fix or say why not: no second reading showed it wrong.
func (f Finding) open() bool { return f.Unconfirmed == "" }

// asksForCode reports whether something that blocks asks for a change in the branch, and not only for better evidence,
// which a round can give without touching it.
func asksForCode(fs []Finding) bool {
	return slices.ContainsFunc(fs, func(f Finding) bool { return f.Blocks() && f.File != evidenceFile })
}

// repeated is the first finding that blocks in now that the agent already had a round to fix, since last: one the
// reviewer says is still not fixed, on a file that had one, or the same words on the same file.
func repeated(last *Review, now []Finding) (Finding, bool) {
	if last == nil {
		return Finding{}, false
	}
	for _, f := range now {
		if f.Blocks() && slices.ContainsFunc(last.Findings, func(l Finding) bool {
			return l.Blocks() && l.File == f.File && (f.Again || plain(l.Problem) == plain(f.Problem))
		}) {
			return f, true
		}
	}
	return Finding{}, false
}

func plain(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
