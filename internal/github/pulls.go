package github

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Pull is a pull request as kamar follows it: who opened it, where it stands, and the commits it is about.
type Pull struct {
	Number      int        `json:"number"`
	Title       string     `json:"title"`
	Body        string     `json:"body"`
	Author      string     `json:"author"`
	State       string     `json:"state"`
	Draft       bool       `json:"draft"`
	Head        string     `json:"head"`
	HeadSHA     string     `json:"head_sha"`
	Base        string     `json:"base"`
	BaseSHA     string     `json:"base_sha"`
	URL         string     `json:"url"`
	MergeCommit string     `json:"merge_commit"`
	Created     time.Time  `json:"created"`
	Updated     time.Time  `json:"updated"`
	Merged      *time.Time `json:"merged,omitempty"`
}

// Open reports whether the pull request still waits to be merged or closed.
func (p Pull) Open() bool { return p.State == "open" }

// File is a file a pull request touches.
type File struct {
	Path      string `json:"path"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
}

type apiPull struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	User   struct {
		Login string `json:"login"`
	} `json:"user"`
	State string `json:"state"`
	Draft bool   `json:"draft"`
	Head  struct {
		Ref string `json:"ref"`
		SHA string `json:"sha"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
		SHA string `json:"sha"`
	} `json:"base"`
	URL         string     `json:"html_url"`
	MergeCommit string     `json:"merge_commit_sha"`
	Created     time.Time  `json:"created_at"`
	Updated     time.Time  `json:"updated_at"`
	Merged      *time.Time `json:"merged_at"`
}

// Pulls lists a repository's pull requests updated since a time, open and closed, newest first, up to limit.
func (c Client) Pulls(ctx context.Context, r Repo, since time.Time, limit int) ([]Pull, error) {
	var pulls []Pull
	for page := 1; len(pulls) < limit; page++ {
		var batch []apiPull
		path := fmt.Sprintf("/repos/%s/pulls?state=all&sort=updated&direction=desc&per_page=100&page=%d", r, page)
		status, body, err := c.call(ctx, http.MethodGet, path, nil, &batch)
		if err != nil {
			return nil, err
		}
		if status != http.StatusOK {
			return nil, fmt.Errorf("github: listing the pull requests of %s: %d %s", r, status, strings.TrimSpace(body))
		}
		for _, a := range batch {
			if a.Updated.Before(since) || len(pulls) == limit {
				return pulls, nil
			}
			pulls = append(pulls, Pull{Number: a.Number, Title: a.Title, Body: a.Body, Author: a.User.Login, State: a.State, Draft: a.Draft,
				Head: a.Head.Ref, HeadSHA: a.Head.SHA, Base: a.Base.Ref, BaseSHA: a.Base.SHA, URL: a.URL, MergeCommit: a.MergeCommit,
				Created: a.Created, Updated: a.Updated, Merged: a.Merged})
		}
		if len(batch) < 100 {
			return pulls, nil
		}
	}
	return pulls, nil
}

// Files lists the files a pull request touches.
func (c Client) Files(ctx context.Context, r Repo, number int) ([]File, error) {
	var files []File
	for page := 1; ; page++ {
		var batch []struct {
			Filename  string `json:"filename"`
			Status    string `json:"status"`
			Additions int    `json:"additions"`
			Deletions int    `json:"deletions"`
		}
		path := fmt.Sprintf("/repos/%s/pulls/%d/files?per_page=100&page=%d", r, number, page)
		status, body, err := c.call(ctx, http.MethodGet, path, nil, &batch)
		if err != nil {
			return nil, err
		}
		if status != http.StatusOK {
			return nil, fmt.Errorf("github: listing the files of %s#%d: %d %s", r, number, status, strings.TrimSpace(body))
		}
		for _, f := range batch {
			files = append(files, File{Path: f.Filename, Status: f.Status, Additions: f.Additions, Deletions: f.Deletions})
		}
		if len(batch) < 100 || page == 30 {
			return files, nil
		}
	}
}
