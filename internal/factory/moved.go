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

// kept is how much of what a task did before is in the worktree a new agent goes on with it in.
type kept int

const (
	keptNothing   kept = iota
	keptPublished      // the commits that were published
	keptCommits        // every commit, published or not
)

// startHere is the report of a task that ran before, ready for a new agent to go on with it here. Its worktree is on
// the task's own branch when only its folder is gone from this computer, else on the branch as origin has it, or, when
// it was never published, on a new one from the task's base; has tells them apart. Of a task another computer ran since,
// what an earlier run left here is older than what is published, and goes.
func (f Factory) startHere(ctx context.Context, t Task, id string) (r Report, has kept, err error) {
	r = *t.Prior
	r.Rounds = slices.Clone(t.Prior.Rounds)
	r.NeedsHuman, r.Why, r.Question, r.Decision, r.Secret, r.Lost = false, "", "", nil, "", ""
	w := t.Prior.Worktree
	if t.onlyLostItsFolder() {
		made, found, err := f.onItsBranch(ctx, t, id)
		if err != nil {
			return *t.Prior, keptNothing, err
		}
		if found {
			r.Worktree, r.Machine, r.Setup = made, t.Machine, nil
			return r, keptCommits, nil
		}
	}
	if err := f.dropWorktree(ctx, t.Source, id); err != nil {
		return *t.Prior, keptNothing, err
	}
	if w.Branch != "" && w.Base != "" {
		dir := repo.CloneDir(f.Data, t.Source)
		var made repo.Worktree
		var published bool
		repo.Locked(dir, func() {
			var clone repo.Clone
			if clone, err = repo.Sync(ctx, t.Source, dir, f.token(t.Source)); err == nil {
				made, published, err = clone.AddPublished(ctx, filepath.Join(f.Data, "worktrees", id), w.Branch, w.Base)
			}
		})
		if err != nil {
			return *t.Prior, keptNothing, err
		}
		if published {
			r.Worktree, r.Machine, r.Setup = made, t.Machine, nil
			return r, keptPublished, nil
		}
	}
	made, public, setup, err := f.worktree(ctx, t, id)
	if err != nil {
		return *t.Prior, keptNothing, err
	}
	r.Worktree, r.Public, r.Setup, r.Machine = made, public, setup, t.Machine
	r.Commits, r.DiffStat, r.Log, r.Changes, r.Unpushed = nil, "", nil, nil, nil
	r.Title, r.Description, r.Describe, r.PRText = "", "", nil, ""
	return r, keptNothing, nil
}

// onlyLostItsFolder says whether this computer is the last one that ran the task and only the folder of its worktree is
// gone: its branch, with commits nobody else may have, can still be in the clone.
func (t Task) onlyLostItsFolder() bool {
	p := t.Prior
	return !t.Moved && p.Lost != "" && p.Machine == t.Machine && p.Worktree.Branch != "" && p.Worktree.Base != ""
}

// onItsBranch makes the worktree of a task that lost its folder on the branch the clone here has of it, and reports
// whether it has one.
func (f Factory) onItsBranch(ctx context.Context, t Task, id string) (made repo.Worktree, found bool, err error) {
	if err := f.dropFolders(ctx, t.Source, id); err != nil {
		return made, false, err
	}
	clone, w := repo.Clone{Dir: repo.CloneDir(f.Data, t.Source)}, t.Prior.Worktree
	repo.Locked(clone.Dir, func() {
		made, found, err = clone.AddLocal(ctx, filepath.Join(f.Data, "worktrees", id), w.Branch, w.Base)
	})
	return made, found, err
}

// movedPrompt is what a new agent is told, after the task, to go on with one that ran before: what its branch has of
// the work so far, what the agent before said last or asked, and what it goes on with.
func movedPrompt(prior Report, w repo.Worktree, reply string, has kept) string {
	var b strings.Builder
	if prior.Lost != "" {
		b.WriteString("\n\nThis task ran before, with another agent, in a worktree that is gone, and goes on here with you. ")
	} else {
		b.WriteString("\n\nThis task ran before on another computer, with another agent, and goes on here with you. ")
	}
	if has != keptNothing {
		commits := "every commit that was published"
		if has == keptCommits {
			commits = "every commit it has, published or not, but nothing of what was left uncommitted"
		}
		b.WriteString("Its branch, " + w.Branch + ", is the one you are on, with " + commits + ": read what it did with git log " +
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
