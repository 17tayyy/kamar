package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/intake"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/store"
)

// liveGitHub takes issues from GitHub as kamar's settings say now, once kamar reaches GitHub, as often as github.every
// says.
type liveGitHub struct {
	intake.GitHub
	last time.Time
}

func (l *liveGitHub) Poll(ctx context.Context) (int, error) {
	if time.Since(l.last) < l.Config.Get().GitHub.Interval() || !github.Connected() {
		return 0, nil
	}
	l.last = time.Now()
	return l.GitHub.Poll(ctx)
}

// issueText is what the planner of a task reads, from where its issue is: owner/name#n is one of GitHub.
func issueText(inLinear, onGitHub func(context.Context, store.Task) string) func(context.Context, store.Task) string {
	return func(ctx context.Context, t store.Task) string {
		if strings.Contains(t.Issue, "#") {
			return onGitHub(ctx, t)
		}
		return inLinear(ctx, t)
	}
}

// intakes takes issues from each of several places: one that fails does not keep it from the others.
type intakes []queue.Intake

func (in intakes) Poll(ctx context.Context) (int, error) {
	taken, errs := 0, []error{}
	for _, i := range in {
		n, err := i.Poll(ctx)
		taken, errs = taken+n, append(errs, err)
	}
	return taken, errors.Join(errs...)
}
