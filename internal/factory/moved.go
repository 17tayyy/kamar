package factory

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/17tayyy/kamar/internal/repo"
)

// MovedOn starts what kamar, not the user, tells a task to go on with once the user moved it to another computer while
// it ran; the store's reply starts with this.
const MovedOn = "Kamar: the user moved this task to another computer while you worked"

// NewAgent is how a task that ran before went on with a new agent, on another computer or in a new worktree: the agents
// before it left their sessions where it cannot go on in them.
type NewAgent struct {
	// After is how many rounds ran before it.
	After int
	// Has is how much of what they did its worktree had when it was made.
	Has kept `json:",omitempty"`
	// Asked is what the agent before it asked the user, and Told what the user, or kamar, said since: it starts with
	// both, also when what starts it is tried again because the setup, or Claude Code, failed there before it did.
	Asked string   `json:",omitempty"`
	Told  []string `json:",omitempty"`
	// Left is the report as the agents before it left it, without its rounds, on the computer that has their work: the
	// task goes on from it when it comes back there before the new agent started.
	Left *Report `json:",omitempty"`
}

// Session is the last session the task's agent left to go on in where its worktree is; empty when there is none, as
// when only the agents before a new one left theirs.
func (r Report) Session() string {
	rounds := r.Rounds
	if r.NewAgent != nil {
		rounds = rounds[min(r.NewAgent.After, len(rounds)):]
	}
	for i := len(rounds) - 1; i >= 0; i-- {
		if id := rounds[i].Agent.SessionID; id != "" {
			return id
		}
	}
	return ""
}

// LeftOn is the computer that has what the task's agents did so far while the new agent that was to go on with it on
// another one, or here, has not started, as store.MachineKey names it; empty otherwise, as Machine has it then.
func (r Report) LeftOn() string {
	if r.NewAgent == nil || r.NewAgent.Left == nil || r.began() {
		return ""
	}
	return r.NewAgent.Left.Machine
}

// back is the task as it was when the user moved it from this computer, when it comes back before an agent started on
// any other: what its agent did, published or not, and its session are here, and it goes on in them with all it was told
// since.
func (t Task) back() Task {
	if !t.Moved || t.Prior == nil || t.Prior.LeftOn() != t.Machine {
		return t
	}
	p := t.Prior
	r := *p.NewAgent.Left
	r.Rounds = slices.Clone(p.Rounds[:min(p.NewAgent.After, len(p.Rounds))])
	if _, err := os.Stat(r.Worktree.Dir); err != nil && r.Lost == "" {
		r.Lost = "its worktree, " + r.Worktree.Dir + ", is gone from the computer that ran it"
	}
	t.Reply = t.newAgent().told()
	t.Moved, t.Prior = false, &r
	return t
}

// startsHere says whether a task that ran before starts on this computer with a new agent: another one has its worktree
// and its session, its worktree is gone, or the new agent it was to start with, or the one it had before the user moved
// it, and back, left no session to go on in.
func (t Task) startsHere() bool {
	p := t.Prior
	if p == nil || t.Moved || p.Lost != "" {
		return p != nil
	}
	return (p.NewAgent != nil || strings.HasPrefix(t.Reply, MovedOn)) && !p.began()
}

// LeftSession is Session, but for one of a round Claude Code could not run, which has nothing in it to go on from.
func (r Report) LeftSession() string {
	if u, ok := unblocked(&r); ok {
		r = u
	}
	return r.Session()
}

// began says the agent the task goes on with left a session.
func (r Report) began() bool { return r.LeftSession() != "" }

// lost is the report of a task that cannot go on where it ran, why saying so, which keeps what the user told it to go on
// with for the agent that does once the user moves it.
func (r Report) lost(why, reply string) Report {
	r.Lost = why
	return r.unheard(reply)
}

// unheard is the report with something the user said that no agent got.
func (r Report) unheard(said string) Report {
	if said = strings.TrimSpace(said); said != "" && !slices.Contains(r.Unheard, said) {
		r.Unheard = append(slices.Clone(r.Unheard), said)
	}
	return r
}

// newAgent is what the agent that starts on the task here starts with, with what the one before it was to start with
// when it never did.
func (t Task) newAgent() *NewAgent {
	p := t.Prior
	n := &NewAgent{After: len(p.Rounds), Asked: strings.TrimSpace(cmp.Or(p.Question, p.Last().Asked))}
	if p.NewAgent != nil && !p.began() {
		n.Asked, n.Told, n.Left = cmp.Or(n.Asked, p.NewAgent.Asked), slices.Clone(p.NewAgent.Told), p.NewAgent.Left
	} else if p.began() {
		left := *p
		left.Rounds, left.Unheard = nil, nil
		if left.NewAgent != nil {
			// It started, so what the agents before it left is no longer where the task goes on from.
			was := *left.NewAgent
			was.Left = nil
			left.NewAgent = &was
		}
		n.Left = &left
	}
	for _, said := range append(slices.Clone(p.Unheard), strings.TrimSpace(t.Reply)) {
		if said != "" && !slices.Contains(n.Told, said) {
			n.Told = append(n.Told, said)
		}
	}
	return n
}

// kept is how much of what a task did before is in the worktree a new agent goes on with it in.
type kept int

const (
	keptNothing   kept = iota
	keptPublished      // the commits that were published
	keptCommits        // every commit, published or not
)

