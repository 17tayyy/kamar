package factory

import (
	"context"
	"path/filepath"
	"slices"
	"strings"

	"github.com/17tayyy/kamar/internal/repo"
)

// MovedOn starts what kamar, not the user, tells a task to go on with once the user moved it to another computer while
// it ran; the store's reply starts with this.
const MovedOn = "Kamar: the user moved this task to another computer while you worked"

// startsHere says whether a task that ran before starts on this computer with a new agent: another one has its worktree
// and its session, its worktree is gone, or it was stopped to be moved, and back, before its agent left a session to go
// on in.
func (t Task) startsHere() bool {
	return t.Prior != nil && (t.Moved || t.Prior.Lost != "" || strings.HasPrefix(t.Reply, MovedOn) && !hasSession(t.Prior.Rounds))
}

// startHere is the report of a task another computer ran, ready for a new agent to go on with it here: in a worktree on
// its branch as origin has it, or, when the branch was never published, on a new one from the task's base, which
// published tells apart. What an earlier run of the task left on this computer is older than that, and goes.
func (f Factory) startHere(ctx context.Context, t Task, id string) (r Report, published bool, err error) {
	if err := f.dropWorktree(ctx, t.Source, id); err != nil {
		return *t.Prior, false, err
	}
	r = *t.Prior
	r.Rounds = slices.Clone(t.Prior.Rounds)
	r.NeedsHuman, r.Why, r.Question, r.Decision, r.Secret, r.Lost = false, "", "", nil, "", ""
	w := t.Prior.Worktree
	if w.Branch != "" && w.Base != "" {
		dir := repo.CloneDir(f.Data, t.Source)
		var made repo.Worktree
		repo.Locked(dir, func() {
			var clone repo.Clone
			if clone, err = repo.Sync(ctx, t.Source, dir, f.token(t.Source)); err == nil {
				made, published, err = clone.AddPublished(ctx, filepath.Join(f.Data, "worktrees", id), w.Branch, w.Base)
			}
		})
		if err != nil {
			return *t.Prior, published, err
		}
		if published {
			r.Worktree, r.Machine, r.Setup = made, t.Machine, nil
			return r, true, nil
		}
	}
	made, public, setup, err := f.worktree(ctx, t, id)
	if err != nil {
		return *t.Prior, false, err
	}
	r.Worktree, r.Public, r.Setup, r.Machine = made, public, setup, t.Machine
	r.Commits, r.DiffStat, r.Log, r.Changes, r.Unpushed = nil, "", nil, nil, nil
	r.Title, r.Description, r.Describe, r.PRText = "", "", nil, ""
	return r, false, nil
}

// movedPrompt is what a new agent is told, after the task, to go on with one another computer ran: whether the branch
// has the work so far, what the agent before said last or asked, and what it goes on with.
func movedPrompt(prior Report, w repo.Worktree, reply string, published bool) string {
	var b strings.Builder
	if prior.Lost != "" {
		b.WriteString("\n\nThis task ran before, with another agent, in a worktree that is gone, and goes on here with you. ")
	} else {
		b.WriteString("\n\nThis task ran before on another computer, with another agent, and goes on here with you. ")
	}
	if published {
		b.WriteString("Its branch, " + w.Branch + ", is the one you are on, with every commit that was published: read what it did with git log " +
			w.Base + "..HEAD and git diff " + w.Base + "...HEAD, and go on from there without redoing it.")
	} else {
		b.WriteString("Nothing it did was published, so this worktree has none of it: start the work anew.")
	}
	for i := len(prior.Rounds) - 1; i >= 0; i-- {
		if said := strings.TrimSpace(prior.Rounds[i].Agent.Text); said != "" {
			b.WriteString("\n\nWhat the agent before you said last:\n\n" + said)
			break
		}
	}
	if q := strings.TrimSpace(prior.Question); q != "" {
		b.WriteString("\n\nWhat it asked the user:\n\n" + q)
	}
	if reply = strings.TrimSpace(reply); reply != "" {
		b.WriteString("\n\nWhat it is to go on with now, which comes after the task and wins over it where they differ:\n\n" + reply)
	}
	return b.String() + "\n"
}
