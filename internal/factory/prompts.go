package factory

import (
	"fmt"
	"strings"
	"text/template"

	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/repo"
)

var implementTemplate = template.Must(template.New("implement").Parse(`You are working on a task in a git worktree of this repository, on the branch {{.Branch}}, made from {{.Base}}.

Task:
{{.Task}}

How to work:
- Work only inside this directory.
- Make the change the task asks for, following the repository's own conventions, and its CLAUDE.md if it has one.
- Run the project's checks that apply, and fix what your change breaks.
- Do not change tests to make them pass, unless the task is about those tests.
- Commit your work with git when it is done, with a message that says what changed and why. Do not push: kamar pushes the branch and opens the pull request.
- Nobody will answer questions while you work. If something is unclear, make the most reasonable choice and say so at the end. If the task cannot be done, stop and say why.

When you finish, reply with a short summary, which the user reads in kamar and in the pull request: at most five points, of one line each, saying what you changed, how you checked it, and anything left open or decided on your own. No introduction, no repeating the task, no closing remarks.
`))

var fixTemplate = template.Must(template.New("fix").Parse(`Your change on {{.Branch}} needs another round.

{{.Feedback}}
Fix what needs fixing, run the checks that apply, and commit. The same rules as before hold: work only inside this directory, do not push, and do not weaken tests to make them pass. If you think a point is wrong, leave it and say why.

When you finish, reply with a short summary: at most three points, of one line each, saying what you changed, and anything you left and why. No introduction and no closing remarks.
`))

var reviewTemplate = template.Must(template.New("review").Parse(`You are reviewing a change another agent made in this git worktree, on the branch {{.Branch}}, made from {{.Base}}. You did not write it, and you change nothing: you only read.

The task it was given:
{{.Task}}
{{if .Last}}
You, or another reviewer, already read this change and found:
{{.Last}}
The agent then worked on it. Read what it changed since: git diff {{.LastAt}}..HEAD, and git log {{.LastAt}}..HEAD. Check whether those findings are fixed, and look for problems the fix brings. Do not repeat a finding that is fixed, and do not raise new points about code the fix did not touch.
{{else}}
Read what it changed with git diff {{.Base}}...HEAD and git log {{.Base}}..HEAD, and read the code around it as you need.
{{end}}
Judge the change against the task:
- Does it do what the task asks, all of it, and nothing the task does not ask for?
- Is it correct? Look for bugs, cases it misses, and behaviour it breaks elsewhere.
- Were tests changed only where the task is about them? Were any weakened so they pass?
- Does it follow the repository's conventions, and its CLAUDE.md if it has one?

The checks (build, lint, tests) already passed: do not run them again. What was already wrong before this change is not part of this review.

Report only real problems, each with its file and line, what is wrong and what would fix it. A blocker or major finding is something that must change before this merges; a minor one would be nice but need not. No findings is a fine answer: do not make up problems to have something to say.

How to write it: the summary in one or two sentences on the change as a whole. At most six findings, the ones that matter most first, folding together those that share a cause; each problem in one or two sentences that say what is wrong and what it breaks, and each fix in one sentence. Plain words, no introductions. Give your verdict as the structured answer.
`))

func implementPrompt(w repo.Worktree, task, notes string) (string, error) {
	p, err := execute(implementTemplate, map[string]string{"Branch": w.Branch, "Base": w.Base, "Task": strings.TrimSpace(task)})
	if err != nil || notes == "" {
		return p, err
	}
	return p + "\n" + strings.TrimSpace(notes) + "\n", nil
}

func fixPrompt(w repo.Worktree, feedback string) (string, error) {
	return execute(fixTemplate, map[string]string{"Branch": w.Branch, "Feedback": feedback})
}

func reviewPrompt(w repo.Worktree, task string, last *Review, lastAt string) (string, error) {
	data := map[string]string{"Branch": w.Branch, "Base": w.Base, "Task": strings.TrimSpace(task)}
	if last != nil {
		data["Last"], data["LastAt"] = listFindings(last.Findings), lastAt
	}
	return execute(reviewTemplate, data)
}

// gateFeedback tells the agent which gates failed and the end of what they printed.
func gateFeedback(outcomes []gates.Outcome) string {
	var b strings.Builder
	b.WriteString("These checks failed after your change:\n")
	for _, o := range outcomes {
		if o.OK {
			continue
		}
		how := fmt.Sprintf("exit %d", o.ExitCode)
		if o.TimedOut {
			how = "it took too long"
		}
		fmt.Fprintf(&b, "\n- %s (`%s`), %s:\n", o.Gate.Name, o.Gate.Command, how)
		if out := lastLines(o.Output, 40); out != "" {
			b.WriteString("```\n" + out + "\n```\n")
		}
	}
	return b.String()
}

// reviewFeedback tells the agent what the reviewer found that must change, and what would be nice.
func reviewFeedback(v Review) string {
	return "A reviewer who read your change found these problems:\n" + listFindings(v.Findings)
}

func listFindings(fs []Finding) string {
	var b strings.Builder
	for _, f := range fs {
		where := f.File
		if f.Line > 0 {
			where = fmt.Sprintf("%s:%d", f.File, f.Line)
		}
		fmt.Fprintf(&b, "- [%s] %s: %s", f.Severity, where, f.Problem)
		if f.Fix != "" {
			b.WriteString(" Fix: " + f.Fix)
		}
		b.WriteString("\n")
	}
	if len(fs) == 0 {
		b.WriteString("- nothing\n")
	}
	return b.String()
}

func execute(t *template.Template, data any) (string, error) {
	var b strings.Builder
	err := t.Execute(&b, data)
	return b.String(), err
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
