package intake

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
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
		gr, ok := github.IssuesOf(ctx, r)
		if name := strings.ToLower(gr.String()); ok && !seen[name] {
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
	clients := make([]github.Client, len(repos))
	var wg sync.WaitGroup
	for k, r := range repos {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, c, err := g.Access(ctx, r.Source)
			if clients[k] = c; err == nil {
				issues[k], err = c.Labeled(ctx, names[k], cfg.GitHub.Label)
			}
			errs[k] = err
		}()
	}
	wg.Wait()
	taken := 0
	for k, r := range repos {
		for _, i := range issues[k] {
			ref := fmt.Sprintf("%s#%d", names[k], i.Number)
			_, had, err := g.Store.ForIssue(ref)
			if err != nil {
				return taken, err
			}
			if had {
				continue
			}
			text := GitHubText(i)
			if cfg.GitHub.Plans() {
				// An issue whose comments cannot be read now is taken the next time.
				if text, err = g.withComments(ctx, clients[k], names[k], i); err != nil {
					errs[k] = err
					continue
				}
			}
			t, err := g.take(ref, text, r, cfg)
			if err != nil {
				return taken, err
			}
			taken++
			g.say("took %s as task %s: %s", ref, t.ID, i.Title)
		}
		g.heard(names[k], errs[k])
	}
	return taken, nil
}

// take leaves the task of an issue in the backlog, where it waits for the user to start it, unless autostart.github says
// it starts on its own.
func (g *GitHub) take(ref, text string, r config.Repo, cfg config.Config) (store.Task, error) {
	mode, read := store.Manual, ""
	if cfg.Autostart.GitHub {
		mode = store.Auto
	}
	if cfg.GitHub.Plans() {
		read = text
	}
	return g.Store.Add(store.Task{Issue: ref, Source: r.Source, Base: r.Base, Text: text, Gates: gates.Parse(r.Gates), WantsPR: true,
		Machine: g.Store.HomeOf(cfg.Machine, r.Source), Placed: true, State: store.Backlog, Plan: cfg.GitHub.Plans(), IssueRead: read, Start: mode})
}

// withComments is an issue for its planner to read: GitHubText, with the issue's comments after it.
func (g *GitHub) withComments(ctx context.Context, c github.Client, r github.Repo, i github.Issue) (string, error) {
	text := GitHubText(i)
	if i.Comments == 0 {
		return text, nil
	}
	cs, err := c.IssueComments(ctx, r, i.Number, commentsRead)
	if err != nil {
		return text, err
	}
	said := make([]comment, len(cs))
	for k, c := range cs {
		said[k] = comment(c)
	}
	return discussed(text, said), nil
}

// IssueText is what the planner of a task taken from GitHub that has yet to make it reads when it starts, as
// Linear.IssueText: its issue as GitHub has it now, with its latest comments. On a public repository, where anyone may
// write on it after it got the label, it is the issue as kamar took it.
func (g *GitHub) IssueText(ctx context.Context, t store.Task) string {
	name, num, ok := strings.Cut(t.Issue, "#")
	n, err := strconv.Atoi(num)
	if !t.Plan || t.IssueRead == "" || !ok || err != nil {
		return t.Text
	}
	last, made := lastRead(t)
	if made {
		return t.Text
	}
	r, c, err := g.Access(ctx, t.Source)
	if err == nil && !strings.EqualFold(r.String(), name) {
		err = fmt.Errorf("the repository is now %s", r)
	}
	if err != nil {
		g.say("%s: reading it again for its planner: %v", t.Issue, err)
		return last
	}
	repos := g.Config.Get().Repos
	marked := slices.ContainsFunc(repos, func(rp config.Repo) bool { return rp.Source == t.Source && rp.Public })
	if factory.WritesPublic(marked, func() (bool, error) { return c.Public(ctx, r) }) {
		return withEdit(t, "The issue on GitHub, as kamar took it, reads", t.IssueRead)
	}
	i, err := c.Issue(ctx, r, n)
	var now string
	if err == nil {
		now, err = g.withComments(ctx, c, r, i)
	}
	if err != nil {
		g.say("%s: reading it again for its planner: %v", t.Issue, err)
		return last
	}
	return withEdit(t, "The issue on GitHub now reads", now)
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
