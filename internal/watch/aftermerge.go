package watch

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// AfterDays are the days after the merge of a task's pull request at which kamar counts what mended it since.
var AfterDays = []int{14, 30}

// mendedAtOnce is the most pull requests AfterMerge counts at once, for the first time not to hold what else kamar does.
const mendedAtOnce = 20

// AfterMerge counts, for each merged pull request of a task and each of AfterDays that passed since, the fixes that
// changed lines it wrote and its reverts, once each: what came in until then no longer changes. One whose base is gone,
// as that of a pull request on another's branch, is kept as unmeasured. It counts mendedAtOnce at most, and says
// whether it left more for the next time; one that fails holds nobody's place.
func (w *Watcher) AfterMerge(ctx context.Context) (more bool, err error) {
	kept, err := w.Store.AfterMerges()
	if err != nil {
		return false, err
	}
	var errs []error
	counted := 0
	for _, r := range w.Config.Get().Repos {
		gr, client, err := w.GitHub(ctx, r.Source)
		if err != nil {
			continue
		}
		name := gr.String()
		pulls, err := w.Store.Pulls(name, false, 10000)
		if err != nil {
			return false, err
		}
		var due []store.Pull
		for _, p := range pulls {
			if p.TaskID != "" && p.Pull.Merged != nil && p.Pull.MergeCommit != "" && w.passed(*p.Pull.Merged) > len(kept[p.TaskID]) {
				due = append(due, p)
			}
		}
		if len(due) == 0 {
			continue
		}
		var clone repo.Clone
		dir := repo.CloneDir(w.Factory.Data, r.Source)
		repo.Locked(dir, func() { clone, err = repo.Sync(ctx, r.Source, dir, client.Token) })
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
			continue
		}
		for _, p := range due {
			if counted == mendedAtOnce {
				more = true
				break
			}
			after, err := w.mended(ctx, clone, p)
			if errors.Is(err, repo.ErrNotInBranch) {
				after, err = unmeasured(p, kept[p.TaskID]), nil
			}
			if err == nil {
				err = w.Store.SetAfterMerge(p.TaskID, after)
			}
			if ctx.Err() != nil {
				return true, ctx.Err()
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("%s#%d: %w", name, p.Pull.Number, err))
				continue
			}
			counted++
		}
	}
	if err := errors.Join(errs...); err != nil {
		return more, fmt.Errorf("counting what mended the merged pull requests: %w", err)
	}
	return more, nil
}

// passed is how many of AfterDays have passed since a merge.
func (w *Watcher) passed(merged time.Time) int {
	n := 0
	for _, d := range AfterDays {
		if !w.clock().Before(merged.AddDate(0, 0, d)) {
			n++
		}
	}
	return n
}

// mended is what mended a merged pull request, for each of AfterDays that passed.
func (w *Watcher) mended(ctx context.Context, clone repo.Clone, p store.Pull) ([]store.AfterMerge, error) {
	days := AfterDays[:w.passed(*p.Pull.Merged)]
	later, err := clone.After(ctx, p.Pull.MergeCommit, p.Pull.Base, p.Pull.Merged.AddDate(0, 0, days[len(days)-1]))
	if err != nil {
		return nil, err
	}
	undone := ""
	if u, ok := UndoneBy(w.Store, p.Repo, p.Pull.Number); ok {
		undone = u.Pull.MergeCommit
	}
	var out []store.AfterMerge
	for _, d := range days {
		a := store.AfterMerge{Pull: fmt.Sprintf("%s#%d", p.Repo, p.Pull.Number), Days: d}
		for _, l := range later {
			if l.At.After(p.Pull.Merged.AddDate(0, 0, d)) {
				continue
			}
			title := titleOf(l)
			c := store.LaterCommit{SHA: l.SHA, Subject: title, At: l.At}
			switch {
			case l.SHA == undone, reverts(l, title, p.Pull), l.Touches && revertTitle.MatchString(title):
				a.Reverts = append(a.Reverts, c)
			case l.Touches && fixTitle.MatchString(title):
				a.Fixes = append(a.Fixes, c)
			}
		}
		out = append(out, a)
	}
	return out, nil
}

// unmeasured is what was counted of a merged pull request so far, with the rest of AfterDays as not to be known.
func unmeasured(p store.Pull, counted []store.AfterMerge) []store.AfterMerge {
	out := slices.Clone(counted)
	for _, d := range AfterDays[len(counted):] {
		out = append(out, store.AfterMerge{Pull: fmt.Sprintf("%s#%d", p.Repo, p.Pull.Number), Days: d, Unmeasured: true})
	}
	return out
}

var (
	fixTitle = regexp.MustCompile(`(?i)^(?:(?:bug|hot)?fix(?:es|ed)?|arregla|corrige)\b`)
	// revertTitle is a revert that does not name what it reverts, as the conventional commits write it.
	revertTitle = regexp.MustCompile(`(?i)^revert(?:\([^)]*\))?!?:`)
	mergeTitle  = regexp.MustCompile(`^Merge pull request #\d+ from `)
)

// titleOf is what a commit says it does: its subject or, for GitHub's merge of a pull request, that one's title,
// without what kamar puts before the title of one that needs a person.
func titleOf(l repo.Later) string {
	title := l.Subject
	if first, _, _ := strings.Cut(l.Body, "\n"); first != "" && mergeTitle.MatchString(l.Subject) {
		title = first
	}
	return strings.TrimPrefix(title, factory.NeedsHuman)
}

// reverts says whether a commit names a merged pull request, or the commit that merged it, as what it reverts.
func reverts(l repo.Later, title string, p github.Pull) bool {
	if strings.Contains(l.Body, "This reverts commit "+p.MergeCommit) ||
		regexp.MustCompile(fmt.Sprintf(`(?i)\breverts (?:[\w.-]+/[\w.-]+)?#%d\b`, p.Number)).MatchString(l.Body) {
		return true
	}
	return strings.HasPrefix(title, `Revert "`+p.Title+`"`) || strings.HasPrefix(title, fmt.Sprintf(`Revert "%s (#%d)"`, p.Title, p.Number))
}
