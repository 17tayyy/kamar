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

Answer from what you already know, without using any tool: run, read and change nothing. Reply with the description alone, between a line that says only ` + describeStart + ` and one that says only ` + describeEnd + `.`

// templatePrompt asks the agent to fill the repository's template for pull requests, which follows it; publicOnes says
// what it must leave out of it on a public repository.
const templatePrompt = `Apart from your summary, write the pull request's description, starting from the repository's template for pull requests, which comes below: keep its headings and their order, and fill each section with what you did and saw, in the language the template is in. Where a section asks for something that does not apply or that you did not do, say so in one line rather than leave it empty or make it up. Leave out the template's own instructions and comments once you have filled their section. Do not add a review or a list of checks: they go below it.
%s
Answer from what you already know, without using any tool: run, read and change nothing. Reply with the description alone, between a line that says only ` + describeStart + ` and one that says only ` + describeEnd + `.

The template:

%s`

const publicOnes = `
Your work goes to a public repository, where anyone can read its pull request: write in plain, neutral terms, and name nothing internal: no people, machines, paths outside the repository, domains, tools that took part in the work, customers, issues or tasks.
`

// describePromptFor is what the agent is asked for its pull request's description: to fill the repository's template,
// when it has one, or else, on a public repository, a few lines for anyone to read.
func describePromptFor(public bool, template string) string {
	if template == "" {
		return describePrompt
	}
	note := ""
	if public {
		note = publicOnes
	}
	return fmt.Sprintf(templatePrompt, note, template)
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
)

// describe has the task's agent, in its own session, write the description of its pull request, as prompt asks: for a
// public repository, or from the repository's template. A run that fails writes none.
func (f Factory) describe(ctx context.Context, t Task, id, session, evidence string, inbox bool, w repo.Worktree, prompt string) (string, *agent.Result) {
	res, _, err := f.run(ctx, t, id, "describe", learnSpec(t, session, evidence, prompt, inbox), w)
	if err != nil || res.IsError {
		return "", &res
	}
	return descriptionIn(res.Text), &res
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
