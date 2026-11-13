package factory

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
)

// Publisher pushes a task's branch and opens its pull request.
type Publisher interface {
	Push(ctx context.Context, w repo.Worktree) error
	OpenPR(ctx context.Context, pr github.PR) (github.Opened, error)
}

// ErrNotDone refuses to publish a task that is neither done nor waiting for a person.
var ErrNotDone = errors.New("the task is not done: its branch stays here")

// Publishable reports whether a task's branch is worth a pull request: it is done, or it needs a person and has
// commits for them to look at.
func (r Report) Publishable() bool {
	return r.Done() || r.NeedsHuman && len(r.Commits) > 0
}

// Publish pushes the branch of a done task, or of one that needs a person, and opens a draft pull request for it. Its
// title is the task's one commit, or the first line of the task, marked when a person has to take over.
func (f Factory) Publish(ctx context.Context, r Report, t Task, p Publisher) (github.Opened, error) {
	if !r.Publishable() {
		return github.Opened{}, ErrNotDone
	}
	if err := p.Push(ctx, r.Worktree); err != nil {
		return github.Opened{}, fmt.Errorf("pushing %s: %w", r.Worktree.Branch, err)
	}
	title := clip(firstLine(t.Text), 72)
	if len(r.Commits) == 1 && !slices.ContainsFunc(r.Rounds, func(rd Round) bool { return rd.CommittedBy }) {
		title = r.Commits[0]
	}
	if r.NeedsHuman {
		title = clip("[needs human] "+title, 80)
	}
	return p.OpenPR(ctx, github.PR{
		Title: title,
		Head:  r.Worktree.Branch,
		Base:  strings.TrimPrefix(r.Worktree.Base, "origin/"),
		Body:  prBody(r, t),
		Draft: true,
	})
}

func prBody(r Report, t Task) string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(t.Text) + "\n")
	last := r.Last()
	if r.NeedsHuman {
		b.WriteString("\n## Needs a human\n\n" + upper(r.Why) + ".\n")
	}
	if summary := strings.TrimSpace(last.Agent.Text); summary != "" {
		b.WriteString("\n## What the agent says\n\n" + summary + "\n")
	}
	if v := last.Review; v != nil && v.Invalid == "" {
		b.WriteString("\n## Review\n\n")
		if v.Summary != "" {
			b.WriteString(v.Summary + "\n\n")
		}
		if len(v.Findings) > 0 {
			b.WriteString(listFindings(v.Findings))
		} else {
			b.WriteString("No findings.\n")
		}
	}
	if len(last.Gates) > 0 {
		b.WriteString("\n## Checks\n\n")
		for _, g := range last.Gates {
			state := "passed"
			if !g.OK {
				state = "failed"
			}
			fmt.Fprintf(&b, "- %s: `%s` %s\n", g.Gate.Name, g.Gate.Command, state)
		}
	}
	rounds := "1 round"
	if len(r.Rounds) != 1 {
		rounds = fmt.Sprintf("%d rounds", len(r.Rounds))
	}
	fmt.Fprintf(&b, "\nkamar task %s, branch %s from %s, in %s.\n", r.ID, r.Worktree.Branch, strings.TrimPrefix(r.Worktree.Base, "origin/"), rounds)
	return b.String()
}

func upper(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
