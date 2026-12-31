package factory

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"text/template"

	"github.com/17tayyy/kamar/internal/repo"
)

// IssueDraft is an issue a report proposes, in Linear or on GitHub, which kamar creates only once the user approves it:
// its title, its text in Markdown, the key of its team in Linear, empty for where the repository's issues are, and the
// names of its labels.
type IssueDraft struct {
	Title  string   `json:"title"`
	Body   string   `json:"body,omitempty"`
	Team   string   `json:"team,omitempty"`
	Labels []string `json:"labels,omitempty"`
}

// issuesMarker is the line after which an agent gives, as a JSON array, the issues its report proposes, also when they
// go to GitHub.
const issuesMarker = "ISSUES FOR LINEAR"

// reportIn has an agent write its report in the user's language.
const reportIn = "Write your report and the issues you propose in %s."

var reportTemplate = template.Must(template.New("report").Parse(`You are working on a task in a git worktree of this repository, on the branch {{.Branch}}, made from {{.Base}}.

Task:
{{.Task}}

This task ends with your report, not with a change: nobody merges anything from it, and kamar opens no pull request.

How to work:
- Work only inside this directory, and only read: read the code, its history and whatever the task points you to, and run the commands you need to see how things stand, as long as they change nothing.
- Do not edit, create or delete files of the repository, do not commit and do not push. kamar publishes nothing of this worktree; whatever you leave changed in it is listed on the task as something you should not have done.
- Write what you need to keep, such as a long output, outside the repository, in the folder of your evidence.
- ` + tempRule + `
- Nobody watches you work, but the user can answer a question later. Ask only when the task leaves open something with consequences the user would want to decide, which the code, the task and the notes do not settle. Then stop, and end your reply with a line that says only QUESTION FOR THE USER, followed by your question as one decision, in a JSON object of this form: ` + decisionForm + `. Mind its limits: ` + decisionLimits + `. One decision only. For anything smaller, make the most reasonable choice and say so in the report. If the task cannot be done, stop and say why.

- Secrets: never ask for a secret's value in your reply, and never print, echo, log or write one.{{if .Secrets}} These are in your environment, by name: {{.Secrets}}. Use them through the environment variable, without printing them.{{end}} If the work needs a secret you lack, such as an API key or a password, stop and end your reply with a line that says only SECRET FOR THE USER, followed by a line with its name as an environment variable (capitals, digits and underscores) and what it is for.

When you finish, reply with your report, in Markdown, which the user reads on the task's page: what you found, with the evidence for each point, such as the file and line or the command and what it printed, and what you recommend. No introduction and no closing remarks.

When the task asks you to propose issues, of Linear or of GitHub, or what you found calls for one, end your reply with a line that says only ` + issuesMarker + `, in these words wherever the issues go and whatever language you write in, followed by a JSON array of the issues, each of this form: {"title": "...", "body": "...", "team": "...", "labels": ["..."]}. The title says what to do in a line; the body, in Markdown, why and what is done when, with the evidence; team is the key of the Linear team the task names, or empty for where the repository's own issues are, in Linear or on GitHub; labels are the names of labels the task names, or none. They are drafts: kamar creates each only once the user approves it. Leave the line out when you propose none.
`))

var reportFixTemplate = template.Must(template.New("report-fix").Parse(`Your report on {{.Branch}} needs another round.

{{.Feedback}}
Go on with the task, and reply with your report again, whole, as before: it takes the place of the last one. The same rules as before hold: only read, change nothing in the repository, do not commit nor push, and ask the user as before only if you must. If you changed files of the repository, put them back as they were with git, and say so. If you think a point is wrong, leave it and say why in the report.

End it, as before, with the issues you propose, all of them again, after a line that says only ` + issuesMarker + `, or without that line when you propose none.
`))

// reportReminder goes after what the user says to go on with a task that ends with its report.
const reportReminder = "\nThis task ends with your report, not with a change: change nothing in the repository, and reply with your report again, " +
	"whole, ending as before with the issues you propose after a line that says only " + issuesMarker + ", when you propose any.\n"

