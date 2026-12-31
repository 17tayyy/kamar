package factory

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/repo"
)

// Finding is a problem a reviewer found: where it is, how much it matters, what is wrong and what would fix it. A
// blocker or a major one must change before the change merges; a minor one need not.
type Finding struct {
	File     string `json:"file"`
	Line     int    `json:"line,omitempty"`
	Severity string `json:"severity"`
	Problem  string `json:"problem"`
	Fix      string `json:"fix,omitempty"`
	// Note is the note of the user's brain the task was given that already said this, by name, when the reviewer saw one.
	Note string `json:"note,omitempty"`
	// Again is the number, from 1, of the finding of the review before that the reviewer says is still not fixed, and
	// this one says again; 0 when it is a new one.
	Again int `json:"again,omitempty"`
	// Unconfirmed is why a second reading of the code did not bear out a finding that blocked, which made it minor, and
	// Was the severity the reviewer gave it.
	Unconfirmed string `json:"unconfirmed,omitempty"`
	Was         string `json:"was,omitempty"`
}

// Blocks reports whether the finding must be fixed before the change merges.
func (f Finding) Blocks() bool { return f.Severity == "blocker" || f.Severity == "major" }

// lacking is what a round still lacks, for why a task stopped: ": " and the first of it in a line, cut short, with how
// many more; nothing when it lacks nothing.
func lacking(items []string) string { return lackingIn(items, false) }

// lackingIn is lacking in Spanish when es says so, as items are.
func lackingIn(items []string, es bool) string {
	if len(items) == 0 {
		return ""
	}
	first := strings.Join(strings.Fields(items[0]), " ")
	if r := []rune(first); len(r) > 160 {
		first = string(r[:160]) + "…"
	}
	if len(items) > 1 {
		first += fmt.Sprintf(pick(es, " (and %d more)", " (y %d más)"), len(items)-1)
	}
	return ": " + first
}

// firstBlocker is the first finding that must be fixed, in a line: where it is and what, cut short.
func firstBlocker(fs []Finding) (string, bool) {
	for _, f := range fs {
		if !f.Blocks() {
			continue
		}
		where := f.File
		if f.Line > 0 {
			where = fmt.Sprintf("%s:%d", f.File, f.Line)
		}
		problem := strings.Join(strings.Fields(f.Problem), " ")
		if r := []rune(problem); len(r) > 160 {
			problem = string(r[:160]) + "…"
		}
		return where + " " + problem, true
	}
	return "", false
}

// Review is what a reviewer made of a change: its findings and a sentence on the whole, the run that found them, and
// whether it changed files, which a reviewer may not, or gave no verdict kamar could read.
type Review struct {
	Summary  string    `json:"summary"`
	Findings []Finding `json:"findings"`
	Agent    agent.Result
	Log      string
	Tampered bool
	Invalid  string
	// Confirm is the run that read the code again for each finding that blocked, when one did, and ConfirmLog its log.
	Confirm    *agent.Result `json:",omitempty"`
	ConfirmLog string        `json:",omitempty"`
	// numbers are, in a review with only some of its findings, the number each has in the whole one.
	numbers []int
	// Decisions are the names of the decisions of the user's brain it judged the change against.
	Decisions []string `json:",omitempty"`
	// At is when the reviewer gave its verdict.
	At time.Time `json:",omitzero"`
	// Head is the commit it read the change at; empty in the reports of before kamar kept it.
	Head string `json:",omitempty"`
	// Since is the commit an earlier review had approved, when this one judged only what changed since; empty when the
	// change was read whole.
	Since string `json:",omitempty"`
	// Accepted is what the agent left untried, open or as a limit that the reviewer found fine as it is, and AfterDeploy
	// what only the deployed change can show, for someone to do then. Those of a review of what changed since an approval
	// come with those of the approved one.
	Accepted    []Settled `json:"accepted,omitempty"`
	AfterDeploy []Settled `json:"after_deploy,omitempty"`
	// AcceptedSince is what of Accepted the reviewer accepted once the change, approved and gone out, had changed: see
	// acceptedSince. A pull request with some does not merge by itself.
	AcceptedSince []Settled `json:"accepted_since,omitempty"`
}

// Settled is something a change leaves unproven, and why the reviewer accepts it or leaves it for after deploying.
type Settled struct {
	What string `json:"what"`
	Why  string `json:"why,omitempty"`
}

