package factory

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
)

// Publisher pushes a task's branch and opens its pull request.
type Publisher interface {
	Push(ctx context.Context, w repo.Worktree) error
	OpenPR(ctx context.Context, pr github.PR) (github.Opened, error)
}

// ErrNotDone refuses to publish a task that is not done.
var ErrNotDone = errors.New("the task is not done: its branch stays here")

// Publish pushes the branch of a done task and opens a draft pull request for it, titled as its one commit, or as
// the first line of the task when it has more.
func (f Factory) Publish(ctx context.Context, r Report, t Task, p Publisher) (github.Opened, error) {
	if !r.Done() {
		return github.Opened{}, ErrNotDone
	}
	if err := p.Push(ctx, r.Worktree); err != nil {
		return github.Opened{}, fmt.Errorf("pushing %s: %w", r.Worktree.Branch, err)
	}
	title := clip(firstLine(t.Text), 72)
	if len(r.Commits) == 1 && !r.CommittedBy {
		title = r.Commits[0]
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
	if summary := strings.TrimSpace(r.Agent.Text); summary != "" {
		b.WriteString("\n## What the agent says\n\n" + summary + "\n")
	}
	if len(r.Gates) > 0 {
		b.WriteString("\n## Checks\n\n")
		for _, g := range r.Gates {
			fmt.Fprintf(&b, "- %s: `%s` passed\n", g.Gate.Name, g.Gate.Command)
		}
	}
	fmt.Fprintf(&b, "\nkamar task %s, branch %s from %s.\n", r.ID, r.Worktree.Branch, strings.TrimPrefix(r.Worktree.Base, "origin/"))
	return b.String()
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
