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

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/network"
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
	Attempt    int       `json:"run_attempt"`
	HeadCommit struct {
		Message string `json:"message"`
	} `json:"head_commit"`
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

// Counted are the runs that say how branch goes, from those of its pushes in runs, the newest first: all but the
// cancelled ones with a newer run of their workflow. GitHub cancels those that wait in a concurrency group as another
// push comes, and the newer run tries their commits too.
func Counted(runs []Run, branch string) []Run {
	newer := map[string]bool{}
	var out []Run
	for _, r := range runs {
		if r.Branch != branch || r.Event != "push" || r.Conclusion == "cancelled" && newer[r.Workflow] {
			continue
		}
		newer[r.Workflow] = true
		out = append(out, r)
	}
	return out
}

// Run reads a run of r's workflows as it is now, with its latest attempt.
func (c Client) Run(ctx context.Context, r Repo, id int64) (Run, error) {
	var out Run
	status, body, err := c.call(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/actions/runs/%d", r, id), nil, &out)
	switch {
	case err != nil:
		return out, err
	case status != http.StatusOK:
		return out, fmt.Errorf("github: reading run %d of %s: %d %s", id, r, status, strings.TrimSpace(body))
	}
	return out, nil
}

// RerunFailed runs again the jobs of a run that failed, and those that depend on them.
func (c Client) RerunFailed(ctx context.Context, r Repo, id int64) error {
	status, body, err := c.call(ctx, http.MethodPost, fmt.Sprintf("/repos/%s/actions/runs/%d/rerun-failed-jobs", r, id), map[string]any{}, nil)
	switch {
	case err != nil:
		return err
	case status/100 != 2:
		return fmt.Errorf("github: running again the failed jobs of run %d of %s: %d %s", id, r, status, strings.TrimSpace(body))
	}
	return nil
}

// Job is a job of a run of GitHub Actions; its id is also its check run's.
type Job struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	URL        string `json:"html_url"`
}

// Failed says whether the job ended and did not pass.
func (j Job) Failed() bool { return j.Status == "completed" && !passed(j.Conclusion) }

func passed(conclusion string) bool {
	return conclusion == "success" || conclusion == "skipped" || conclusion == "neutral"
}

// Jobs lists the jobs of an attempt of a run, from 1; the latest attempt with 0.
func (c Client) Jobs(ctx context.Context, r Repo, id int64, attempt int) ([]Job, error) {
	var out struct {
		Jobs []Job `json:"jobs"`
	}
	path := fmt.Sprintf("/repos/%s/actions/runs/%d/jobs?per_page=100", r, id)
	if attempt > 0 {
		path = fmt.Sprintf("/repos/%s/actions/runs/%d/attempts/%d/jobs?per_page=100", r, id, attempt)
	}
	status, body, err := c.call(ctx, http.MethodGet, path, nil, &out)
	switch {
	case err != nil:
		return nil, err
	case status != http.StatusOK:
		return nil, fmt.Errorf("github: listing the jobs of run %d of %s: %d %s", id, r, status, strings.TrimSpace(body))
	}
	return out.Jobs, nil
}

// JobLog is the end of what a job wrote, its last limit bytes at most. GitHub sends the log from another address, which
// the token does not go to.
func (c Client) JobLog(ctx context.Context, r Repo, id int64, limit int) (string, error) {
	status, body, err := c.call(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/actions/jobs/%d/logs", r, id), nil, nil)
	switch {
	case err != nil:
		return "", err
	case status != http.StatusOK:
		return "", fmt.Errorf("github: reading the log of job %d of %s: %d %s", id, r, status, strings.TrimSpace(body))
	}
	if len(body) > limit {
		body = body[len(body)-limit:]
		if i := strings.IndexByte(body, '\n'); i >= 0 {
			body = body[i+1:]
		}
	}
	return body, nil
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
// API's own address; GitHub sends the file from another, which needs none.
func (c Client) DownloadArtifact(ctx context.Context, a Artifact, w io.Writer, limit int64) error {
	return c.download(ctx, a.Name, a.Download, "application/vnd.github+json", w, limit)
}

// DownloadAsset writes a file of a release to w, as DownloadArtifact does.
func (c Client) DownloadAsset(ctx context.Context, a Asset, w io.Writer, limit int64) error {
	return c.download(ctx, a.Name, a.URL, "application/octet-stream", w, limit)
}

func (c Client) download(ctx context.Context, name, from, accept string, w io.Writer, limit int64) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, from, nil)
	if err != nil {
		return err
	}
	if c.Token != "" && strings.HasPrefix(from, strings.TrimSuffix(c.api(), "/")+"/") {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Minute}
	}
	// Only the answer is tried again: once w has some of the zip, it cannot start over.
	var resp *http.Response
	tries := network.Retry(ctx, func() bool {
		if resp != nil {
			resp.Body.Close()
		}
		if resp, err = hc.Do(req); err != nil {
			return networkFailed(0, err)
		}
		return networkFailed(resp.StatusCode, nil)
	})
	if err != nil {
		return network.Tried(tries, fmt.Errorf("github: downloading %s: %w", name, err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return network.Tried(tries, &DownloadError{Name: name, Status: resp.StatusCode, Body: strings.TrimSpace(string(body))})
	}
	n, err := io.Copy(w, io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return fmt.Errorf("github: downloading %s: %w", name, err)
	}
	if n > limit {
		return errors.New("github: " + name + " is larger than kamar takes")
	}
	return nil
}

func (c Client) api() string {
	if c.API == "" {
		return config.GitHubNow().API
	}
	return c.API
}

// DownloadError is a download of an artifact or a file of a release that GitHub answered with something other than 200.
type DownloadError struct {
	Name   string
	Status int
	Body   string
}

func (e *DownloadError) Error() string {
	return fmt.Sprintf("github: downloading %s: %d %s", e.Name, e.Status, e.Body)
}
