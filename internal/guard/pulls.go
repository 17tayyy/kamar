package guard

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// stale tells, once, of each open pull request of someone else's that no task of kamar's made and that sat its days
// without activity, with kamar's brief of it. Drafts are not waiting for anyone. A pull request that moves and sits
// again is told again.
func (r *Runner) stale(ctx context.Context, g store.Guard, now time.Time) error {
	idle := time.Duration(max(g.Days, 1)) * Day
	for _, rp := range r.repos(g) {
		name := r.name(ctx, rp.Source)
		pulls, err := r.Store.Pulls(name, true, 500)
		if err != nil {
			return err
		}
		me := r.login(ctx, rp.Source)
		for _, p := range pulls {
			pl := p.Pull
			if !pl.Open() || pl.Draft || p.TaskID != "" || (me != "" && strings.EqualFold(pl.Author, me)) || now.Sub(pl.Updated) < idle {
				continue
			}
			run := store.GuardRun{Repo: name, Key: fmt.Sprintf("stale:%s#%d@%s", name, pl.Number, pl.Updated.UTC().Format(time.RFC3339)),
				Outcome: store.GuardTold, Subject: fmt.Sprintf("#%d %s", pl.Number, pl.Title), Who: pl.Author, URL: pl.URL}
			var b factory.Brief
			if json.Unmarshal(p.Brief, &b) == nil && b.Good() {
				run.Detail = clip(b.Summary, 400)
			}
			if _, _, err := r.fire(g, run, nil, now); err != nil {
				return err
			}
		}
	}
	return nil
}

// login is the GitHub account kamar reaches a repository with, whose pull requests are the user's own; "" when GitHub
// does not say.
func (r *Runner) login(ctx context.Context, source string) string {
	if r.GitHub == nil {
		return ""
	}
	_, client, err := r.GitHub(ctx, source)
	if err != nil || client.Token == "" {
		return ""
	}
	r.mu.Lock()
	if r.logins == nil {
		r.logins = map[string]string{}
	}
	me, ok := r.logins[client.Token]
	r.mu.Unlock()
	if ok {
		return me
	}
	me, _ = client.User(ctx)
	r.mu.Lock()
	r.logins[client.Token] = me
	r.mu.Unlock()
	return me
}

func repoName(source string) string { return repo.Name(source) }
