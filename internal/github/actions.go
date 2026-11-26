package github

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Run is a run of a workflow of GitHub Actions.
type Run struct {
	ID         int64     `json:"id"`
	Workflow   string    `json:"name"`
	SHA        string    `json:"head_sha"`
	Branch     string    `json:"head_branch"`
	Event      string    `json:"event"`
	Status     string    `json:"status"`
	Conclusion string    `json:"conclusion"`
	Created    time.Time `json:"created_at"`
	Updated    time.Time `json:"updated_at"`
	URL        string    `json:"html_url"`
}

// Green says whether the run ended and all of it passed.
func (r Run) Green() bool { return r.Status == "completed" && r.Conclusion == "success" }

// Runs lists the latest runs of r's workflows for the pushes to branch, the newest first.
func (c Client) Runs(ctx context.Context, r Repo, branch string) ([]Run, error) {
	var out struct {
		Runs []Run `json:"workflow_runs"`
	}
	path := fmt.Sprintf("/repos/%s/actions/runs?branch=%s&event=push&per_page=30", r, url.QueryEscape(branch))
	status, body, err := c.call(ctx, http.MethodGet, path, nil, &out)
	switch {
	case err != nil:
		return nil, err
	case status != http.StatusOK:
		return nil, fmt.Errorf("github: listing the runs of %s on %s: %d %s", branch, r, status, strings.TrimSpace(body))
	}
	return out.Runs, nil
}

// Artifact is a file a run of GitHub Actions kept, zipped.
type Artifact struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Size     int64  `json:"size_in_bytes"`
	Expired  bool   `json:"expired"`
	Download string `json:"archive_download_url"`
}

// Artifacts lists what run id of r kept.
func (c Client) Artifacts(ctx context.Context, r Repo, id int64) ([]Artifact, error) {
	var out struct {
		Artifacts []Artifact `json:"artifacts"`
	}
	status, body, err := c.call(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/actions/runs/%d/artifacts", r, id), nil, &out)
	switch {
	case err != nil:
		return nil, err
	case status != http.StatusOK:
		return nil, fmt.Errorf("github: listing the artifacts of run %d of %s: %d %s", id, r, status, strings.TrimSpace(body))
	}
	return out.Artifacts, nil
}

// Compare says how head stands to base in r: "ahead" when head comes after base, or "behind", "identical" or
// "diverged"; "" when r has no such commits.
func (c Client) Compare(ctx context.Context, r Repo, base, head string) (string, error) {
	var out struct {
		Status string `json:"status"`
	}
	path := fmt.Sprintf("/repos/%s/compare/%s...%s?per_page=1", r, url.PathEscape(base), url.PathEscape(head))
	status, body, err := c.call(ctx, http.MethodGet, path, nil, &out)
	switch {
	case err != nil:
		return "", err
	case status == http.StatusNotFound:
		return "", nil
	case status != http.StatusOK:
		return "", fmt.Errorf("github: comparing %s with %s on %s: %d %s", base, head, r, status, strings.TrimSpace(body))
	}
	return out.Status, nil
}

// DownloadArtifact writes the zip of an artifact to w, refusing one larger than limit. The token goes only to the
// API's own address; GitHub sends the zip from another, which needs none.
func (c Client) DownloadArtifact(ctx context.Context, a Artifact, w io.Writer, limit int64) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.Download, nil)
	if err != nil {
		return err
	}
	if c.Token != "" && strings.HasPrefix(a.Download, strings.TrimSuffix(c.api(), "/")+"/") {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Minute}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("github: downloading %s: %w", a.Name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return &DownloadError{Name: a.Name, Status: resp.StatusCode, Body: strings.TrimSpace(string(body))}
	}
	n, err := io.Copy(w, io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return fmt.Errorf("github: downloading %s: %w", a.Name, err)
	}
	if n > limit {
		return errors.New("github: " + a.Name + " is larger than kamar takes")
	}
	return nil
}

func (c Client) api() string {
	if c.API == "" {
		return "https://api.github.com"
	}
	return c.API
}

// DownloadError is a download of an artifact that GitHub answered with something other than 200.
type DownloadError struct {
	Name   string
	Status int
	Body   string
}

func (e *DownloadError) Error() string {
	return fmt.Sprintf("github: downloading %s: %d %s", e.Name, e.Status, e.Body)
}
