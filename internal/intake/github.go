package intake

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
)

// GitHub takes the open issues that carry the label of the configured repositories whose issues come from GitHub. It
// writes nothing on them: the pull request of an issue's task links it, and merging that closes it.
type GitHub struct {
	Access func(ctx context.Context, source string) (github.Repo, github.Client, error)
	Store  *store.Store
	Config *config.Live
	Say    func(string)

	// failed is why each repository could not be read the last time, so that kamar says it once.
	failed map[string]string
}

// pollFor is the most a look at GitHub's issues takes: the queue waits for it.
const pollFor = 20 * time.Second

// Repos are the configured repositories on GitHub whose issues come from there, each by its owner/name.
func (g *GitHub) Repos(ctx context.Context) ([]config.Repo, []github.Repo) {
	var repos []config.Repo
	var names []github.Repo
	seen := map[string]bool{}
	for _, r := range g.Config.Get().Repos {
		if r.IssuesFrom() != config.IssuesGitHub {
			continue
		}
		gr, err := github.Upstream(ctx, r.Source)
		if name := strings.ToLower(gr.String()); err == nil && !seen[name] {
			seen[name] = true
			repos, names = append(repos, r), append(names, gr)
		}
	}
	return repos, names
}

// Poll leaves in the backlog a task with a pull request for each labeled issue that has none yet, and returns how many
// it took. An issue whose task ended is not taken again. A repository it cannot read does not keep it from the others.
func (g *GitHub) Poll(ctx context.Context) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, pollFor)
	defer cancel()
	cfg := g.Config.Get()
	repos, names := g.Repos(ctx)
	issues, errs := make([][]github.Issue, len(repos)), make([]error, len(repos))
	var wg sync.WaitGroup
	for k, r := range repos {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, c, err := g.Access(ctx, r.Source)
			if err == nil {
				issues[k], err = c.Labeled(ctx, names[k], cfg.GitHub.Label)
			}
			errs[k] = err
		}()
	}
	wg.Wait()
	taken := 0
	var failed []error
	for k, r := range repos {
		g.heard(names[k], errs[k])
		for _, i := range issues[k] {
			ref := fmt.Sprintf("%s#%d", names[k], i.Number)
			if _, had, err := g.Store.ForIssue(ref); err != nil || had {
				failed = append(failed, err)
				continue
			}
			t, err := g.take(ref, i, r, cfg)
			if err != nil {
				failed = append(failed, err)
				continue
			}
			taken++
			g.say("took %s as task %s: %s", ref, t.ID, i.Title)
		}
	}
	return taken, errors.Join(failed...)
}

// take leaves the task of an issue in the backlog, for the user to start it. A planner reads the issue as it was when it
// was labeled: on a public repository anyone may write on it later.
func (g *GitHub) take(ref string, i github.Issue, r config.Repo, cfg config.Config) (store.Task, error) {
	text, read := GitHubText(i), ""
	if cfg.GitHub.Plans() {
		read = text
	}
	return g.Store.Add(store.Task{Issue: ref, Source: r.Source, Base: r.Base, Text: text, Gates: gates.Parse(r.Gates), WantsPR: true,
		Machine: g.Store.HomeOf(cfg.Machine, r.Source), Placed: true, State: store.Backlog, Plan: cfg.GitHub.Plans(), IssueRead: read, Start: store.Manual})
}

// GitHubText is the task an issue of GitHub makes: its title and its text, without the line that links it, as TaskText.
func GitHubText(i github.Issue) string {
	text := strings.TrimSpace(i.Title)
	if b := strings.TrimSpace(i.Body); b != "" {
		text += "\n\n" + b
	}
	return text
}

// heard says why a repository's issues could not be read, once until it changes.
func (g *GitHub) heard(r github.Repo, err error) {
	if g.failed == nil {
		g.failed = map[string]string{}
	}
	why := ""
	if err != nil {
		why = err.Error()
	}
	if why != "" && why != g.failed[r.String()] {
		g.say("reading the issues of %s: %s", r, why)
	}
	g.failed[r.String()] = why
}

func (g *GitHub) say(format string, args ...any) {
	if g.Say != nil {
		g.Say(fmt.Sprintf(format, args...))
	}
}