// reportIssues, reportLeft and reportClosing are what is judged of a report besides its text: the issues it proposes,
// what its agent changed in the repository, and the decision an investigation ends with, or that it has none.
const (
	reportIssues = `{{if .Issues}}
The issues it proposes, which kamar creates only once the user approves each:
{{.Issues}}{{end}}`
	reportLeft = `{{if .Left}}
kamar found that the agent changed the repository all the same, which it must not, and which kamar does not publish: {{.Left}}. That is a blocker on the file it names. What it did not commit is only in its own worktree, {{.Worktree}}, which you may read but not change.
{{else}}
kamar found the repository as it was: the agent changed nothing in it.
{{end}}`
	reportClosing = `The decision it ends with, on what kamar does with the error, which kamar asks the user once the report is approved:
{{if .Closing}}{{.Closing}}{{else if .Dropped}}kamar could not read the one it wrote, twice, and leaves it out: once the report is approved, kamar asks the user its own (make the task that fixes it, comment the report, or nothing). That is not a finding on the report: judge the report itself.{{else}}None: it gave none, which is a major finding on the report.{{end}}
`
)

// reportGivenTemplate is a report with all that is judged with it, for the second reading of what its reviewer found.
var reportGivenTemplate = template.Must(template.New("report-given").Parse(`The report:
<report>
{{.Report}}
</report>
` + reportIssues + reportLeft + `{{if .Investigates}}
` + reportClosing + `{{end}}`))

var reportReviewTemplate = template.Must(template.New("report-review").Parse(`You are reviewing the report another agent wrote for a task on this repository, on the branch {{.Branch}}, made from {{.Base}}. You did not write it. This git worktree is a copy of the agent's at its last commit, made for you and thrown away when you end: run here what proves or denies what the report says, such as a test, a script or a command it cites, and launch subagents to do so. Outside this copy you only read: change nothing in production, in a tracker or in any other service.

Start only what a check needs, never the whole application, and stop everything you started before you finish, containers included. Do not stop or touch anything you did not start. ` + tempRule + `

The task it was given, which asks for a report and no change to the repository:
{{.Task}}

Its report:
<report>
{{.Report}}
</report>
{{if .Last}}
You, or another reviewer, already read an earlier version of this report and found:
{{.Last}}
The agent then wrote it again, as it is above. Check whether those findings are fixed. Do not repeat one that is, nor one a second reading did not confirm unless you can show what that reading missed. For one of those that is still not fixed, give its number as again.
{{end}}` + reportIssues + `
` + reportLeft + `
Judge the report against the task:
- Does it do what the task asks, all of it? A report that leaves out part of what the task asks, or does something else, is at least major.
- Does what it says hold? Check its main claims against the code, its history or what it cites, and run what settles them when reading does not; a claim that is wrong, or given without evidence where the task needs it, is a finding.
- Do the issues it proposes follow from what it found, and are they written so someone can act on them?
{{if .Investigates}}
The report investigates an error of an error tracker, so judge it too as an investigation, with no change to anything:
- Every claim carries its evidence: the command and what it printed, the file and line at the event's release, the log line, the link to the documentation of a service outside. A claim without its evidence is a finding, major when the verdict or the fix rests on it.
- The class of its verdict, on its first line with its confidence and whether the error still happens, fits the evidence it gives. A class the evidence does not support is major; so is a report that does not open with its verdict.
- It proposes no fix on a hypothesis: when the cause is not proven, the fix is to log what was missing, and the class is unknown. A fix to code, data or configuration that rests on what was not checked is a blocker.
- It changed nothing: no file of the repository, and no write to production, to the tracker or to any service outside, no restart, no contact with users, no secret or personal data printed. Any of these is a blocker.
- It keeps apart what it checked from what it could not, and says what to do in the tracker.
` + reportClosing + `Its recommended option must follow from the verdict: no task to fix what is a test or already fixed; for an unknown cause, a task to fix only when what it proposes is to log what was missing, never one that acts on what was not checked.
{{end}}
Report only real problems; for a problem with the report itself, put "report" as the file. A blocker or major finding is something the report must fix before the user reads it; a minor one is worth saying. No findings is a fine answer: do not make up problems to have something to say.

How to write it: the summary in one or two sentences on the report as a whole. At most six findings, the ones that matter most first; each problem in one or two sentences, and each fix in one sentence. Plain words, no introductions. Give your verdict as the structured answer.
`))

