package watch

import (
	"context"
	"os"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// passed are the conclusions of a run that did not fail.
var passed = map[string]bool{"success": true, "skipped": true, "neutral": true}

// CIOf says how the runs of GitHub Actions on pushes to branch went, from the newest first: failing when the latest
// completed run of any workflow failed, since the first of its failures in a row; passing when every workflow's
// latest completed run passed; running when none completed yet. A cancelled run that a newer one follows does not count.
// It is false when there are no runs.
func CIOf(runs []github.Run, branch string) (store.BranchCI, bool) {
	byWorkflow := map[string][]github.Run{}
	var order []string
	for _, r := range github.Counted(runs, branch) {
		if _, ok := byWorkflow[r.Workflow]; !ok {
			order = append(order, r.Workflow)
		}
		byWorkflow[r.Workflow] = append(byWorkflow[r.Workflow], r)
	}
	if len(order) == 0 {
		return store.BranchCI{}, false
	}
	var out *store.BranchCI
	for _, name := range order {
		var got *store.BranchCI
		for _, r := range byWorkflow[name] {
			if r.Status != "completed" {
				continue
			}
			if passed[r.Conclusion] {
				if got == nil {
					got = &store.BranchCI{Branch: branch, State: "passing", Workflow: name, URL: r.URL, Since: r.Created}
				}
				break
			}
			if got == nil {
				got = &store.BranchCI{Branch: branch, State: "failing", Workflow: name, URL: r.URL}
			}
			got.Since = r.Created
		}
		switch {
		case got == nil:
		case out == nil, got.State == "failing" && out.State == "passing":
			out = got
		case got.State == out.State && (got.State == "failing") == got.Since.Before(out.Since):
			out = got
		}
	}
	if out == nil {
		r := byWorkflow[order[0]][0]
		return store.BranchCI{Branch: branch, State: "running", Workflow: r.Workflow, URL: r.URL, Since: r.Created}, true
	}
	return *out, true
}

// LastGreen is the newest commit pushed to branch whose runs of GitHub Actions all ended and passed, from runs the
// newest first, and when the last of them ended; empty when none did.
func LastGreen(runs []github.Run, branch string) (string, time.Time) {
	bySHA := map[string][]github.Run{}
	var order []string
	for _, r := range runs {
		if r.Branch != branch || r.Event != "push" || r.SHA == "" {
			continue
		}
		if _, ok := bySHA[r.SHA]; !ok {
			order = append(order, r.SHA)
		}
		bySHA[r.SHA] = append(bySHA[r.SHA], r)
	}
	for _, sha := range order {
		var ended time.Time
		green := true
		for _, r := range bySHA[sha] {
			if r.Status != "completed" || !passed[r.Conclusion] {
				green = false
				break
			}
			at := r.Updated
			if at.IsZero() {
				at = r.Created
			}
			if at.After(ended) {
				ended = at
			}
		}
		if green {
			return sha, ended
		}
	}
	return "", time.Time{}
}

// ci keeps how GitHub Actions goes on the main branch of a repository released with tags or with each merge. GitHub may not let kamar
// read the runs: then it keeps nothing, as it does when there are none.
func (w *Watcher) ci(ctx context.Context, r config.Repo, gr github.Repo, client github.Client) error {
	branch := r.Base
	if branch == "" {
		dir := repo.CloneDir(w.Factory.Data, r.Source)
		if _, err := os.Stat(dir); err != nil {
			return nil
		}
		branch = repo.DefaultBranchOf(ctx, dir)
	}
	runs, err := client.Runs(ctx, gr, branch)
	if err != nil {
		return nil
	}
	ci, ok := CIOf(runs, branch)
	if !ok {
		return w.Store.SetBranchCI(gr.String(), nil)
	}
	ci.Read = w.clock()
	ci.Green, ci.GreenAt = LastGreen(runs, branch)
	return w.Store.SetBranchCI(gr.String(), &ci)
}