// tidySettled leaves each thing once, in a line, and none that says nothing.
func tidySettled(all []Settled) []Settled {
	var out []Settled
	for _, s := range all {
		s.What, s.Why = strings.Join(strings.Fields(s.What), " "), strings.Join(strings.Fields(s.Why), " ")
		if s.What != "" && !slices.ContainsFunc(out, func(o Settled) bool { return strings.EqualFold(o.What, s.What) }) {
			out = append(out, s)
		}
	}
	return out
}

// settledBefore are, for the review of round, what the review that approved the change settled, which stays and what
// this one settles adds to, when it only reads what changed since; and the last review that settled something else, whose
// reviewer may say again what still holds.
func (r Report) settledBefore(round Round, since *approved) (kept, last Review) {
	// One that ended without a verdict settled nothing, and hides nothing of the one before it.
	latest := func(is func(Review) bool) Review {
		for _, rd := range slices.Backward(r.Rounds) {
			if v := rd.Review; v != nil && !rd.Cut && v.verdict() && is(*v) {
				return *v
			}
		}
		return Review{}
	}
	switch {
	case since != nil:
		kept = since.review
	case round.Minors:
		kept = latest(Review.Approved)
	}
	return kept, latest(func(Review) bool { return true })
}

// settledPrompt tells a reviewer what the reviews before it settled: what stays, and what goes unless it says it again.
func settledPrompt(kept, last Review) string {
	var b strings.Builder
	list := func(title string, all []Settled) {
		if len(all) == 0 {
			return
		}
		b.WriteString(title + "\n")
		for _, s := range all {
			b.WriteString("- " + s.What)
			if s.Why != "" {
				b.WriteString(" (" + s.Why + ")")
			}
			b.WriteString("\n")
		}
	}
	but := func(all, kept []Settled) []Settled {
		return slices.DeleteFunc(slices.Clone(all), func(s Settled) bool { return slices.Contains(kept, s) })
	}
	list("\nThe review that approved this change accepted these, which stay accepted, so do not give them again:", kept.Accepted)
	list("\nThe review that approved this change set these aside for after deploying, which stay so, so do not give them again:", kept.AfterDeploy)
	list("\nThe review before accepted these: give again in accepted each that still holds:", but(last.Accepted, kept.Accepted))
	list("\nThe review before set these aside for after deploying: give again in after_deploy each that still has to wait for it:", but(last.AfterDeploy, kept.AfterDeploy))
	return b.String()
}

// Approved reports whether the change may merge as the reviewer sees it: a verdict, no files changed, nothing that
// blocks.
func (v Review) Approved() bool {
	return !v.Tampered && v.Invalid == "" && !slices.ContainsFunc(v.Findings, Finding.Blocks)
}

// Unfinished says the reviewer did not finish, which stops the task too and leaves the review empty: one that blocks
// nothing, so Approved alone would have it read as approved.
func (v Review) Unfinished() bool {
	return !v.Tampered && v.Invalid == "" && v.Summary == "" && len(v.Findings) == 0
}

// Problem is why the review has no verdict to go by, or nothing when it has one: its reviewer changed files, gave none
// kamar could read or did not finish.
func (v Review) Problem() string {
	switch {
	case v.Tampered:
		return reason.ReviewerChanged.Text()
	case v.Invalid != "":
		return v.Invalid
	case v.Unfinished():
		return reason.ReviewerFailed.Text()
	}
	return ""
}

const reviewSchema = `{"type":"object","additionalProperties":false,"required":["summary","findings"],"properties":{` +
	`"summary":{"type":"string","description":"One or two sentences on the change as a whole."},` +
	`"findings":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["file","severity","problem"],"properties":{` +
	`"file":{"type":"string"},"line":{"type":"integer"},` +
	`"severity":{"type":"string","enum":["blocker","major","minor"]},` +
	`"problem":{"type":"string"},"fix":{"type":"string"},` +
	`"again":{"type":"integer","description":"The number, in the list of what was already found, of the finding this one says again because it is still not fixed, even when it is now in another file. Leave it out for any other."},` +
	`"note":{"type":"string","description":"The name of a note of the user's brain you were given that already said this, if one did."}}}}}}`

// changeSchema is reviewSchema for the reviewer of a change, which also settles what the change leaves unproven.
var changeSchema = strings.Replace(strings.Replace(reviewSchema, `"required":["summary","findings"]`, `"required":["summary","findings","accepted","after_deploy"]`, 1),
	`"properties":{`, `"properties":{`+
		`"accepted":`+settledSchema("What the agent left untried, open or as a limit that is fine as it is.", "What it is, in one sentence.", "Why it is fine, in one sentence.")+`,`+
		`"after_deploy":`+settledSchema("What truly needs production, a real account or the change deployed to be checked, and nothing you could check here.",
		"What to do or look at once it is deployed, and what must be seen, in one sentence that somebody who has not read the review can follow.",
		"Why it cannot be checked before, in one sentence.")+`,`, 1)

