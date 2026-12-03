package watch

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
)

// A pull request merged into a base can break another open on it without conflicting with it, as when it renames a
// function the other calls: GitHub still says the other merges clean, with the checks it ran before. So when one is
// merged, kamar runs the gates of each open pull request of a task that touches one of its files on the pull request
// merged into the base as it is now, which costs no agent. When they fail, the task's agent brings it up to date, as
// fixBase has it do, BaseFixes times at most, and automerge says its checks are stale; when they pass, nothing else.

// BaseBroke starts what kamar tells a task's agent to bring its pull request up to date with a base that breaks it
// without conflicting. It must not start as BaseFix does: Stale gives those back when nothing conflicts.
const BaseBroke = "Kamar: what came into the base of your pull request breaks it"

// BaseMoved is the flag that keeps, by repository, when the last merge kamar checked the open pull requests against
// was merged.
func BaseMoved(name string) string { return "base-moved:" + name }

// StaleChecks is the flag that keeps the head of a pull request whose gates failed on it merged into its base as it is
// now: its checks are stale while it is its head.
func StaleChecks(name string, number int) string {
	return fmt.Sprintf("stale-checks:%s#%d", name, number)
}

func baseBrokeFlag(id string) string { return "basebroke:" + id }

// baseMoved checks, against each pull request merged into a base of the repository since it last looked, the open
// pull requests of tasks on that base that touch one of its files, each once with the base as it is now. The first time
// it only notes where it starts from.
func (w *Watcher) baseMoved(ctx context.Context, r config.Repo, client github.Client, gr github.Repo, fixes bool) error {
	name := gr.String()
	pulls, err := w.Store.Pulls(name, false, 1000)
	if err != nil {
		return err
	}
	raw, _, _ := w.Store.Flag(BaseMoved(name))
	since, _ := time.Parse(time.RFC3339Nano, raw)
	newest := since
	var came []store.Pull
	for _, p := range pulls {
		if p.Pull.Merged == nil || !p.Pull.Merged.After(since) {
			continue
		}
		if p.Pull.Merged.After(newest) {
			newest = p.Pull.Merged.UTC()
		}
		if raw != "" {
			came = append(came, p)
		}
	}
	if raw == "" && newest.IsZero() {
		newest = w.clock().UTC()
	}
	slices.SortFunc(came, func(a, b store.Pull) int { return a.Pull.Merged.Compare(*b.Pull.Merged) })
	var errs []string
	for _, p := range pulls {
		if p.TaskID == "" || !p.Pull.Open() || !(fixes || w.automerging(r, name, p)) {
			continue
		}
		var touched []store.Pull
		for _, m := range came {
			if m.Pull.Base == p.Pull.Base && overlap(m.Files, p.Files) {
				touched = append(touched, m)
			}
		}
		if len(touched) == 0 {
			continue
		}
		if err := w.checkMerged(ctx, r, client, gr, p, touched, fixes); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			errs = append(errs, fmt.Sprintf("%s#%d: %v", name, p.Pull.Number, err))
		}
	}
	if !newest.Equal(since) {
		if err := w.Store.SetFlag(BaseMoved(name), newest.Format(time.RFC3339Nano)); err != nil {
			return err
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("checking pull requests on their moved base: %s", strings.Join(errs, "; "))
	}
	return nil
}

// overlap says whether two pull requests touch one same file, by its path now or before it was renamed.
func overlap(a, b []github.File) bool {
	paths := map[string]bool{}
	for _, f := range a {
		paths[f.Path] = true
		if f.Previous != "" {
			paths[f.Previous] = true
		}
	}
	for _, f := range b {
		if paths[f.Path] || f.Previous != "" && paths[f.Previous] {
			return true
		}
	}
	return false
}

