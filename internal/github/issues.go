package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/network"
)

// Why GitHub creates no issue in a repository.
var (
	ErrMayNotCreate = errors.New("github: the token may not create issues")
	ErrIssuesOff    = errors.New("has its issues turned off")
)

// Issue is an issue of a repository: what it says, whose it is, its labels and where it stands.
type Issue struct {
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	Author    string    `json:"author"`
	State     string    `json:"state"`
	Labels    []string  `json:"labels,omitempty"`
	Assignees []string  `json:"assignees,omitempty"`
	URL       string    `json:"url"`
	Comments  int       `json:"comments"`
	Created   time.Time `json:"created"`
	Updated   time.Time `json:"updated"`
}

type apiIssue struct {
	Number   int    `json:"number"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	State    string `json:"state"`
	HTMLURL  string `json:"html_url"`
	Comments int    `json:"comments"`
	User     struct {
		Login string `json:"login"`
	} `json:"user"`
	Labels []struct {
		Name string `json:"name"`
	} `json:"labels"`
	Assignees []struct {
		Login string `json:"login"`
	} `json:"assignees"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	PullRequest *struct{} `json:"pull_request"`
}

func (a apiIssue) issue() Issue {
	i := Issue{Number: a.Number, Title: a.Title, Body: a.Body, Author: a.User.Login, State: a.State, URL: a.HTMLURL, Comments: a.Comments,
		Created: a.CreatedAt, Updated: a.UpdatedAt}
	for _, l := range a.Labels {
		i.Labels = append(i.Labels, l.Name)
	}
	for _, u := range a.Assignees {
		i.Assignees = append(i.Assignees, u.Login)
	}
	return i
}

// IssuesOf is the repository on GitHub the issues of a configured repository come from, and whether they do.
func IssuesOf(ctx context.Context, r config.Repo) (Repo, bool) {
	if r.IssuesFrom() != config.IssuesGitHub {
		return Repo{}, false
	}
	gr, err := Upstream(ctx, r.Source)
	return gr, err == nil
}

// IssuesFor says whether the issues of the repository of source, as repos have it, come from GitHub.
func IssuesFor(repos []config.Repo, source string) bool {
	i := slices.IndexFunc(repos, func(r config.Repo) bool { return r.Source == source })
	if i < 0 {
		i, repos = 0, []config.Repo{{Source: source}}
	}
	_, ok := IssuesOf(context.Background(), repos[i])
	return ok
}

// Issues returns a repository's open issues, the most recently updated first, without its pull requests, which
// GitHub lists as issues too.
func (c Client) Issues(ctx context.Context, r Repo, limit int) ([]Issue, error) {
	return c.issues(ctx, r, fmt.Sprintf("sort=updated&per_page=%d", min(limit, 100)))
}

// Labeled returns a repository's open issues that carry the label, the newest hundred, without its pull requests.
func (c Client) Labeled(ctx context.Context, r Repo, label string) ([]Issue, error) {
	return c.issues(ctx, r, "sort=created&per_page=100&labels="+url.QueryEscape(label))
}

func (c Client) issues(ctx context.Context, r Repo, query string) ([]Issue, error) {
	var page []apiIssue
	status, body, err := c.call(ctx, "GET", fmt.Sprintf("/repos/%s/%s/issues?state=open&%s", r.Owner, r.Name, query), nil, &page)
	if err != nil {
		return nil, err
	}
	switch {
	case status == http.StatusForbidden || status == http.StatusNotFound:
		return nil, fmt.Errorf("github: the token may not read the issues of %s: give it Issues, read only, under its Repository permissions", r)
	case status != http.StatusOK:
		return nil, fmt.Errorf("github: listing the issues of %s: %d %s", r, status, strings.TrimSpace(body))
	}
	var out []Issue
	for _, a := range page {
		if a.PullRequest == nil {
			out = append(out, a.issue())
		}
	}
	return out, nil
}

// ErrNoIssue is Issue's for one GitHub does not have, which is also what it says when the token may not read issues.
var ErrNoIssue = errors.New("GitHub has no such issue, or the token may not read it")