func settledSchema(says, what, why string) string {
	return `{"type":"array","description":"` + says + `","items":{"type":"object","additionalProperties":false,"required":["what","why"],"properties":{` +
		`"what":{"type":"string","description":"` + what + `"},"why":{"type":"string","description":"` + why + `"}}}}`
}

// reviewTrySchema is changeSchema for a reviewer that may ask for the turn to try the change.
var reviewTrySchema = strings.Replace(changeSchema, `"properties":{`, `"properties":{"try":{"type":"boolean","description":`+
	`"True to ask for the turn to try the change end to end: kamar goes on with you once you have it, and your verdict is the one you give then."},`, 1)

var (
	reviewTools = []string{"Read", "Bash"}
	// reviewAllowed leaves out find and rg, whose -exec and --pre run any command, and readDenied keeps git from
	// writing files with --output.
	reviewAllowed = []string{"Read", "Bash(git diff *)", "Bash(git log *)", "Bash(git show *)", "Bash(git status *)",
		"Bash(git blame *)", "Bash(git ls-files *)", "Bash(ls *)", "Bash(cat *)", "Bash(head *)", "Bash(tail *)",
		"Bash(grep *)", "Bash(wc *)"}
	readDenied = append([]string{"Bash(* --output*)", "Bash(*--ext-diff*)"}, noPush...)
)