// startHere is the report of a task that ran before, ready for a new agent to go on with it here, its NewAgent. Its
// worktree is the one it has here, or one on its own branch when only its folder is gone from this computer; else one on
// the branch as origin has it, or, when it was never published, on a new one from the task's base. Of a task another
// computer ran since, what an earlier run left here is older than what is published, and goes; back says when none did.
func (f Factory) startHere(ctx context.Context, t Task, id string) (r Report, err error) {
	r = *t.Prior
	r.Rounds = slices.Clone(t.Prior.Rounds)
	r.NeedsHuman, r.Why, r.Question, r.Decision, r.Secret, r.Lost = false, "", "", nil, "", ""
	r.NewAgent, r.Unheard = t.newAgent(), nil
	w := t.Prior.Worktree
	if !t.Moved && t.Prior.Machine == t.Machine && w.Branch != "" && w.Base != "" {
		made, found, err := f.stillHere(ctx, t, id)
		if err != nil {
			return *t.Prior, err
		}
		if found {
			if was := t.Prior.NewAgent; was != nil && !t.Prior.began() {
				r.NewAgent.Has = was.Has
			} else if commits, err := made.Commits(ctx); err != nil {
				return *t.Prior, err
			} else if len(commits) > 0 {
				r.NewAgent.Has = keptCommits
			}
			r.Worktree, r.Setup = made, nil
			return r, nil
		}
	}
	if err := f.dropWorktree(ctx, t.Source, id); err != nil {
		return *t.Prior, err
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
			return *t.Prior, err
		}
		if published {
			r.Worktree, r.Machine, r.Setup, r.NewAgent.Has = made, t.Machine, nil, keptPublished
			return r, nil
		}
	}
	made, public, setup, err := f.worktree(ctx, t, id)
	if err != nil {
		return *t.Prior, err
	}
	r.Worktree, r.Public, r.Setup, r.Machine = made, public, setup, t.Machine
	r.Commits, r.DiffStat, r.Log, r.Changes, r.Unpushed = nil, "", nil, nil, nil
	r.Title, r.Description, r.Describe, r.PRText = "", "", nil, ""
	return r, nil
}

// stillHere is the worktree of a task this computer ran last: the one it has, as when its setup failed, or, when only
// its folder is gone, a new one on its branch, with commits nobody else may have; false when the clone has no such
// branch either.
func (f Factory) stillHere(ctx context.Context, t Task, id string) (w repo.Worktree, found bool, err error) {
	w = t.Prior.Worktree
	if _, err := os.Stat(w.Dir); w.Dir != "" && err == nil {
		if t.Prior.Last().Cut {
			return w, true, stopCutRound(ctx, w.Dir)
		}
		return w, true, nil
	}
	if err := f.dropFolders(ctx, t.Source, id); err != nil {
		return w, false, err
	}
	clone := repo.Clone{Dir: repo.CloneDir(f.Data, t.Source)}
	repo.Locked(clone.Dir, func() {
		w, found, err = clone.AddLocal(ctx, filepath.Join(f.Data, "worktrees", id), w.Branch, w.Base)
	})
	return w, found, err
}

// movedPrompt is what the new agent of r is told, after the task, to go on with one that ran before, as prior says: what
// its branch has of the work so far, what the agent before said last or asked, and what it goes on with.
func movedPrompt(prior, r Report) string {
	var b strings.Builder
	w, n, from := r.Worktree, r.NewAgent, prior.Machine
	if i := min(n.After, len(r.Rounds)) - 1; i >= 0 {
		from = cmp.Or(r.Rounds[i].Machine, from)
	}
	switch {
	case prior.Lost != "":
		b.WriteString("\n\nThis task ran before, with another agent, in a worktree that is gone, and goes on here with you. ")
	case from == r.Machine:
		b.WriteString("\n\nThis task ran before, with another agent, and goes on here with you. ")
	default:
		b.WriteString("\n\nThis task ran before on another computer, with another agent, and goes on here with you. ")
	}
	if n.Has != keptNothing {
		commits := "every commit that was published"
		if n.Has == keptCommits {
			commits = "every commit it has, published or not, but nothing of what was left uncommitted"
		}
		b.WriteString("Its branch, " + w.Branch + ", is the one you are on, with " + commits + ": read what it did with git log " +
			w.Base + "..HEAD and git diff " + w.Base + "...HEAD, and go on from there without redoing it.")
	} else {
		b.WriteString("Nothing it did was published, so this worktree has none of it: start the work anew.")
	}
	for i := len(r.Rounds) - 1; i >= 0; i-- {
		if said := strings.TrimSpace(r.Rounds[i].Agent.Text); said != "" {
			b.WriteString("\n\nWhat the agent before you said last:\n\n" + said)
			break
		}
	}
	if told := toldBefore(r.Rounds[:min(n.After, len(r.Rounds))]); len(told) > 0 {
		b.WriteString("\n\nWhat the user told it as it went, the oldest first, which still holds:\n\n" + strings.Join(told, "\n\n"))
	}
	if n.Asked != "" {
		b.WriteString("\n\nWhat it asked the user:\n\n" + n.Asked)
	}
	if len(n.Told) > 0 {
		b.WriteString("\n\nWhat it is to go on with now, which comes after the task and wins over it where they differ:\n\n" + n.told())
	}
	return b.String() + "\n"
}

// toldBefore is what the user told the agent of those rounds to go on with, each with the question it answers.
func toldBefore(rounds []Round) []string {
	var all []string
	for i, rd := range rounds {
		told := strings.TrimSpace(rd.Told)
		if told == "" || strings.HasPrefix(told, "Kamar: ") {
			// Kamar's own words, of where that run stopped, say nothing to this one.
			continue
		}
		if i > 0 && rounds[i-1].Asked != "" {
			told = "Asked: " + strings.TrimSpace(rounds[i-1].Asked) + "\n\nThe user said: " + told
		}
		all = append(all, told)
	}
	return all
}

// told is what the user, or kamar, said for the agent to start with.
func (n NewAgent) told() string { return strings.Join(n.Told, "\n\n") }