// Issue reads one issue of a repository.
func (c Client) Issue(ctx context.Context, r Repo, number int) (Issue, error) {
	var a apiIssue
	status, body, err := c.call(ctx, "GET", fmt.Sprintf("/repos/%s/%s/issues/%d", r.Owner, r.Name, number), nil, &a)
	if err != nil {
		return Issue{}, err
	}
	if status == http.StatusNotFound || status == http.StatusGone {
		return Issue{}, fmt.Errorf("github: reading %s#%d: %w", r, number, ErrNoIssue)
	}
	if status != 200 {
		return Issue{}, fmt.Errorf("github: reading %s#%d: %d %s", r, number, status, strings.TrimSpace(body))
	}
	return a.issue(), nil
}

// CreateIssue opens an issue in a repository, with those of the labels the repository has, and returns it with the names
// of the labels it goes without.
func (c Client) CreateIssue(ctx context.Context, r Repo, title, text string, labels []string) (Issue, []string, error) {
	// GitHub makes the labels a repository lacks, so kamar asks for each first.
	known := []string{}
	for _, l := range labels {
		status, body, err := c.call(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/labels/%s", r, url.PathEscape(l)), nil, nil)
		switch {
		case err != nil:
			return Issue{}, nil, err
		case status == http.StatusOK:
			known = append(known, l)
		case status != http.StatusNotFound:
			return Issue{}, nil, fmt.Errorf("github: looking for the label %s of %s: %d %s", l, r, status, strings.TrimSpace(body))
		}
	}
	var a apiIssue
	status, body, err := c.callOnce(ctx, http.MethodPost, fmt.Sprintf("/repos/%s/issues", r), map[string]any{"title": title, "body": text, "labels": known}, &a)
	if err != nil {
		if !network.Unsent(err) {
			err = network.Unsure{Err: err}
		}
		return Issue{}, nil, err
	}
	switch status {
	case http.StatusCreated:
	case http.StatusForbidden, http.StatusNotFound:
		return Issue{}, nil, fmt.Errorf("%w in %s: give it Issues, read and write, under its Repository permissions", ErrMayNotCreate, r)
	case http.StatusGone:
		return Issue{}, nil, fmt.Errorf("github: %s %w", r, ErrIssuesOff)
	default:
		err := fmt.Errorf("github: creating an issue in %s: %d %s", r, status, strings.TrimSpace(body))
		if status >= http.StatusInternalServerError {
			return Issue{}, nil, network.Unsure{Err: err}
		}
		return Issue{}, nil, err
	}
	i := a.issue()
	// GitHub drops the labels of an issue made by someone who may not set them, and says nothing.
	var missing []string
	for _, l := range labels {
		if !slices.ContainsFunc(i.Labels, func(has string) bool { return strings.EqualFold(has, l) }) {
			missing = append(missing, l)
		}
	}
	return i, missing, nil
}

// Comment is what someone said on an issue, and when.
type Comment struct {
	Author string
	Body   string
	At     time.Time
}

// IssueComments reads the comments of an issue, oldest first: the latest limit of its first hundred.
func (c Client) IssueComments(ctx context.Context, r Repo, number, limit int) ([]Comment, error) {
	var page []struct {
		Body      string    `json:"body"`
		CreatedAt time.Time `json:"created_at"`
		User      struct {
			Login string `json:"login"`
		} `json:"user"`
	}
	status, body, err := c.call(ctx, "GET", fmt.Sprintf("/repos/%s/%s/issues/%d/comments?per_page=100", r.Owner, r.Name, number), nil, &page)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("github: reading the comments of %s#%d: %d %s", r, number, status, strings.TrimSpace(body))
	}
	if len(page) > limit {
		page = page[len(page)-limit:]
	}
	out := make([]Comment, 0, len(page))
	for _, x := range page {
		out = append(out, Comment{Author: x.User.Login, Body: x.Body, At: x.CreatedAt})
	}
	return out, nil
}