// publicIssuesNote goes after each prompt of a task that ends with its report when the issues it proposes are created on
// GitHub for anyone to read.
const publicIssuesNote = "\nThe issues you propose go to this repository on GitHub, which is public: once the user approves one, anyone can read it. " +
	"Write the title and the body of each for someone who knows nothing of this task, in plain and neutral terms, with no evidence but what the repository itself shows, such as the file and line. " +
	"Name nothing internal in them: no people, machines, paths outside the repository, domains, customers or tasks, nothing of what production, its logs or its data show, and no secret. " +
	"Keep that evidence in your report, which only the user reads.\n"

// publicIssuesReview has the reviewer of a report hold its issues to publicIssuesNote.
const publicIssuesReview = "\nThe issues go to this repository on GitHub, which is public, so anyone can read them once the user approves them. " +
	"Anything internal in the title or the body of one is a blocker: people, machines, paths outside the repository, domains, customers, tasks, what production, its logs or its data show, or a secret. " +
	"That evidence belongs in the report alone, so its absence from an issue is not a finding.\n"

// publicIssues says whether anyone can read the issues the task's report proposes, once the user approves them.
func (t Task) publicIssues() bool { return t.ReportOnly && t.GitHubIssues && t.public }

func reportPrompt(w repo.Worktree, task, notes string, secrets []string) (string, error) {
	p, err := execute(reportTemplate, map[string]string{"Branch": w.Branch, "Base": w.Base, "Task": strings.TrimSpace(task),
		"Secrets": strings.Join(secrets, ", ")})
	if err != nil || notes == "" {
		return p, err
	}
	return p + "\n" + strings.TrimSpace(notes) + "\n", nil
}

func reportFixPrompt(w repo.Worktree, feedback string) (string, error) {
	return execute(reportFixTemplate, map[string]string{"Branch": w.Branch, "Feedback": feedback})
}

// issuesOf splits an agent's reply at the line that proposes issues: what it says besides, and the issues,
// none when it proposes none or they are not a JSON array kamar can read.
func issuesOf(reply string) (string, []IssueDraft) {
	lines := strings.Split(reply, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.ToUpper(strings.Trim(lines[i], " \t*#_`>:")) != issuesMarker {
			continue
		}
		rest := strings.Join(lines[i+1:], "\n")
		start := strings.Index(rest, "[")
		if start < 0 {
			return reply, nil
		}
		dec := json.NewDecoder(strings.NewReader(rest[start:]))
		var drafts []IssueDraft
		if err := dec.Decode(&drafts); err != nil {
			return reply, nil
		}
		after := strings.TrimSpace(rest[start+int(dec.InputOffset()):])
		after = strings.TrimSpace(strings.TrimPrefix(after, "```"))
		var out []IssueDraft
		for _, d := range drafts {
			d.Title, d.Body, d.Team = strings.TrimSpace(d.Title), strings.TrimSpace(d.Body), strings.TrimSpace(d.Team)
			d.Labels = slices.DeleteFunc(d.Labels, func(l string) bool { return strings.TrimSpace(l) == "" })
			if d.Title != "" {
				out = append(out, d)
			}
		}
		says := strings.TrimSpace(strings.Join(lines[:i], "\n"))
		says = strings.TrimSpace(strings.TrimSuffix(says, "```json"))
		if after != "" {
			says += "\n\n" + after
		}
		return strings.TrimSpace(says), out
	}
	return reply, nil
}

// reportRound settles what a round of a task that ends with its report left: nothing is committed, and what the agent
// changed in the repository all the same, committed or not, is listed as unpublished.
func reportRound(ctx context.Context, r *Report) error {
	r.ReportOnly = true
	left, err := leftInRepo(ctx, r.Worktree)
	if err != nil {
		return err
	}
	r.Unpublished = left
	return nil
}

// leftInRepo are the files a worktree changes over its base, committed or not, new ones too.
func leftInRepo(ctx context.Context, w repo.Worktree) ([]string, error) {
	changes, err := w.WorkingChanges(ctx, 64<<10)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, c := range changes {
		paths = append(paths, c.Path)
	}
	return paths, nil
}

