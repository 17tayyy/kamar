package factory

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/repo"
)

// publicNote is the line of a round's prompt on a public repository, whose commits anyone may read.
const publicNote = `
This repository is public: anyone can read its commits. Write your commit messages in plain terms about the change, and name nothing internal in them: no people, machines, paths outside the repository, domains, tools, customers, issues or tasks.
`

const describePrompt = `Your work goes to a public repository, where anyone can read its pull request. Apart from your summary, write the pull request's description: in English, plain and neutral, what the change does and why, in a few lines, for someone who does not know the task. Name nothing internal: no people, machines, paths outside the repository, domains, tools that took part in the work, customers, issues or tasks. No headings and no list of checks: they go below it.
` + titleAsk + `
Answer from what you already know, without using any tool: run, read and change nothing. Reply with the title's line, and then the description alone, between a line that says only ` + describeStart + ` and one that says only ` + describeEnd + `.`

// privatePrompt asks the agent for its pull request's description on a private repository without a template: the
// task goes below it, for whoever reviews the change.
const privatePrompt = `Apart from your summary, write the pull request's description: what the change does and why, in a few lines, in the language the task is in, for whoever reviews it. No headings and no list of checks: the task, your summary and the checks go below it.
` + titleAsk + `
Answer from what you already know, without using any tool: run, read and change nothing. Reply with the title's line, and then the description alone, between a line that says only ` + describeStart + ` and one that says only ` + describeEnd + `.`

// templatePrompt asks the agent to fill the repository's template for pull requests, which follows it; publicOnes says
// what it must leave out of it on a public repository.
const templatePrompt = `Apart from your summary, write the pull request's description, starting from the repository's template for pull requests, which comes below: keep its headings and their order, and fill each section with what you did and saw, in the language the template is in. Where a section asks for something that does not apply or that you did not do, say so in one line rather than leave it empty or make it up. Leave out the template's own instructions and comments once you have filled their section. Do not add a review or a list of checks: they go below it.
%s` + titleAsk + `
Answer from what you already know, without using any tool: run, read and change nothing. Reply with the title's line, and then the description alone, between a line that says only ` + describeStart + ` and one that says only ` + describeEnd + `.

The template:

%s`

const publicOnes = `
Your work goes to a public repository, where anyone can read its pull request: write in plain, neutral terms, and name nothing internal: no people, machines, paths outside the repository, domains, tools that took part in the work, customers, issues or tasks.
`

// titleAsk asks the agent for its pull request's title, which kamar writes anew with each round, as the description.
const titleAsk = `
Write too the pull request's title, on a line of its own that starts with ` + titleMark + `, in one line of at most 72 characters that says what the branch changes, in the form of the repository's commit messages and under the same rules as the description.

Both describe the branch as it stands now, after all its rounds, as its commits and its diff below show: not what you set out to do at first, nor only what the last round did. What a later round changed or undid counts as it ended up.
`

// describePromptFor is what the agent is asked for its pull request's title and description: to fill the repository's
// template, when it has one, or else a few lines, for anyone to read on a public repository or for whoever reviews the
// change on a private one. branch is the branch as it
// stands, which both describe.
func describePromptFor(public bool, template, branch string) string {
	prompt := privatePrompt
	switch {
	case template != "":
		note := ""
		if public {
			note = publicOnes
		}
		prompt = fmt.Sprintf(templatePrompt, note, template)
	case public:
		prompt = describePrompt
	}
	if branch == "" {
		return prompt
	}
	return prompt + "\n\nThe branch as it stands now:\n\n" + branch
}

// branchDiffLimit is about how many bytes of the branch's diff go in the prompt for its description: past them, only
// the names of the files and their counts of lines.
const branchDiffLimit = 48 << 10

// branchNow is the branch of a report as its pull request's title and description describe it: its commits, and what
// it changes file by file, with the diffs that fit.
func branchNow(r Report) string {
	var b strings.Builder
	if len(r.Log) > 0 {
		b.WriteString("Its commits, oldest first:\n")
		for _, c := range r.Log {
			b.WriteString("- " + c.Subject + "\n")
		}
	} else if len(r.Commits) > 0 {
		b.WriteString("Its commits, oldest first:\n")
		for _, c := range r.Commits {
			b.WriteString("- " + c + "\n")
		}
	}
	if len(r.Changes) == 0 {
		return strings.TrimSpace(b.String())
	}
	b.WriteString("\nWhat it changes over its base:\n")
	for _, c := range r.Changes {
		fmt.Fprintf(&b, "- %s %s, +%d -%d\n", c.Status, c.Path, c.Additions, c.Deletions)
	}
	left, whole := branchDiffLimit, true
	var diff strings.Builder
	for _, c := range r.Changes {
		switch p := strings.TrimSpace(c.Patch); {
		case p == "":
			whole = whole && c.Additions+c.Deletions == 0
		case len(p) > left:
			whole = false
		default:
			diff.WriteString("diff --git a/" + c.Path + " b/" + c.Path + "\n" + p + "\n")
			left -= len(p)
		}
	}
	if diff.Len() > 0 {
		heading := "\nIts diff:\n\n"
		if !whole {
			heading = "\nIts diff, without the files whose diff does not fit here:\n\n"
		}
		b.WriteString(heading + "```diff\n" + diff.String() + "```\n")
	}
	return strings.TrimSpace(b.String())
}

// templatePaths are where a repository keeps its template for pull requests, as GitHub reads it.
var templatePaths = []string{".github/pull_request_template.md", ".github/PULL_REQUEST_TEMPLATE.md"}

// prTemplate is the repository's template for pull requests in the worktree at dir, or "" when it has none.
func prTemplate(dir string) string {
	if dir == "" {
		return ""
	}
	for _, p := range templatePaths {
		if data, err := os.ReadFile(filepath.Join(dir, p)); err == nil && len(data) <= 64<<10 {
			if t := strings.TrimSpace(string(data)); t != "" {
				return t
			}
		}
	}
	return ""
}

const (
	describeStart = "DESCRIPTION"
	describeEnd   = "END DESCRIPTION"
	titleMark     = "TITLE:"
)

// describe has the task's agent, in its own session, write the title and the description of its pull request, as
// prompt asks. A run that fails writes neither.
func (f Factory) describe(ctx context.Context, t Task, id, session, evidence string, inbox bool, w repo.Worktree, prompt string) (string, string, *agent.Result) {
	res, _, err := f.run(ctx, t, id, RunDescribe, learnSpec(t, session, evidence, prompt, inbox), w)
	if err != nil || res.IsError {
		return "", "", &res
	}
	return titleIn(res.Text), descriptionIn(res.Text), &res
}

// titleIn is the title a describe run's reply gives on its line outside the description, or none when it gives none.
func titleIn(text string) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == describeStart {
			break
		}
		if strings.HasPrefix(line, "**") {
			line = strings.TrimSpace(strings.ReplaceAll(line, "**", ""))
		}
		if rest, ok := strings.CutPrefix(line, titleMark); ok {
			title := strings.Trim(strings.TrimSpace(rest), "`\"'")
			return clip(strings.TrimSpace(title), 120)
		}
	}
	return ""
}

// descriptionIn is the description between the markers of a describe run's reply, or none when it has no start: the
// rest of the reply is for kamar, not for the pull request.
func descriptionIn(text string) string {
	var lines []string
	in := false
	for _, line := range strings.Split(text, "\n") {
		switch strings.TrimSpace(line) {
		case describeStart:
			in, lines = true, nil
			continue
		case describeEnd:
			in = false
			continue
		}
		if in {
			lines = append(lines, line)
		}
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}