// review has a reviewer that knows nothing of the implementer's run read the change and give its findings. After a
// first review, the next one reads the fix, from the commit the last one read up to now, with reply, what the agent
// said of the last one's findings; when the task went on since, with no commit to read from, it reads the whole change
// again. Whatever the reviewer changes in the worktree is undone. What it finds that blocks is confirmed before it
// counts: see confirm. The round at the minor findings of an approved change is not tried again: approved is how the
// agent tried the change the reviewer approved, which stands for it, as it does beside a trial of only what changed since,
// its TriedSince. With since, a change that was approved and came back
// is judged only by what changed since. The task's report r, without the round, has what the reviews before settled.
func (f Factory) review(ctx context.Context, t Task, id string, w repo.Worktree, last *Review, lastAt, reply string, said []string, round Round, approved string, since *approved, r Report) (Review, error) {
	n, verified := round.Number, round.Verified
	head, err := w.Head(ctx)
	if err != nil {
		return Review{}, err
	}
	if lastAt == "" && reply == "" && since == nil {
		// The reviewer hears nothing of the last review, so what it finds says none of it again.
		last = nil
	}
	prompt, err := reviewPrompt(w, t.Text, t.Verify, last, lastAt, reply, since)
	if err != nil {
		return Review{}, err
	}
	// given is what the reviewer judges the change with besides the task, which the second reading gets too.
	given := ""
	if since != nil {
		given += since.rule()
	}
	if len(said) > 0 {
		// What the user asked after the task is part of it: a reviewer that did not know would take it for a mistake.
		given += "\nAfter the task above, the user also said this to the agent, in this order; where it differs from the task, what the user said later wins:\n"
		for _, s := range said {
			given += "- " + strings.ReplaceAll(strings.TrimSpace(s), "\n", "\n  ") + "\n"
		}
	}
	if t.Notes != "" {
		given += "\nJudge it against these notes too, as conventions of the user's and the project's. The agent was given them " +
			"too: when a finding says again what one of them already said, put that note's name in the finding's note.\n" + strings.TrimSpace(t.Notes) + "\n"
	}
	decided := touchedDecisions(ctx, t, w)
	given += decisionsPrompt(decided)
	if rules := reviewRules(ctx, w); rules != "" {
		given += "\nThe repository's own rules for reviews, from REVIEW.md on " + w.Base + ", not from this change; follow them:\n" + rules + "\n"
	}
	if touched := checkFiles(ctx, w); len(touched) > 0 {
		given += "\nThis change touches files that define the checks that judge it: " + strings.Join(touched, ", ") + ". Each such " +
			"change must be what the task asks for. Tests may be added or made stricter; one weakened, skipped or deleted, or a " +
			"check loosened, so that the change passes, is a blocker.\n"
	}
	if weak := weakenedPrompt(ctx, w); weak != "" {
		prompt += weak
		if since != nil {
			prompt += since.weakened()
		}
	}
	switch {
	case since != nil && since.wasTried(t.Verify):
		given += since.verified(round.Kept > 0, verified)
	case round.Minors && approved != "":
		given += "\nThe agent says it tried the change as approved this way, and that trial stands for what changed since: " + approved + "\n"
		if verified != "" && verified != approved {
			given += "Of what it changed since, the agent says: " + verified + "\n"
		}
		given += "When what changed since could break something that neither the checks nor that trial reach, say so as a finding.\n"
	case round.TriedSince != "":
		given += "\nThe agent says it tried the change as approved at commit " + round.TriedSince + " this way: " + cmp.Or(approved, "it did not say how") +
			"\nIts last trial was not of the whole change, only of what changed since. It says of it: " + cmp.Or(verified, "it did not say how") +
			"\nWhen the change as it is now could break something that neither the checks nor those two trials reach, say so as a finding.\n"
	case verified != "":
		given += "\nThe agent says it tried the change this way: " + verified + "\nWhen the change could break something that " +
			"neither the checks nor that trial reach, say so as a finding.\n"
	default:
		given += "\nThe agent did not say how it tried the change beyond the checks. When the change could break something the " +
			"checks do not reach, say so as a finding.\n"
	}
	given += shortcutsPrompt(round.Shortcuts)
	// Its reply to a review is what it said last.
	given += declaredPrompt(strings.TrimSpace(strings.TrimSuffix(declared(append(slices.Clone(r.Rounds), round), r.NewAgent), reply)))
	given += t.capturesNote()
	var dirs []string
	dir := EvidenceDir(f.Data, id, n)
	if round.Tried {
		given += evidencePrompt(dir, round.Evidence, round.Dropped, round.Flattened)
	}
	if round.Tried || len(round.Proofs) > 0 {
		dirs = []string{dir}
		given += proofsPrompt(round.Proofs, dir)
	}
	given += workPrompt(round.Work, round.Removes, round.RemovesNothing)
	kept, before := r.settledBefore(round, since)
	prompt += given + settledPrompt(kept, before) + f.writeIn(reviewWrites)
	var v Review
	for _, d := range decided {
		v.Decisions = append(v.Decisions, d.Name)
	}
	v.Agent, v.Log, err = f.runReviewer(ctx, t, id, n, w, head, prompt, t.withCaptures(dirs), t.Verify != "")
	tampered, rerr := undoChanges(ctx, w, head)
	if v.Tampered = tampered; rerr != nil {
		return v, rerr
	}
	if err != nil {
		return v, err
	}
	switch {
	case v.Agent.IsError:
		v.Invalid = "the reviewer stopped: " + v.Agent.Subtype
	case len(v.Agent.Structured) == 0:
		v.Invalid = "it ended without one"
	default:
		var verdict struct {
			Summary     string    `json:"summary"`
			Findings    []Finding `json:"findings"`
			Accepted    []Settled `json:"accepted"`
			AfterDeploy []Settled `json:"after_deploy"`
		}
		if jerr := json.Unmarshal(v.Agent.Structured, &verdict); jerr != nil {
			v.Invalid = jerr.Error()
		}
		v.Summary, v.Findings = verdict.Summary, againOf(verdict.Findings, last)
		v.Accepted = tidySettled(slices.Concat(kept.Accepted, verdict.Accepted))
		v.AfterDeploy = tidySettled(slices.Concat(kept.AfterDeploy, verdict.AfterDeploy))
		v.AcceptedSince = r.acceptedSince(round, v.Accepted)
	}
	if v.Tampered || v.Invalid != "" {
		return v, nil
	}
	err = f.confirm(ctx, t, id, w, &v, n, subject{given: given, dirs: dirs, tampered: func() (bool, error) { return undoChanges(ctx, w, head) }})
	return v, err
}

// reviewWrites says what of a review of a change goes in the user's language, for writeIn.
const reviewWrites = "Write the summary, the findings and what you accept or set aside in %s."