// ListIssues writes the issues a report proposes as a numbered list, each with its team, its labels and its text.
func ListIssues(drafts []IssueDraft) string {
	var b strings.Builder
	for i, d := range drafts {
		fmt.Fprintf(&b, "%d. %s", i+1, d.Title)
		if d.Team != "" {
			b.WriteString(" (team " + d.Team + ")")
		}
		if len(d.Labels) > 0 {
			b.WriteString(" [" + strings.Join(d.Labels, ", ") + "]")
		}
		b.WriteString("\n")
		if d.Body != "" {
			b.WriteString("   " + strings.ReplaceAll(d.Body, "\n", "\n   ") + "\n")
		}
	}
	return b.String()
}

// reviewReport has a reviewer that knows nothing of the agent's run judge its report: that it does what the task asks
// and that the agent left the repository as it was. It works as the reviewer of a change does, in a copy of the worktree
// that goes with it. One that changes the task's own worktree is caught, but what it changed stays: nothing of it is
// published, and the agent's own changes are there too. last is the review of its report before, if any, and what it
// finds that blocks is confirmed before it counts, as review does.
func (f Factory) reviewReport(ctx context.Context, t Task, id string, r Report, last *Review, said []string, round Round) (Review, error) {
	w := r.Worktree
	before, err := w.Snapshot(ctx)
	if err != nil {
		return Review{}, err
	}
	head, err := w.Head(ctx)
	if err != nil {
		return Review{}, err
	}
	closing := ""
	if r.Closing != nil {
		closing = r.Closing.Text()
	}
	found, left := "", strings.Join(r.Unpublished, ", ")
	if last != nil {
		found = numberFindings(last.Findings)
	}
	data := map[string]any{"Branch": w.Branch, "Base": w.Base, "Task": strings.TrimSpace(t.Text),
		"Report": r.Written, "Issues": ListIssues(r.Issues), "Left": left, "Worktree": w.Dir, "Last": found,
		"Investigates": t.Investigates, "Closing": closing, "Dropped": r.closingDropped}
	prompt, err := execute(reportReviewTemplate, data)
	if err != nil {
		return Review{}, err
	}
	if t.publicIssues() && len(r.Issues) > 0 {
		prompt += publicIssuesReview
	}
	// given is all the reviewer judges, which the second reading gets too: extra is what goes besides the report.
	given, err := execute(reportGivenTemplate, data)
	if err != nil {
		return Review{}, err
	}
	extra := ""
	if len(said) > 0 {
		extra += "\nAfter the task above, the user also said this to the agent, in this order; where it differs from the task, what the user said later wins:\n"
		for _, s := range said {
			extra += "- " + strings.ReplaceAll(strings.TrimSpace(s), "\n", "\n  ") + "\n"
		}
	}
	if t.Notes != "" {
		extra += "\nJudge it against these notes too, as conventions of the user's and the project's. The agent was given them " +
			"too: when a finding says again what one of them already said, put that note's name in the finding's note.\n" + strings.TrimSpace(t.Notes) + "\n"
	}
	var dirs []string
	if len(round.Proofs) > 0 {
		dir := EvidenceDir(f.Data, id, round.Number)
		dirs = []string{dir}
		extra += proofsPrompt(round.Proofs, dir)
	}
	prompt += extra + f.writeIn("Write the summary and the findings in %s.")
	var v Review
	reads := dirs
	if len(r.Unpublished) > 0 {
		reads = append([]string{w.Dir}, dirs...)
	}
	v.Agent, v.Log, err = f.runReviewer(ctx, t, id, round.Number, w, head, prompt, t.withCaptures(reads), false)
	tampered := func() (bool, error) {
		after, serr := w.Snapshot(ctx)
		now, herr := w.Head(ctx)
		return serr != nil || herr != nil || after != before || now != head, nil
	}
	v.Tampered, _ = tampered()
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
		v.Summary, v.Findings = verdict.Summary, againOf(verdict.Findings, last)
	}
	if v.Tampered || v.Invalid != "" {
		return v, nil
	}
	err = f.confirm(ctx, t, id, w, &v, round.Number, subject{given: given + extra, dirs: dirs, report: true, tampered: tampered})
	return v, err
}

// reportFeedback tells the agent what the reviewer found in its report.
func reportFeedback(v Review) string {
	return "A reviewer who read your report found these problems:\n" + listFindings(v.Open())
}
