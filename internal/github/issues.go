package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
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
	UpdatedAt   time.Time `json:"updated_at"`
	PullRequest *struct{} `json:"pull_request"`
}

func (a apiIssue) issue() Issue {
	i := Issue{Number: a.Number, Title: a.Title, Body: a.Body, Author: a.User.Login, State: a.State, URL: a.HTMLURL, Comments: a.Comments, Updated: a.UpdatedAt}
	for _, l := range a.Labels {
		i.Labels = append(i.Labels, l.Name)
	}
	for _, u := range a.Assignees {
		i.Assignees = append(i.Assignees, u.Login)
	}
	return i
}

// Issues returns a repository's open issues, the most recently updated first, without its pull requests, which
// GitHub lists as issues too.
func (c Client) Issues(ctx context.Context, r Repo, limit int) ([]Issue, error) {
	var page []apiIssue
	status, body, err := c.call(ctx, "GET", fmt.Sprintf("/repos/%s/%s/issues?state=open&sort=updated&per_page=%d", r.Owner, r.Name, min(limit, 100)), nil, &page)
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