// checkMerged runs the gates of a done task's pull request on its head merged into its base as it is now, after the
// pull requests touched merged into it. When they fail, its checks are stale and, with fixes, its agent goes on to
// bring it up to date, once for each head and base and BaseFixes times at most, after which the task waits for the user.
func (w *Watcher) checkMerged(ctx context.Context, r config.Repo, client github.Client, gr github.Repo, p store.Pull, touched []store.Pull, fixes bool) error {
	t, err := w.Store.Get(p.TaskID)
	if err != nil || t.State != store.Done || len(t.Gates) == 0 {
		return nil
	}
	var rep factory.Report
	if json.Unmarshal(t.Report, &rep) != nil || rep.Worktree.Dir == "" {
		return nil
	}
	name := gr.String()
	var secrets map[string]string
	if w.Secrets != nil {
		secrets = w.Secrets(r.Source)
	}
	res, err := w.Factory.CheckMerged(ctx, factory.MergeCheck{Source: r.Source, FetchURL: w.fetchURL(gr), Token: client.Token,
		Number: p.Pull.Number, Base: p.Pull.Base, Head: p.Pull.HeadSHA, Gates: t.Gates, Setup: r.Setup, Secrets: secrets})
	if err != nil {
		return err
	}
	if len(res.Conflicts) > 0 {
		// GitHub says so, and fixBase has the task bring it up to date.
		return nil
	}
	stale := StaleChecks(name, p.Pull.Number)
	if res.Passed() {
		if was, _, _ := w.Store.Flag(stale); was != "" {
			if err := w.Store.SetFlag(stale, ""); err != nil {
				return err
			}
		}
		w.say("%s#%d still passes its gates merged into %s as it is now (%s), after %s", name, p.Pull.Number, p.Pull.Base, short(res.Tip), numbers(touched))
		return nil
	}
	if err := w.Store.SetFlag(stale, p.Pull.HeadSHA); err != nil {
		return err
	}
	w.say("%s#%d's checks are stale: its gates fail on it merged into %s as it is now (%s), after %s", name, p.Pull.Number, p.Pull.Base, short(res.Tip), numbers(touched))
	if method, _, _ := w.Store.Flag(AutoMerge(name, p.Pull.Number)); method != "" {
		if mark := w.markedAt(name, p.Pull.Number); mark != "" {
			if err := w.unmark(name, p.Pull.Number); err != nil {
				return err
			}
			w.say("%s#%d no longer merges by itself: %s", name, p.Pull.Number, Missing{Code: MissChecks, Detail: "stale"})
		} else {
			w.say("%s#%d waits to be merged as asked: %s", name, p.Pull.Number, Missing{Code: MissChecks, Detail: "stale"})
		}
	}
	if !fixes {
		return nil
	}
	key := baseBrokeFlag(t.ID)
	last, _, _ := w.Store.Flag(key)
	n, pair, _ := baseFixed(last)
	at := p.Pull.HeadSHA + " " + res.Tip
	if pair == at {
		return nil
	}
	if n >= BaseFixes {
		why := fmt.Sprintf("its pull request #%d still fails its gates merged into %s after kamar had its agent bring it up to date %d times", p.Pull.Number, p.Pull.Base, n)
		if err := w.Store.Hold(t.ID, why); err != nil {
			return err
		}
		if err := w.Store.SetFlag(key, fmt.Sprintf("%d %s", n, at)); err != nil {
			return err
		}
		w.say("%s#%d fails its gates merged into %s again: task %s waits for you", name, p.Pull.Number, p.Pull.Base, t.ID)
		return nil
	}
	if err := w.Store.GoOnForKamar(t.ID, baseBrokeReply(p, touched, res)); err != nil {
		return err
	}
	if err := w.Store.SetFlag(key, fmt.Sprintf("%d %s %s", n+1, at, t.Finished.UTC().Format(time.RFC3339))); err != nil {
		return err
	}
	w.say("%s#%d fails its gates merged into %s: task %s goes on to bring it up to date (%d of %d)", name, p.Pull.Number, p.Pull.Base, t.ID, n+1, BaseFixes)
	return nil
}

// baseBrokeReply is what kamar tells a task's agent whose pull request fails its gates merged into its base.
func baseBrokeReply(p store.Pull, touched []store.Pull, res factory.MergeChecked) string {
	base := p.Pull.Base
	var b strings.Builder
	fmt.Fprintf(&b, "%s: #%d, %s, moved on to %s, and your pull request, on commit %s, fails its gates merged into it. GitHub sees no conflict, "+
		"but the checks it ran on the pull request ran before.\n", BaseBroke, p.Pull.Number, base, short(res.Tip), short(p.Pull.HeadSHA))
	fmt.Fprintf(&b, "\nWhat came into %s and touches the files of your pull request:\n", base)
	for _, m := range touched {
		fmt.Fprintf(&b, "- #%d %s\n", m.Pull.Number, m.Pull.Title)
	}
	b.WriteString("\nWhat failed on the merge:\n")
	failed := res.Gates
	if res.Setup != nil && !res.Setup.OK {
		failed = append([]gates.Outcome{*res.Setup}, failed...)
	}
	for _, o := range failed {
		if o.OK {
			continue
		}
		fmt.Fprintf(&b, "- %s (exit %d)\n", o.Gate.Name, o.ExitCode)
		if out := strings.TrimSpace(o.Output); out != "" {
			b.WriteString("  " + strings.ReplaceAll(clipEnd(out, 1500), "\n", "\n  ") + "\n")
		}
	}
	fmt.Fprintf(&b, "\nMerge %s into your branch (git fetch origin %s, then git merge origin/%s), fix what breaks keeping what both sides "+
		"meant, run your gates again, commit and stop; kamar pushes it. Do not rebase: the pull request's commits stay. "+
		"If you cannot fix it, say why and ask the user.\n", base, base, base)
	return b.String()
}

// numbers names pull requests by their numbers, as #9 and #10.
func numbers(ps []store.Pull) string {
	var ns []string
	for _, p := range ps {
		ns = append(ns, fmt.Sprintf("#%d", p.Pull.Number))
	}
	return strings.Join(ns, ", ")
}

// clipEnd keeps the last n bytes of s, where a gate says what failed.
func clipEnd(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}