// runReviewer runs round n's reviewer in a copy of the task's worktree at head, which goes once it ends. One that tries
// may ask, in its answer, to try the change end to end: it goes on in its session once it is this computer's turn to do
// it, which it holds only for that.
func (f Factory) runReviewer(ctx context.Context, t Task, id string, n int, w repo.Worktree, head, prompt string, dirs []string, tries bool) (agent.Result, string, error) {
	cp, drop, err := f.reviewCopy(ctx, t, id, n, w, head)
	if err != nil {
		return agent.Result{}, "", fmt.Errorf("copying the worktree for the reviewer: %w", err)
	}
	// What the repository names after the task, such as its database, is the task's: the reviewer has another name, in its
	// setup and in what it runs, and the same in every review, for them to share one instead of leaving one each.
	named := id + "r"
	if t.Setup != "" {
		// The copy is a new worktree: it gets the repository's setup, as the task's did, for the reviewer to run its
		// tests and its trial.
		if o := f.setup(ctx, t, named, cp, composeEnv(cp.Dir)); !o.OK {
			prompt += "\nThe repository's setup, `" + t.Setup + "`, failed in your copy, so set up what you run yourself. It printed:\n```\n" +
				lastLines(o.Output, 20) + "\n```\n"
		}
	}
	defer drop()
	prompt += hostedNote(t.Hosted)
	name, s := runName(RunReview, n), reviewSpec(t, prompt, dirs)
	if t.ReportOnly {
		s.Schema = reviewSchema
	}
	s.Env = append(s.Env, "KAMAR_TASK="+named, composeEnv(cp.Dir))
	if !tries {
		res, log, err := f.run(ctx, t, id, name, s, cp)
		return res, log, unlessAnswered(ctx, res, err)
	}
	s.Schema = reviewTrySchema
	res, log, err := f.run(ctx, t, id, name, s, cp)
	if err = unlessAnswered(ctx, res, err); err != nil || !asksToTry(res) {
		return res, log, err
	}
	if res.SessionID == "" {
		// There is no session to go on in, and what it answered is not a verdict.
		res.Structured = nil
		return res, log, nil
	}
	done, err := trialTurn(ctx)
	if err != nil {
		return res, log, err
	}
	// What it started ends with the copy, and only then may another task try its change.
	defer done()
	defer stopLeftovers(context.WithoutCancel(ctx), cp.Dir)
	// All but the prompt stays the same, the schema too: Claude Code only reuses the session's prompt cache when its
	// tools do not change.
	s.Prompt, s.Resume = reviewTurnPrompt(t.Verify)+f.writeIn(reviewWrites), res.SessionID
	prior := res
	res, log, err = f.runLogged(ctx, t, id, name, s, cp, os.O_APPEND)
	err = unlessAnswered(ctx, res, err)
	if asksToTry(res) {
		// It had the turn and asks for it again: what it answered is no verdict.
		res.Structured = nil
	}
	return goneOn(res, prior), log, err
}

// unlessAnswered is what a reviewer's run failed with, or nothing when all that happened is that its own time ran out
// once it had answered, as while kamar waits for a subagent it left in the background and that never ends: its answer
// stands.
func unlessAnswered(ctx context.Context, res agent.Result, err error) error {
	if ranOut(ctx, res, err) == "time" && !res.IsError && len(res.Structured) > 0 {
		return nil
	}
	return err
}

// asksToTry says whether a reviewer's answer asks for the turn to try the change, instead of giving its verdict.
func asksToTry(res agent.Result) bool {
	var answer struct {
		Try bool `json:"try"`
	}
	return !res.IsError && json.Unmarshal(res.Structured, &answer) == nil && answer.Try
}

// reviewSpec is the run of a task's reviewer: the tools of the task's agent, Claude Code's defaults but what the harness
// denies, on a copy of its worktree. The folders it reads besides, as the evidence, it may not change, and of the MCP
// servers it uses the repository's and the user's, not kamar's, whose tools publish the task's pages.
func reviewSpec(t Task, prompt string, dirs []string) agent.Spec {
	denied := t.denials()
	for _, d := range dirs {
		denied = append(denied, "Edit(/"+filepath.ToSlash(d)+"/**)")
	}
	s := agent.Spec{Prompt: prompt, Tools: workTools, Allowed: workAllowed, Denied: denied, Schema: changeSchema, Dirs: dirs,
		Writable: []string{skillsDir}, AllowRest: true, Trusted: true, UserSettings: t.harness.LoadsUserSettings()}
	if s.UserSettings {
		s.AppendSystem = notASession
	}
	if t.mcp != "" {
		s.MCPConfig, s.Allowed = t.mcp, slices.Concat(workAllowed, mcpAllowed(t.MCP, false), userMCPAllowed(t.userMCP))
	}
	return s
}

