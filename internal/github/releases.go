package github

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Release is a release of a repository, with the files it carries.
type Release struct {
	ID         int64     `json:"id"`
	Tag        string    `json:"tag_name"`
	Target     string    `json:"target_commitish"`
	Draft      bool      `json:"draft"`
	Prerelease bool      `json:"prerelease"`
	Created    time.Time `json:"created_at"`
	Assets     []Asset   `json:"assets"`
}

// Asset is a file of a release.
type Asset struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	URL  string `json:"url"`
}

// Releases lists the latest releases of r, prereleases and drafts the token sees included, the newest first.
func (c Client) Releases(ctx context.Context, r Repo) ([]Release, error) {
	var out []Release
	status, body, err := c.call(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/releases?per_page=30", r), nil, &out)
	switch {
	case err != nil:
		return nil, err
	case status != http.StatusOK:
		return nil, fmt.Errorf("github: listing the releases of %s: %d %s", r, status, strings.TrimSpace(body))
	}
	return out, nil
}

// ReleaseAt is the release of r at tag, published, and whether there is one.
func (c Client) ReleaseAt(ctx context.Context, r Repo, tag string) (Release, bool, error) {
	var out Release
	status, body, err := c.call(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/releases/tags/%s", r, url.PathEscape(tag)), nil, &out)
	switch {
	case err != nil:
		return out, false, err
	case status == http.StatusNotFound:
		return out, false, nil
	case status != http.StatusOK:
		return out, false, fmt.Errorf("github: reading the release %s of %s: %d %s", tag, r, status, strings.TrimSpace(body))
	}
	return out, true, nil
}
