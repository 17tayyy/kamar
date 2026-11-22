package watch

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// After a task's pull request is open, kamar follows it: when its CI fails, the task's agent goes on with what
// failed, twice at most; and a pull request the user asked to merge when ready is marked ready once its checks pass
// and merged as soon as GitHub lets it.

// CIFixes is how many times a task's agent goes on with its pull request's failing CI before kamar leaves it to the
// user.
const CIFixes = 2

// AutoMerge is the flag that says a pull request is to be merged when ready, by how: merge, squash or rebase.
func AutoMerge(name string, number int) string { return fmt.Sprintf("automerge:%s#%d", name, number) }

// Follow looks at the open pull requests of kamar's tasks and the ones to merge when ready.
func (w *Watcher) Follow(ctx context.Context) error {
	var errs []string
	fixes := w.Config.Get().FixesCI()
	for _, r := range w.Config.Get().Repos {
		gr, client, err := w.GitHub(ctx, r.Source)
		if err != nil {
			continue
		}
		name := gr.String()
		pulls, err := w.Store.Pulls(name, true, 200)
		if err != nil {
			return err
		}
		for _, p := range pulls {
			method, _, _ := w.Store.Flag(AutoMerge(name, p.Pull.Number))
			auto := w.automerging(r, name, p)
			if (p.TaskID == "" || !(fixes || auto)) && method == "" {
				continue
			}
			checks, err := client.Checks(ctx, gr, p.Pull.HeadSHA)
			if err != nil {
				// Without the Checks permission GitHub says 403 each time: say it once, not every few minutes.
				if !strings.Contains(err.Error(), ": 403 ") || !w.toldForbidden(name) {
					errs = append(errs, fmt.Sprintf("%s#%d: %v", name, p.Pull.Number, err))
				}
				if auto {
					if _, err := w.automerge(r, name, p, method, nil, false); err != nil {
						errs = append(errs, fmt.Sprintf("%s#%d: %v", name, p.Pull.Number, err))
					}
				}
				continue
			}
			if auto {
				if method, err = w.automerge(r, name, p, method, checks, true); err != nil {
					errs = append(errs, fmt.Sprintf("%s#%d: %v", name, p.Pull.Number, err))
					continue
				}
			}
			pending, failed := false, []github.Check{}
			for _, c := range checks {
				switch {
				case c.Status != "completed":
					pending = true
				case c.Failed():
					failed = append(failed, c)
				}
			}
			switch {
			case pending:
			case len(failed) > 0:
				if fixes && p.TaskID != "" {
					if err := w.fixCI(ctx, client, gr, p, failed); err != nil {
						errs = append(errs, fmt.Sprintf("%s#%d: %v", name, p.Pull.Number, err))
					}
				}
			case method != "":
				if err := w.mergeWhenReady(ctx, client, gr, p, method); err != nil {
					errs = append(errs, fmt.Sprintf("%s#%d: %v", name, p.Pull.Number, err))
				}
			}
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("following pull requests: %s", strings.Join(errs, "; "))
	}
	return nil
}

// fixCI has a done task's agent go on with what failed in its pull request's CI, once for each head and CIFixes times
// at most.
func (w *Watcher) fixCI(ctx context.Context, client github.Client, gr github.Repo, p store.Pull, failed []github.Check) error {
	t, err := w.Store.Get(p.TaskID)
	if err != nil || t.State != store.Done {
		return nil
	}
	var rep factory.Report
	if json.Unmarshal(t.Report, &rep) != nil || rep.Worktree.Dir == "" {
		return nil
	}
	key := "cifix:" + t.ID
	last, _, _ := w.Store.Flag(key)
	tries, sha, _ := strings.Cut(last, " ")
	n, _ := strconv.Atoi(tries)
	if sha == p.Pull.HeadSHA || n >= CIFixes {
		return nil
	}
	// A rerun gives its checks new ids: the same failed checks on the same head were classified already.
	ids := []string{p.Pull.HeadSHA}
	for _, c := range failed {
		ids = append(ids, strconv.FormatInt(c.ID, 10))
	}
	told := "cinotrun:" + t.ID
	seen := strings.Join(ids, " ")
	if was, _, _ := w.Store.Flag(told); was == seen {
		return nil
	}
	notes := map[int64][]github.Annotation{}
	var real []github.Check
	why := ""
	for _, c := range failed {
		if c.ID != 0 {
			if ns, err := client.Annotations(ctx, gr, c.ID); err == nil {
				notes[c.ID] = ns
			}
		}
		if r := notStarted(c, notes[c.ID]); r != "" {
			why = cmp.Or(why, r)
			continue
		}
		real = append(real, c)
	}
	if len(real) == 0 {
		was, _, _ := w.Store.Flag(told)
		if err := w.Store.SetFlag(told, seen); err != nil {
			return err
		}
		if sha, _, _ := strings.Cut(was, " "); sha == p.Pull.HeadSHA {
			return nil
		}
		w.say("%s's CI could not run on #%d (commit %s), so task %s does not go on: %s", repo.Name(t.Source), p.Pull.Number, short(p.Pull.HeadSHA), t.ID, why)
		return nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Kamar: the CI of your pull request #%d failed on commit %s. Fix what fails, commit and stop; kamar pushes it.\n", p.Pull.Number, short(p.Pull.HeadSHA))
	for i, c := range real {
		if i == 5 {
			break
		}
		fmt.Fprintf(&b, "\n- %s (%s) %s\n", c.Name, c.Conclusion, c.URL)
		if c.Summary != "" {
			b.WriteString("  " + strings.ReplaceAll(clip(c.Summary, 1500), "\n", "\n  ") + "\n")
		}
		for j, a := range notes[c.ID] {
			if j == 20 {
				break
			}
			fmt.Fprintf(&b, "  %s:%d [%s] %s\n", a.Path, a.Line, a.Level, clip(strings.TrimSpace(a.Message), 400))
		}
	}
	if err := w.Store.GoOnForKamar(t.ID, b.String()); err != nil {
		return err
	}
	if err := w.Store.SetFlag(key, fmt.Sprintf("%d %s", n+1, p.Pull.HeadSHA)); err != nil {
		return err
	}
	w.say("%s's CI failed: task %s goes on to fix it (%d of %d)", repo.Name(t.Source), t.ID, n+1, CIFixes)
	return nil
}

// notStarted is the line where GitHub said it did not start a check's job for the account's billing (failed payments,
// a spending limit or no Actions minutes left), or "" when the check ran: then its failure is the code's. Only GitHub's
// own sentences count, not loose words a job that ran could print.
func notStarted(c github.Check, notes []github.Annotation) string {
	texts := []string{c.Summary}
	for _, a := range notes {
		texts = append(texts, a.Message)
	}
	for _, text := range texts {
		for _, line := range strings.Split(text, "\n") {
			l := strings.ToLower(line)
			if strings.Contains(l, "job was not started") ||
				strings.Contains(l, "used all of your included") && strings.Contains(l, "minutes") {
				return strings.TrimSpace(line)
			}
		}
	}
	return ""
}

// mergeWhenReady marks a draft ready once its checks pass, and merges it when GitHub says nothing blocks it.
func (w *Watcher) mergeWhenReady(ctx context.Context, client github.Client, gr github.Repo, p store.Pull, method string) error {
	if p.Pull.Draft {
		return client.Ready(ctx, gr, p.Pull.Number)
	}
	st, err := client.PullState(ctx, gr, p.Pull.Number)
	if err != nil {
		return err
	}
	if st.Merged || st.State != "open" {
		return w.Store.SetFlag(AutoMerge(gr.String(), p.Pull.Number), "")
	}
	if st.Draft {
		return client.Ready(ctx, gr, p.Pull.Number)
	}
	switch st.MergeableState {
	case "clean", "unstable", "has_hooks":
	default:
		// Blocked by a review, behind its base or with conflicts: kamar waits, and the pull request's page says why.
		return nil
	}
	if at := w.markedAt(gr.String(), p.Pull.Number); at != "" && at != st.HeadSHA {
		// Kamar merges on its own only the commit it judged.
		return nil
	}
	if err := client.Merge(ctx, gr, p.Pull.Number, method, st.HeadSHA); err != nil {
		return err
	}
	if err := w.merged(gr.String(), p); err != nil {
		return err
	}
	return w.Store.SetFlag(AutoMerge(gr.String(), p.Pull.Number), "")
}

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// toldForbidden says whether kamar already said GitHub keeps it from reading a repository's checks, and from now on
// it has.
func (w *Watcher) toldForbidden(name string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.forbidden == nil {
		w.forbidden = map[string]bool{}
	}
	told := w.forbidden[name]
	w.forbidden[name] = true
	return told
}
