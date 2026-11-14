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

// Branches are the branches of kamar.yaml's repositories, read with git from the checkout a source names or from
// kamar's own clone of it.
type Branches struct {
	Repos []config.Repo
	Data  string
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
	for _, r := range b.Repos {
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
	i := slices.IndexFunc(b.Repos, func(r config.Repo) bool { return repo.Name(r.Source) == name })
	if i < 0 || b.dir(b.Repos[i]) == "" {
		return strange.Attached{}, fmt.Errorf("kamar cannot read the branches of %s", name)
	}
	r, dir := b.Repos[i], b.dir(b.Repos[i])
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

// GitHubIssues are the open issues of kamar.yaml's repositories on GitHub, read with kamar's token and kept for a
// minute, so that typing in the picker does not ask GitHub every time.
type GitHubIssues struct {
	Repos  []config.Repo
	Access func(ctx context.Context, source string) (github.Repo, github.Client, error)

	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	at     time.Time
	issues []github.Issue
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
		return gr, c, hit.issues, nil
	}
	issues, err := c.Issues(ctx, gr, 60)
	if err != nil {
		return gr, c, nil, err
	}
	g.mu.Lock()
	if g.cache == nil {
		g.cache = map[string]cached{}
	}
	g.cache[r.Source] = cached{at: time.Now(), issues: issues}
	g.mu.Unlock()
	return gr, c, issues, nil
}

func (g *GitHubIssues) List(ctx context.Context, q string) ([]Candidate, error) {
	var out []Candidate
	var firstErr error
	for _, r := range g.Repos {
		gr, _, issues, err := g.issues(ctx, r)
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
	for _, r := range g.Repos {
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
		text := fmt.Sprintf("GitHub issue %s (%s, by %s%s, %d comments): %s\n%s\n\n%s", ref, i.State, i.Author, labels, i.Comments, i.Title, i.URL, strings.TrimSpace(i.Body))
		return strange.Attached{Title: i.Title, Text: text}, nil
	}
	return strange.Attached{}, fmt.Errorf("%s is not one of kamar's repositories", name)
}

// LinearIssues are the open issues of the Linear teams in kamar.yaml, or the ones assigned to the user when none.
type LinearIssues struct {
	Client linear.Client
	Teams  []string
}

func (l LinearIssues) List(ctx context.Context, q string) ([]Candidate, error) {
	issues, err := l.Client.Open(ctx, l.Teams, q, 50)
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
	i, err := l.Client.Issue(ctx, ref)
	if err != nil {
		return strange.Attached{}, err
	}
	text := fmt.Sprintf("Linear issue %s (%s, team %s", i.Identifier, i.State, i.Team)
	if i.Project != "" {
		text += ", project " + i.Project
	}
	text += fmt.Sprintf("): %s\n%s\n\n%s", i.Title, i.URL, strings.TrimSpace(i.Description))
	return strange.Attached{Title: i.Title, Text: text}, nil
}