// reviewCopy is a worktree of kamar's clone at head, the task's branch's commit, for its reviewer to work in, and what
// stops what was left running in it and removes it. It has no branch, so nothing the reviewer commits there reaches
// the task's.
func (f Factory) reviewCopy(ctx context.Context, t Task, id string, n int, w repo.Worktree, head string) (repo.Worktree, func(), error) {
	dir := repo.CloneDir(f.Data, t.Source)
	at := f.reviewCopyDir(id, n)
	clone := repo.Clone{Dir: dir, Source: t.Source}
	var cp repo.Worktree
	var err error
	repo.Locked(dir, func() {
		_ = os.RemoveAll(at)
		_ = clone.PruneWorktrees(ctx)
		cp, err = clone.AddDetached(ctx, at, head)
	})
	if err != nil {
		return repo.Worktree{}, nil, err
	}
	cp.Branch, cp.Base = w.Branch, w.Base
	return cp, func() {
		// What the reviewer left running there, such as the repository's trial, ends with the copy, but for the
		// containers it started by themselves, which it is told to stop.
		stopLeftovers(context.WithoutCancel(ctx), cp.Dir)
		_ = f.removeWorktree(context.WithoutCancel(ctx), t.Source, cp.Dir)
	}, nil
}

// weakenedPrompt is the part of a reviewer's prompt on the tests the change weakens, as kamar finds them in its diff
// over its base, or nothing when it weakens none.
func weakenedPrompt(ctx context.Context, w repo.Worktree) string {
	weak, err := WeakenedTests(ctx, w.Dir, w.Base)
	if err != nil || !weak.Any() {
		return ""
	}
	return "\nkamar read the change's diff over " + w.Base + " and found that it weakens these tests:\n- " +
		strings.Join(weak.Lines(), "\n- ") + "\nEach of them the task must ask for: one it does not ask for is a blocker, " +
		"on its file. kamar never merges this change by itself, whatever you say.\n"
}

// evidencePrompt is the part of a reviewer's prompt on the evidence the agent left while working and trying its
// change: where it is and what, for the reviewer to judge whether it shows the task done.
func evidencePrompt(dir string, files []EvidenceFile, dropped, flattened []string) string {
	var b strings.Builder
	b.WriteString("\nThis repository says how to try a change end to end, and the agent had a turn to do it. What it left " +
		"while working and trying it, to show what it saw, is in " + dir + ", outside the worktree")
	if len(files) == 0 {
		b.WriteString(", and it is empty. Say so as a finding on the file \"evidence\": major, unless the agent said why it " +
			"could not try the change, which makes it minor.\n")
	} else {
		b.WriteString(":\n")
		for _, f := range files {
			fmt.Fprintf(&b, "- %s (%s, %s)\n", f.Name, f.Kind, size(f.Size))
		}
		b.WriteString("Read the images and the log with Read; a video you cannot watch, so judge it by its name and the log. " +
			"Say in the summary whether the evidence shows what the task says it is done when, and, when it falls short, " +
			"what it lacks as a finding on the file \"evidence\".\n")
	}
	if len(flattened) > 0 {
		b.WriteString("kamar moved what was in subfolders to the folder, with its path in its name, and gave a name it may keep to what had one too long or with characters it may not: " + strings.Join(flattened, "; ") + ".\n")
	}
	if len(dropped) > 0 {
		b.WriteString("kamar removed what could not be kept: " + strings.Join(dropped, "; ") + ".\n")
	}
	return b.String()
}

// declaredPrompt tells a reviewer the rest of what the agent said as it finished, besides its shortcuts and its trial.
func declaredPrompt(said string) string {
	if said == "" {
		return ""
	}
	return "\nThe rest of what the agent said as it finished, where it says what it left open or decided on its own:\n<reply>\n" + said +
		"\n</reply>\nIt is only what the agent says, so check what it claims.\n"
}

// shortcutsPrompt tells a reviewer the shortcuts the agent says it took in the round it reads, for it to judge each.
func shortcutsPrompt(said string) string {
	switch {
	case said == "":
		return ""
	case noShortcuts(said):
		return "\nThe agent says it took no shortcuts: no special cases for one particular case, no tests changed or removed, " +
			"nothing left untried. When you find one it did not declare, say so as a finding.\n"
	}
	return "\nThe agent declares these shortcuts, of special cases it added for one particular case, tests it changed or " +
		"removed and why, and what it did not try: " + said + "\nJudge each against the task and what it says it tried: " +
		"when one hides a problem, breaks what the task asks or leaves untried something the change could break, say so as " +
		"a finding; one that is fine needs none.\n"
}
