package factory

import (
	"cmp"
	"context"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// approved is the change as its reviewer had approved it before kamar had the task go on, because its pull request
// conflicts with its base, its base breaks it or its CI fails, and what changed since: all its reviewer and its trial
// are at.
type approved struct {
	review Review
	// tried is the round whose trial, evidence and maps stood for the change then, at its index, and evidence the folder
	// with them. ran says its agent tried the change, and did not only have a turn to.
	tried    Round
	ran      bool
	at       int
	evidence string
	since    repo.Since
}

// comesBack says whether what a task is told to go on with is kamar's, because its pull request conflicts with its
// base, its base breaks it or its CI fails, and whether it has something of the user's. It is neither when it only says
// that its computer is back, that the user paused it, moved it or stored its secret.
func comesBack(told string) (back, users bool) {
	told = strings.TrimSpace(told)
	for isBack(told) || strings.HasPrefix(told, MovedOn) {
		_, before, ok := strings.Cut(told, unfinishedBefore)
		if !ok {
			return false, false
		}
		told = strings.TrimSpace(before)
	}
	switch {
	case told == "":
		return false, false
	case reason.Tells(told, reason.SecretStored):
		// It is a paragraph, and what follows the user's.
		_, more, _ := strings.Cut(told, "\n\n")
		return false, strings.TrimSpace(more) != ""
	case reason.Tells(told, reason.CIFailed), reason.Tells(told, reason.BaseConflicts), reason.Tells(told, reason.BaseBroke):
		return true, false
	}
	return false, true
}

// approvedBefore is the review a task that goes on with told is read from: the one that approved the change, when kamar
// has it go on for what comesBack says and the user asked for nothing since, or the one the run it goes on with was
// read from. Nil when the change is read whole, as when a round since the approval was to be and no reviewer read it.
func (r Report) approvedBefore(told ...string) *Review {
	back := false
	for _, said := range told {
		b, users := comesBack(said)
		if users {
			return nil
		}
		back = back || b
	}
	if !back {
		if at := r.Last().Approved; at != "" {
			return r.approvedAt(at)
		}
		return nil
	}
	for _, rd := range slices.Backward(r.Rounds) {
		if v := rd.Review; v != nil && !rd.Cut && v.verdict() {
			if !v.Approved() || v.Head == "" {
				return nil
			}
			return v
		}
		if _, users := comesBack(rd.Told); users || rd.Approved == "" {
			return nil
		}
	}
	return nil
}

// approvedAt is the last review that approved the change as it was at a commit, nil when there is none.
func (r Report) approvedAt(commit string) *Review {
	if i := approvedIn(r.Rounds, commit); i >= 0 {
		return r.Rounds[i].Review
	}
	return nil
}

// approvedIn is the index of the round of that review, -1 when there is none.
func approvedIn(rounds []Round, commit string) int {
	if commit == "" {
		return -1
	}
	for i, rd := range slices.Backward(rounds) {
		if v := rd.Review; v != nil && !rd.Cut && v.Head == commit && v.verdict() && v.Approved() {
			return i
		}
	}
	return -1
}

// ApprovedAt says the reviewer of the task approved the change as it is at a commit: that very one, by the last verdict it
// gave of it.
func (r Report) ApprovedAt(commit string) bool {
	v := r.verdictAt(commit)
	return v != nil && v.Approved()
}

// RefusedAt says the last verdict the reviewer of the task gave of the change as it is at a commit does not approve it.
func (r Report) RefusedAt(commit string) bool {
	v := r.verdictAt(commit)
	return v != nil && !v.Approved()
}

// verdictAt is the last review that said something of the change as it is at a commit, nil when there is none.
func (r Report) verdictAt(commit string) *Review {
	if commit == "" {
		return nil
	}
	for i, rd := range slices.Backward(r.Rounds) {
		v := rd.Review
		if v == nil || rd.Cut || !v.verdict() {
			continue
		}
		if v.Head == commit {
			return v
		}
		// A report of before kamar kept what each review read says it by the commit the task left.
		if v.Head == "" && i == r.judgedAt() && len(r.Log) > 0 && r.Log[len(r.Log)-1].SHA == commit {
			return v
		}
	}
	return nil
}

// AcceptedSince is what the last review accepts that the reviewer had not when it first approved the change that went out,
// nothing when it has not gone out approved: what the change got after somebody could count on it. The rounds of the run
// that made the change, those at its minor findings too, are before that. It adds to that first approval for good, so
// what kamar makes of the pull request later, as bringing it up to date, does not hide it. It is worked out here, from
// the rounds, since the report may come from a computer with an older kamar.
func (r Report) AcceptedSince() []Settled {
	last := r.Last().Review
	if last == nil {
		return nil
	}
	var first *Review
	for _, rd := range r.Rounds {
		if back, users := comesBack(rd.Told); first != nil && (back || users) {
			return slices.DeleteFunc(slices.Clone(last.Accepted), func(s Settled) bool {
				return slices.ContainsFunc(first.Accepted, func(f Settled) bool { return strings.EqualFold(f.What, s.What) })
			})
		}
		if v := rd.Review; v != nil && !rd.Cut && v.verdict() && v.Approved() {
			first = v
		}
	}
	return nil
}

// verdict says the reviewer finished and said something of the change: a review that failed is empty.
func (v Review) verdict() bool { return v.Summary != "" || len(v.Findings) > 0 }

// standsOn is the index of the round whose trial, evidence and maps stand for the change as of round at: itself, or,
// when it is one at the minor findings or one whose change since the approval needed no trial, the one before them that
// did; -1 when there is none.
func (r Report) standsOn(at int) int {
	for at >= 0 {
		switch rd := r.Rounds[at]; {
		case rd.Minors:
			at--
		case rd.Kept > 0:
			at = min(rd.Kept, at) - 1
		default:
			return at
		}
	}
	return -1
}

// TrialStands says the round at an index did not try the change because the trial of the approved one stands for it. A
// round may keep the evidence and the maps of one that had no trial, where the repository does not say how to try it.
func (r Report) TrialStands(at int) bool {
	kept := r.Rounds[at].Kept
	return kept > 0 && kept <= at && r.Rounds[kept-1].Tried && !store.NotRun(r.Rounds[kept-1].Verified)
}

// earlierTrials is what the agent says of the trials that the one of the round at an index adds to, the oldest first:
// that one tried only what changed since an approval, and the trial of the approved change stands for the rest.
func (r Report) earlierTrials(at int) []string {
	var said []string
	for at >= 0 && r.Rounds[at].TriedSince != "" {
		at = r.standsOn(approvedIn(r.Rounds[:at], r.Rounds[at].TriedSince))
		if at >= 0 && r.Rounds[at].Verified != "" {
			said = append(said, r.Rounds[at].Verified)
		}
	}
	slices.Reverse(said)
	return said
}

// approvedSince is what changed since v approved the change, for its reviewer and its trial to be only at that. Nil when
// the change is to be read whole again: its commit is no longer in the branch, what came from the base cannot be told
// apart, or more lines changed since than the approved change had.
func (f Factory) approvedSince(ctx context.Context, r Report, v Review) *approved {
	at := approvedIn(r.Rounds, v.Head)
	if at < 0 {
		return nil
	}
	s, ok, err := r.Worktree.Since(ctx, v.Head)
	if err != nil || !ok || s.Lines > s.LinesBefore {
		return nil
	}
	if at = r.standsOn(at); at < 0 {
		return nil
	}
	tried, ran := r.Rounds[at], !store.NotRun(r.Rounds[at].Verified)
	if before := r.earlierTrials(at); tried.Verified != "" {
		tried.Verified = strings.Join(append(before, tried.Verified), "\n")
	}
	return &approved{review: v, tried: tried, ran: ran, at: at, evidence: EvidenceDir(f.Data, r.ID, tried.Number), since: s}
}

// affected are the files that may run and are not as they were tried: those the agent changed since, and those of the
// approved change that also changed in the base.
func (a approved) affected() []string {
	var files []string
	add := func(c repo.Change) {
		for _, p := range []string{c.Path, c.Previous} {
			if p != "" && mayRun(p) && !slices.Contains(files, p) {
				files = append(files, p)
			}
		}
	}
	for _, c := range a.since.Own {
		add(c)
	}
	for _, c := range a.since.Before {
		if slices.Contains(a.since.Came, c.Path) || slices.Contains(a.since.Came, c.Previous) {
			add(c)
		}
	}
	return files
}

// wasTried says the agent tried the approved change, in its turn to when the repository says how, with verify.
func (a approved) wasTried(verify string) bool { return a.ran && (verify == "" || a.tried.Tried) }

// stands says the trial of the approved change is still good: there was one, when the repository says how to try it, and
// nothing that may run changed since.
func (a approved) stands(verify string) bool {
	return (verify == "" || a.wasTried(verify)) && len(a.affected()) == 0
}

// mayRun says whether a file may be part of what runs. Only a test and a text for people to read are known not to be: a
// Markdown elsewhere may be a page of a site, or what a program gives an agent.
func mayRun(file string) bool {
	lower := strings.ToLower(file)
	dirs := strings.Split(path.Dir(lower), "/")
	base, ext := path.Base(lower), path.Ext(lower)
	// Deeper down, a folder with one of the first names may be part of the product.
	if slices.Contains([]string{"test", "tests", "e2e"}, dirs[0]) || slices.Contains(dirs, "__tests__") || slices.Contains(dirs, "testdata") {
		return false
	}
	stem := strings.TrimSuffix(base, ext)
	switch ext {
	case ".go", ".rb", ".py", ".dart", ".exs":
		if strings.HasSuffix(stem, "_test") || strings.HasSuffix(stem, "_spec") || ext == ".py" && (strings.HasPrefix(stem, "test_") || stem == "conftest") {
			return false
		}
	case ".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs", ".mts", ".cts", ".vue", ".svelte":
		if strings.HasSuffix(stem, ".test") || strings.HasSuffix(stem, ".spec") {
			return false
		}
	case ".md", ".markdown", ".rst", ".adoc":
		// An agent runs on those of its skills and its prompts.
		if base == "claude.md" || base == "agents.md" || base == "skill.md" || slices.ContainsFunc(dirs, func(d string) bool {
			return slices.Contains([]string{".claude", "skills", "prompts", "agents", "commands", "templates"}, d)
		}) {
			return true
		}
		return dirs[0] != "." && dirs[0] != "docs" && stem != "readme" && stem != "changelog"
	case ".txt", ".png", ".jpg", ".jpeg", ".gif", ".svg", ".webp", ".pdf":
		return dirs[0] != "docs"
	case "":
		return !slices.Contains([]string{"license", "notice", "authors", "changelog", "contributing", "readme"}, base)
	}
	return true
}

// read is what the reviewer of an approved change that comes back is told to read: what changed since, apart from what
// came from its base, and how each conflict was settled.
func (a approved) read(w repo.Worktree) string {
	var b strings.Builder
	fmt.Fprintf(&b, "A reviewer read this change whole and approved it at commit %s. The task then went on because its pull request "+
		"conflicts with its base, its base breaks it or its CI fails. Judge only what changed since that commit, not the whole change again.\n", a.review.Head)
	if a.review.Summary != "" {
		b.WriteString("What that reviewer said of it: " + strings.TrimSpace(a.review.Summary) + "\n")
	}
	if len(a.review.Findings) == 0 {
		b.WriteString("It had no findings.\n")
	}
	fmt.Fprintf(&b, "\nRead what the agent changed since with git diff %s HEAD, and its commits with git log --first-parent %s..HEAD.", a.since.From, a.review.Head)
	if a.since.Merged == "" {
		b.WriteString(" Nothing came from " + w.Base + " since.\n")
		return b.String()
	}
	fmt.Fprintf(&b, " %s was merged since, up to %s: that diff starts at what git alone makes of merging it into the approved commit, so "+
		"it has nothing of what came from there but what the agent did with it. The approved change itself is git diff %s...%s.\n", w.Base, a.since.Merged, a.since.Merged, a.review.Head)
	marked := slices.DeleteFunc(slices.Clone(a.since.Conflicts), func(f string) bool { return slices.Contains(a.since.Unmarked, f) })
	if len(marked) > 0 {
		fmt.Fprintf(&b, "These files conflicted, and in that diff each conflict shows as the lines between its marks that were taken out and what was left "+
			"in their place: %s. ", strings.Join(marked, ", "))
	}
	if len(a.since.Unmarked) > 0 {
		fmt.Fprintf(&b, "These files conflicted and that diff has no marks of it, as when git keeps one side whole since the other deleted the file or it is binary: %s. "+
			"It does not show them at all when they were left as git had them, so compare each with both sides: git diff %s HEAD -- <file> for the approved change "+
			"and git diff %s HEAD -- <file> for the base. ", strings.Join(a.since.Unmarked, ", "), a.review.Head, a.since.Merged)
	}
	if len(a.since.Conflicts) > 0 {
		b.WriteString("Judge how each was settled: what both sides meant must still be there. ")
	}
	b.WriteString("Check that nothing of the approved change was lost in the merge: a line of it that the diff takes out and does not put back, or a file it deleted " +
		"or changed that is as the base has it, is a finding that blocks, unless what came from the base has it now.\n" +
		"What came from the base is not part of this change: do not review it as if it were, only how the change fits with it.\n")
	return b.String()
}

// rule is what a finding on what was already approved is worth, for the reviewer and for the second reading.
func (a approved) rule() string {
	rule := "\nThis change was approved at commit " + a.review.Head + ". A finding on code that was approved then and has not changed since does not block: give it as minor"
	if a.since.Merged != "" {
		rule += ", unless what came from the base since broke that code"
	}
	return rule + ".\n"
}

// weakened goes after the tests the whole change weakens, for those that were approved so not to block again.
func (a approved) weakened() string {
	return "That diff is the whole change's: one of those that was already so at commit " + a.review.Head + " was approved then, and does not block.\n"
}

// verified tells the reviewer how the approved change was tried, whether that trial stands, and what the agent says of
// what it tried since.
func (a approved) verified(stands bool, since string) string {
	was := cmp.Or(a.tried.Verified, "it did not say how")
	var b strings.Builder
	if stands {
		b.WriteString("\nThe agent says it tried the change as approved this way, and that trial, with its evidence, stands, since nothing that runs " +
			"changed in it since: " + was + "\n")
		if since != "" && since != was {
			b.WriteString("Of what it changed since, the agent says: " + since + "\n")
		}
	} else {
		b.WriteString("\nThe agent says it tried the change as approved this way: " + was + "\n")
		if since != "" {
			b.WriteString("Of how it tried what changed since, it says: " + since + "\n")
		} else {
			b.WriteString("It did not say how it tried what changed since.\n")
		}
		b.WriteString("Only what those changes affect had to be tried again: the trial of the approved change stands for the rest.\n")
	}
	return b.String() + "When what changed since could break something that neither the checks nor those trials reach, say so as a finding.\n"
}

// trialNote has the agent try only what changed since its change was approved.
func (a approved) trialNote() string {
	var b strings.Builder
	fmt.Fprintf(&b, "\nYour change was tried whole and approved at commit %s, and that trial stands for what did not change since. ", a.review.Head)
	if a.tried.Verified != "" {
		b.WriteString("You said of it: " + a.tried.Verified + "\n")
	}
	b.WriteString("Try only what is affected by what changed since, not the whole path again. These files may run and changed since:\n")
	const most = 30
	files := a.affected()
	for _, p := range files[:min(len(files), most)] {
		b.WriteString("- " + p + "\n")
	}
	if len(files) > most {
		fmt.Fprintf(&b, "- and %d more\n", len(files)-most)
	}
	return b.String() + copyNote(a.evidence) + "Your \"Verified:\" line says what you tried now and what stands from that trial.\n"
}

// copyNote has the agent bring over, from the folder dir, the evidence of the approved change that still shows its point.
func copyNote(dir string) string {
	return "The evidence of the approved change is in " + dir + ", if this computer has it: for a point of the task that what " +
		"changed since does not affect, copy from there into this round's folder what shows it, instead of making it again.\n"
}
