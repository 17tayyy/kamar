package api

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/linear"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/strange"
)

// Branches are the branches of kamar's repositories, read with git from the checkout a source names or from kamar's
// own clone of it.
type Branches struct {
	Config *config.Live
	Data   string
}

func (b *Branches) dir(r config.Repo) string {
	if _, err := os.Stat(filepath.Join(r.Source, ".git")); err == nil {
		return r.Source
	}
	if dir := repo.CloneDir(b.Data, r.Source); dirExists(dir) {
		return dir
	}
	return ""
}

func dirExists(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

func (b *Branches) List(ctx context.Context, q string) ([]Candidate, error) {
	var out []Candidate
	for _, r := range b.Config.Get().Repos {
		dir := b.dir(r)
		if dir == "" {
			continue
		}
		name := repo.Name(r.Source)
		branches, err := repo.Branches(ctx, dir, 60)
		if err != nil {
			return nil, err
		}
		for _, br := range branches {
			if matches(q, name, br.Name, br.Subject) {
				at := br.When
				out = append(out, Candidate{Kind: "branch", Ref: name + ":" + br.Name, Title: br.Name, Sub: name + " · " + br.Subject, At: &at})
			}
		}
	}
	slices.SortFunc(out, func(a, b Candidate) int { return b.At.Compare(*a.At) })
	return out, nil
}

func (b *Branches) Read(ctx context.Context, ref string) (strange.Attached, error) {
	name, branch, ok := strings.Cut(ref, ":")
	if !ok {
		return strange.Attached{}, errors.New("a branch is repo:branch")
	}
	repos := b.Config.Get().Repos
	i := slices.IndexFunc(repos, func(r config.Repo) bool { return repo.Name(r.Source) == name })
	if i < 0 || b.dir(repos[i]) == "" {
		return strange.Attached{}, fmt.Errorf("kamar cannot read the branches of %s", name)
	}
	r, dir := repos[i], b.dir(repos[i])
	base := r.Base
	if base == "" {
		base = repo.DefaultBranchOf(ctx, dir)
	}
	commits, stat, err := repo.BranchSummary(ctx, dir, base, branch, 20)
	if err != nil {
		return strange.Attached{}, err
	}
	var t strings.Builder
	fmt.Fprintf(&t, "Branch %s of %s (%s), compared with %s.\n", branch, name, r.Source, base)
	if len(commits) == 0 {
		t.WriteString("It has no commits beyond the base.\n")
	} else {
		fmt.Fprintf(&t, "Its commits beyond the base, newest first:\n- %s\n", strings.Join(commits, "\n- "))
	}
	if stat != "" {
		fmt.Fprintf(&t, "Changes: %s\n", stat)
	}
	return strange.Attached{Title: branch, Text: t.String()}, nil
}

// GitHubIssues are the open issues of kamar's repositories on GitHub, read with kamar's token and kept for a minute,
// so that typing in the picker does not ask GitHub every time. Keyed says whether kamar has the token.
type GitHubIssues struct {
	Config *config.Live
	Access func(ctx context.Context, source string) (github.Repo, github.Client, error)
	Keyed  func() bool

	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	at     time.Time
	issues []github.Issue
	err    error
}

func (g *GitHubIssues) issues(ctx context.Context, r config.Repo) (github.Repo, github.Client, []github.Issue, error) {
	gr, c, err := g.Access(ctx, r.Source)
	if err != nil {
		return gr, c, nil, err
	}
	g.mu.Lock()
	hit, ok := g.cache[r.Source]
	g.mu.Unlock()
	if ok && time.Since(hit.at) < time.Minute {
		return gr, c, hit.issues, hit.err
	}
	issues, err := c.Issues(ctx, gr, 60)
	if ctx.Err() == nil {
		g.mu.Lock()
		if g.cache == nil {
			g.cache = map[string]cached{}
		}
		g.cache[r.Source] = cached{at: time.Now(), issues: issues, err: err}
		g.mu.Unlock()
	}
	return gr, c, issues, err
}

// Ready is whether there are issues to list: kamar has repositories and the token to read their issues.
func (g *GitHubIssues) Ready() bool {
	return len(g.Config.Get().Repos) > 0 && (g.Keyed == nil || g.Keyed())
}

func (g *GitHubIssues) List(ctx context.Context, q string) ([]Candidate, error) {
	type read struct {
		gr     github.Repo
		issues []github.Issue
		err    error
	}
	repos := slices.DeleteFunc(g.Config.Get().Repos, func(r config.Repo) bool { return r.Issues == config.IssuesLinear })
	got := make([]read, len(repos))
	var wg sync.WaitGroup
	for i, r := range repos {
		wg.Add(1)
		go func() {
			defer wg.Done()
			gr, _, issues, err := g.issues(ctx, r)
			got[i] = read{gr, issues, err}
		}()
	}
	wg.Wait()
	var out []Candidate
	var firstErr error
	for _, rd := range got {
		gr, issues, err := rd.gr, rd.issues, rd.err
		if err != nil {
			firstErr = cmp(firstErr, err)
			continue
		}
		for _, i := range issues {
			ref := fmt.Sprintf("%s#%d", gr, i.Number)
			if matches(q, ref, i.Title, i.Author, strings.Join(i.Labels, " ")) {
				at := i.Updated
				sub := ref + " · " + i.Author
				if len(i.Labels) > 0 {
					sub += " · " + strings.Join(i.Labels, ", ")
				}
				out = append(out, Candidate{Kind: "issue", Ref: ref, Title: i.Title, Sub: sub, State: i.State, URL: i.URL, At: &at})
			}
		}
	}
	if len(out) == 0 && firstErr != nil {
		return nil, firstErr
	}
	slices.SortFunc(out, func(a, b Candidate) int { return b.At.Compare(*a.At) })
	return out, nil
}

func cmp(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

func (g *GitHubIssues) Read(ctx context.Context, ref string) (strange.Attached, error) {
	name, num, _ := strings.Cut(ref, "#")
	n, err := strconv.Atoi(num)
	if err != nil {
		return strange.Attached{}, errors.New("an issue is owner/name#number")
	}
	for _, r := range g.Config.Get().Repos {
		gr, c, err := g.Access(ctx, r.Source)
		if err != nil || !strings.EqualFold(gr.String(), name) {
			continue
		}
		i, err := c.Issue(ctx, gr, n)
		if err != nil {
			return strange.Attached{}, err
		}
		labels := ""
		if len(i.Labels) > 0 {
			labels = ", labels: " + strings.Join(i.Labels, ", ")
		}
		head := fmt.Sprintf("GitHub issue %s (%s, by %s%s, %d comments): %s\n%s", ref, i.State, i.Author, labels, i.Comments, i.Title, i.URL)
		var said []comment
		if i.Comments > 0 {
			cs, err := c.IssueComments(ctx, gr, n, 30)
			if err != nil {
				said = append(said, comment{Body: "(kamar could not read the comments: " + err.Error() + ")"})
			}
			for _, x := range cs {
				said = append(said, comment{Author: x.Author, Body: x.Body, At: x.At})
			}
		}
		return strange.Attached{Title: i.Title, Text: discussion(head, i.Body, said)}, nil
	}
	return strange.Attached{}, fmt.Errorf("%s is not one of kamar's repositories", name)
}

// LinearIssues are the open issues of the Linear teams of kamar's repositories, or the ones assigned to the user when
// none, and nothing when the issues of every repository come from GitHub, read with the key Key gives.
type LinearIssues struct {
	Config *config.Live
	Key    func() (string, error)
	// URL is Linear's API, unless a test sets another.
	URL string
}

// Ready is whether kamar has a Linear key to read issues with.
func (l LinearIssues) Ready() bool {
	_, err := l.Key()
	return err == nil
}

func (l LinearIssues) client() (linear.Client, error) {
	key, err := l.Key()
	return linear.Client{Key: key, URL: l.URL}, err
}

func (l LinearIssues) List(ctx context.Context, q string) ([]Candidate, error) {
	repos := l.Config.Get().Repos
	if !config.AnyFromLinear(repos) {
		return nil, nil
	}
	c, err := l.client()
	if err != nil {
		return nil, err
	}
	var teams []string
	for _, r := range repos {
		if t := r.LinearTeam(); t != "" && !slices.Contains(teams, t) {
			teams = append(teams, t)
		}
	}
	issues, err := c.Open(ctx, teams, q, 50)
	if err != nil {
		return nil, err
	}
	out := make([]Candidate, 0, len(issues))
	for _, i := range issues {
		sub := i.Identifier + " · " + i.State
		if i.Project != "" {
			sub += " · " + i.Project
		}
		out = append(out, Candidate{Kind: "linear", Ref: i.Identifier, Title: i.Title, Sub: sub, State: i.State, URL: i.URL})
	}
	return out, nil
}

func (l LinearIssues) Read(ctx context.Context, ref string) (strange.Attached, error) {
	c, err := l.client()
	if err != nil {
		return strange.Attached{}, err
	}
	i, err := c.Issue(ctx, ref)
	if err != nil {
		return strange.Attached{}, err
	}
	head := fmt.Sprintf("Linear issue %s (%s, team %s", i.Identifier, i.State, i.Team)
	if i.Project != "" {
		head += ", project " + i.Project
	}
	head += fmt.Sprintf("): %s\n%s", i.Title, i.URL)
	var said []comment
	cs, err := c.Comments(ctx, ref, 30)
	if err != nil {
		said = append(said, comment{Body: "(kamar could not read the comments: " + err.Error() + ")"})
	}
	for _, x := range cs {
		said = append(said, comment{Author: x.Author, Body: x.Body, At: x.At})
	}
	return strange.Attached{Title: i.Title, Text: discussion(head, i.Description, said)}, nil
}

type comment struct {
	Author string
	Body   string
	At     time.Time
}

// discussion is an issue as Strange reads it: what it says, then its comments, oldest first. When they are long, the
// description is cut and the oldest comments are left out, since the latest say where the issue stands.
func discussion(head, description string, comments []comment) string {
	const room, roomForDescription = 7500, 3500
	text := head + "\n\n" + clip(strings.TrimSpace(description), roomForDescription)
	var kept []string
	used := len(text)
	for i := len(comments) - 1; i >= 0; i-- {
		c := comments[i]
		line := "- " + strings.ReplaceAll(clip(strings.TrimSpace(c.Body), 1200), "\n", "\n  ")
		if c.Author != "" {
			line = fmt.Sprintf("- %s, %s: %s", c.Author, c.At.Format("2006-01-02"), strings.TrimPrefix(line, "- "))
		}
		if used+len(line) > room {
			kept = append(kept, fmt.Sprintf("- (%d older comments left out)", i+1))
			break
		}
		kept, used = append(kept, line), used+len(line)+1
	}
	if len(kept) == 0 {
		return text
	}
	slices.Reverse(kept)
	return text + "\n\nComments, oldest first:\n" + strings.Join(kept, "\n")
}
