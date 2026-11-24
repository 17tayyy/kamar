package factory

import (
	"context"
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

const (
	describeStart = "DESCRIPTION"
	describeEnd   = "END DESCRIPTION"
)

// describe has the task's agent, in its own session, write the description of its pull request for a public
// repository. A run that fails writes none: the pull request then says only its checks.
func (f Factory) describe(ctx context.Context, t Task, id, session, evidence string, inbox bool, w repo.Worktree) (string, *agent.Result) {
	res, _, err := f.run(ctx, t, id, "describe", learnSpec(t, session, evidence, describePrompt, inbox), w)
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
