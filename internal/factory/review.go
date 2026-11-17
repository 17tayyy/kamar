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

// Finding is a problem a reviewer found: where it is, how much it matters, what is wrong and what would fix it. A
// blocker or a major one must change before the change merges; a minor one need not.
type Finding struct {
	File     string `json:"file"`
	Line     int    `json:"line,omitempty"`
	Severity string `json:"severity"`
	Problem  string `json:"problem"`
	Fix      string `json:"fix,omitempty"`
}

// Blocks reports whether the finding must be fixed before the change merges.
func (f Finding) Blocks() bool { return f.Severity == "blocker" || f.Severity == "major" }

// Review is what a reviewer made of a change: its findings and a sentence on the whole, the run that found them, and
// whether it changed files, which a reviewer may not, or gave no verdict kamar could read.
type Review struct {
	Summary  string    `json:"summary"`
	Findings []Finding `json:"findings"`
	Agent    agent.Result
	Log      string
	Tampered bool
	Invalid  string
}

// Approved reports whether the change may merge as the reviewer sees it: a verdict, no files changed, nothing that
// blocks.
func (v Review) Approved() bool {
	return !v.Tampered && v.Invalid == "" && !slices.ContainsFunc(v.Findings, Finding.Blocks)
}

const reviewSchema = `{"type":"object","additionalProperties":false,"required":["summary","findings"],"properties":{` +
	`"summary":{"type":"string","description":"One or two sentences on the change as a whole."},` +
	`"findings":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["file","severity","problem"],"properties":{` +
	`"file":{"type":"string"},"line":{"type":"integer"},` +
	`"severity":{"type":"string","enum":["blocker","major","minor"]},` +
	`"problem":{"type":"string"},"fix":{"type":"string"}}}}}}`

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
// first review, the next one reads the fix, from the commit the last one read up to now. Whatever the reviewer
// changes in the worktree is undone.
func (f Factory) review(ctx context.Context, t Task, id string, n int, w repo.Worktree, last *Review, lastAt string, said []string, verified string) (Review, error) {
	head, err := w.Head(ctx)
	if err != nil {
		return Review{}, err
	}
	prompt, err := reviewPrompt(w, t.Text, last, lastAt)
	if err != nil {
		return Review{}, err
	}
	if len(said) > 0 {
		// What the user asked after the task is part of it: a reviewer that did not know would take it for a mistake.
		prompt += "\nAfter the task above, the user also said this to the agent, in this order; where it differs from the task, what the user said later wins:\n"
		for _, s := range said {
			prompt += "- " + strings.ReplaceAll(strings.TrimSpace(s), "\n", "\n  ") + "\n"
		}
	}
	if t.Notes != "" {
		prompt += "\nJudge it against these notes too, as conventions of the user's and the project's:\n" + strings.TrimSpace(t.Notes) + "\n"
	}
	if rules := reviewRules(ctx, w); rules != "" {
		prompt += "\nThe repository's own rules for reviews, from REVIEW.md on " + w.Base + ", not from this change; follow them:\n" + rules + "\n"
	}
	if touched := checkFiles(ctx, w); len(touched) > 0 {
		prompt += "\nThis change touches files that define the checks that judge it: " + strings.Join(touched, ", ") + ". Each such " +
			"change must be what the task asks for. Tests may be added or made stricter; one weakened, skipped or deleted, or a " +
			"check loosened, so that the change passes, is a blocker.\n"
	}
	if verified != "" {
		prompt += "\nThe agent says it tried the change this way: " + verified + "\nWhen the change could break something that " +
			"neither the checks nor that trial reach, say so as a finding.\n"
	} else {
		prompt += "\nThe agent did not say how it tried the change beyond the checks. When the change could break something the " +
			"checks do not reach, say so as a finding.\n"
	}
	prompt += f.writeIn("Write the summary and the findings in %s.")
	var v Review
	v.Agent, v.Log, err = f.run(ctx, t, id, fmt.Sprintf("review-%d", n), agent.Spec{
		Prompt: prompt, Tools: reviewTools, Allowed: reviewAllowed, Denied: readDenied, Schema: reviewSchema,
	}, w)
	if after, herr := w.Head(ctx); herr == nil {
		dirty, derr := w.Dirty(ctx)
		if after != head || dirty || derr != nil {
			v.Tampered = true
			if rerr := w.Restore(ctx, head); rerr != nil {
				return v, rerr
			}
		}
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
			Summary  string    `json:"summary"`
			Findings []Finding `json:"findings"`
		}
		if jerr := json.Unmarshal(v.Agent.Structured, &verdict); jerr != nil {
			v.Invalid = jerr.Error()
		}
		v.Summary, v.Findings = verdict.Summary, verdict.Findings
	}
	return v, nil
}
