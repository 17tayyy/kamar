package factory

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/secretproxy"
)

// MergeCheck is a pull request to try merged into its base as the base is now: the repository's source and the
// address and token to fetch the pull request's head from, its number, base and head, and the gates to run on the
// merge, with the repository's setup command and secrets.
type MergeCheck struct {
	Source   string
	FetchURL string
	Token    string
	Number   int
	Base     string
	Head     string
	Gates    []gates.Gate
	Setup    string
	Secrets  map[string]string
	Hosted   []secretproxy.Secret `json:",omitempty"`
}

// MergeChecked is how a pull request went merged into its base: the base's head it was merged into, the files that
// conflict, when it does not merge, and otherwise how the setup, when there is one, and each gate went.
type MergeChecked struct {
	Tip       string
	Conflicts []string
	Setup     *gates.Outcome
	Gates     []gates.Outcome
	// Leaks are the requests of the setup and the gates kamar cut, as Report.Leaks.
	Leaks []secretproxy.Leak `json:",omitempty"`
}

// Passed says whether the merge went clean and every gate passed on it.
func (m MergeChecked) Passed() bool {
	return len(m.Conflicts) == 0 && (m.Setup == nil || m.Setup.OK) && gates.Passed(m.Gates)
}

// OutOfMemory names the setup or the gates the kernel killed for going over the memory limit kamar holds the processes of
// its tasks to, when every one that failed was killed so: such a check did not fit, and says nothing of the pull
// request. It names none when none was, or when another failed otherwise, which says the pull request fails.
func (m MergeChecked) OutOfMemory() []string {
	var names []string
	failed := m.Gates
	if m.Setup != nil {
		failed = append([]gates.Outcome{*m.Setup}, failed...)
	}
	for _, o := range failed {
		switch {
		case o.OK:
		case o.OutOfMemory:
			names = append(names, o.Gate.Name)
		default:
			return nil
		}
	}
	return names
}

// CheckMerged runs a pull request's gates on its head merged into its base as kamar's clone, fetched now, has it,
// without an agent: in a worktree of its own, which it removes after. The gates it runs are those the merge touches,
// on either side, and they run in this computer's heavy turn, as a task's do. The setup and the gates run as a task's
// do too: in kamar's slice, held to the memory limit of the tasks' processes when there is one, with their
// oom_score_adj, out of kamar's own memory.
func (f Factory) CheckMerged(ctx context.Context, c MergeCheck) (MergeChecked, error) {
	var out MergeChecked
	dir := repo.CloneDir(f.Data, c.Source)
	at := filepath.Join(f.Data, "checks", fmt.Sprintf("%s-%d-%d", repo.Name(c.Source), c.Number, time.Now().UnixNano()))
	var clone repo.Clone
	var w repo.Worktree
	var err error
	repo.Locked(dir, func() {
		if clone, err = repo.Sync(ctx, c.Source, dir, c.Token); err != nil {
			return
		}
		if !clone.Has(ctx, c.Head) {
			_ = clone.Fetch(ctx, c.FetchURL, c.Token, fmt.Sprintf("+refs/pull/%d/head:refs/kamar/pull/%d", c.Number, c.Number))
		}
		if !clone.Has(ctx, c.Head) {
			err = fmt.Errorf("kamar's clone of %s does not have %s, the head of #%d", repo.Name(c.Source), short(c.Head), c.Number)
			return
		}
		if out.Tip, err = clone.Resolve(ctx, "origin/"+c.Base); err != nil {
			err = fmt.Errorf("kamar's clone of %s has no branch %s, the base of #%d", repo.Name(c.Source), c.Base, c.Number)
			return
		}
		w, out.Conflicts, err = clone.AddMerged(ctx, at, out.Tip, c.Head, f.Identity)
	})
	defer func() {
		if clone.Dir == "" {
			return
		}
		repo.Locked(dir, func() {
			_ = clone.RemoveWorktree(context.WithoutCancel(ctx), repo.Worktree{Dir: at})
		})
		_ = os.RemoveAll(at)
	}()
	if err != nil || len(out.Conflicts) > 0 {
		return out, err
	}
	t, _, closeProxy, err := f.withProxy(Task{ID: filepath.Base(at), Source: c.Source, Base: c.Base, Gates: c.Gates, Setup: c.Setup, Secrets: c.Secrets, Hosted: c.Hosted})
	if err != nil {
		return out, err
	}
	defer closeProxy()
	f, dropTemp, err := f.withTemp(newID())
	if err != nil {
		return out, err
	}
	defer dropTemp(ctx)
	if c.Setup != "" {
		o := f.setup(ctx, t, fmt.Sprintf("pull-%d", c.Number), w)
		out.Setup, out.Leaks = &o, t.proxy.Leaks()
		if !o.OK {
			return out, nil
		}
	}
	out.Gates = f.runGates(ctx, w, t)
	out.Leaks = t.proxy.Leaks()
	return out, ctx.Err()
}
