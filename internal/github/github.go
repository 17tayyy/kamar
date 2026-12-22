// Package github pushes kamar's branches and opens their draft pull requests, with a token only kamar holds.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/network"
	"github.com/17tayyy/kamar/internal/repo"
)

// Repo is a repository on GitHub.
type Repo struct {
	Owner string
	Name  string
}

func (r Repo) String() string { return r.Owner + "/" + r.Name }

// CloneURL is the https address kamar pushes to with its token.
func (r Repo) CloneURL() string {
	return config.GitHubNow().Web + "/" + r.Owner + "/" + r.Name + ".git"
}

var nameRE = regexp.MustCompile(`^([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(?:\.git)?/?$`)

// ParseRemote reads the repository a remote URL on the GitHub kamar works with names, https or ssh.
func ParseRemote(url string) (Repo, bool) {
	url = strings.TrimSpace(url)
	for _, start := range config.GitHubNow().Remotes() {
		if name, ok := strings.CutPrefix(url, start); ok {
			return Named(name)
		}
	}
	return Repo{}, false
}

// Named is the repository called "owner/name".
func Named(name string) (Repo, bool) {
	m := nameRE.FindStringSubmatch(name)
	if m == nil {
		return Repo{}, false
	}
	return Repo{Owner: m[1], Name: m[2]}, true
}

// Upstream is the GitHub repository a task's source stands for: the source itself when it is a GitHub URL, or the
// origin of the checkout it is a path to.
func Upstream(ctx context.Context, source string) (Repo, error) {
	if r, ok := ParseRemote(source); ok {
		return r, nil
	}
	out, err := exec.CommandContext(ctx, "git", "-C", source, "remote", "get-url", "origin").Output()
	if err != nil {
		return Repo{}, fmt.Errorf("%s has no origin to open a pull request on", source)
	}
	r, ok := ParseRemote(string(out))
	if !ok {
		return Repo{}, fmt.Errorf("the origin of %s, %s, is not on GitHub", source, strings.TrimSpace(string(out)))
	}
	return r, nil
}

// TokenFile is where kamar keeps its GitHub token: github-token in kamar's config folder.
func TokenFile() (string, error) {
	dir, err := config.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "github-token"), nil
}

// ownerName is what an owner on GitHub may be called, a user or an organization.
var ownerName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)

// TokenFileFor is where kamar keeps the token for the repositories of one owner on GitHub, such as an organization
// a fine-grained token of the user's own does not reach: github-token-<owner> in kamar's config folder.
func TokenFileFor(owner string) (string, error) {
	if !ownerName.MatchString(owner) {
		return "", fmt.Errorf("%q is not an owner on GitHub", owner)
	}
	dir, err := config.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "github-token-"+strings.ToLower(owner)), nil
}

// TokenFor is the token for the repositories of owner: the owner's own when kamar keeps one; the one that acts as
// the user through kamar's app, when the app is installed on owner's account; or kamar's own token. Ask for it each
// time: the app's lasts hours.
func TokenFor(owner string) (string, error) {
	if path, err := TokenFileFor(owner); err == nil {
		if _, err := os.Stat(path); err == nil {
			return ReadToken(path)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	app, appErr := AppToken(ctx)
	if appErr == nil && installed.reaches(ctx, app, owner) {
		return app, nil
	}
	path, err := TokenFile()
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if appErr == nil {
			return app, nil
		}
		return "", appErr
	}
	token, err := ReadToken(path)
	if err != nil && appErr == nil {
		return app, nil
	}
	return token, err
}

// Connected says whether kamar reaches GitHub at all: through its app, or with a token of the user's.
func Connected() bool {
	if _, ok := ReadUser(); ok {
		return true
	}
	if path, err := TokenFile(); err == nil {
		if _, err := ReadToken(path); err == nil {
			return true
		}
	}
	return len(Owners()) > 0
}

// Owners lists the owners kamar keeps a token of their own for, in lower case.
func Owners() []string {
	dir, err := config.Dir()
	if err != nil {
		return nil
	}
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		if owner, ok := strings.CutPrefix(e.Name(), "github-token-"); ok && ownerName.MatchString(owner) && !e.IsDir() {
			out = append(out, owner)
		}
	}
	return out
}

// ReadToken reads the token from path, refusing a file others can read.
func ReadToken(path string) (string, error) {
	return config.ReadSecret(path, "create a fine-grained GitHub token with access to the repositories kamar works on, "+
		"with Contents and Pull requests set to read and write")
}

// Client calls GitHub's API with kamar's token. API is that of the GitHub kamar works with unless set.
type Client struct {
	Token string
	API   string
	HTTP  *http.Client
}

// PR is a pull request to open.
type PR struct {
	Title string `json:"title"`
	Head  string `json:"head"`
	Base  string `json:"base"`
	Body  string `json:"body"`
	Draft bool   `json:"draft"`
}

// Opened is a pull request GitHub has: its number and its address.
type Opened struct {
	Number int    `json:"number"`
	URL    string `json:"html_url"`
}

// CheckAccess makes sure the token reaches a repository and may push to it, saying what to change when it does not.
func (c Client) CheckAccess(ctx context.Context, r Repo) error {
	var repo struct {
		Permissions *struct {
			Push bool `json:"push"`
		} `json:"permissions"`
	}
	status, body, err := c.call(ctx, http.MethodGet, "/repos/"+r.String(), nil, &repo)
	switch {
	case err != nil:
		return err
	case status == http.StatusUnauthorized:
		return errors.New("github: the token is not valid, or it expired")
	case status == http.StatusNotFound:
		return fmt.Errorf("github: the token does not reach %s: add it under the token's Repository access", r)
	case status != http.StatusOK:
		return fmt.Errorf("github: reading %s: %d %s", r, status, strings.TrimSpace(body))
	case repo.Permissions != nil && !repo.Permissions.Push:
		return fmt.Errorf("github: the token may not write to %s: set Contents and Pull requests to Read and write", r)
	}
	return nil
}

// User is the login of the account the token belongs to, which also proves the token works.
func (c Client) User(ctx context.Context) (string, error) {
	var user struct {
		Login string `json:"login"`
	}
	status, body, err := c.call(ctx, http.MethodGet, "/user", nil, &user)
	switch {
	case err != nil:
		return "", err
	case status == http.StatusUnauthorized:
		return "", errors.New("github: the token is not valid, or it expired")
	case status != http.StatusOK:
		return "", fmt.Errorf("github: %d %s", status, strings.TrimSpace(body))
	}
	return user.Login, nil
}

// OpenPR opens a pull request, or returns the open one the branch already has.
func (c Client) OpenPR(ctx context.Context, r Repo, pr PR) (Opened, error) {
	var opened Opened
	status, body, err := c.call(ctx, http.MethodPost, "/repos/"+r.String()+"/pulls", pr, &opened)
	if err != nil {
		// The request may have reached GitHub, which then opened the pull request.
		lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if open, ok, _ := c.openFor(lctx, r, pr.Head); ok {
			return open, nil
		}
		return Opened{}, err
	}
	switch {
	case status == http.StatusCreated:
		return opened, nil
	case status == http.StatusUnprocessableEntity && strings.Contains(body, "already exists"):
		open, ok, err := c.openFor(ctx, r, pr.Head)
		if err != nil {
			return Opened{}, err
		}
		if ok {
			return open, nil
		}
	}
	return Opened{}, fmt.Errorf("github: opening a pull request on %s: %d %s", r, status, strings.TrimSpace(body))
}

// openFor is the open pull request of branch head of r, if it has one.
func (c Client) openFor(ctx context.Context, r Repo, head string) (Opened, bool, error) {
	var open []Opened
	status, body, err := c.call(ctx, http.MethodGet, "/repos/"+r.String()+"/pulls?state=open&head="+url.QueryEscape(r.Owner+":"+head), nil, &open)
	switch {
	case err != nil:
		return Opened{}, false, err
	case status != http.StatusOK:
		return Opened{}, false, fmt.Errorf("github: looking for the pull request of %s on %s: %d %s", head, r, status, strings.TrimSpace(body))
	case len(open) == 0:
		return Opened{}, false, nil
	}
	return open[0], true, nil
}

// BranchHead is the commit branch points to on r, or "" when r has no such branch.
func (c Client) BranchHead(ctx context.Context, r Repo, branch string) (string, error) {
	var ref struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	status, body, err := c.call(ctx, http.MethodGet, "/repos/"+r.String()+"/git/ref/heads/"+branch, nil, &ref)
	switch {
	case err != nil:
		return "", err
	case status == http.StatusNotFound:
		return "", nil
	case status != http.StatusOK:
		return "", fmt.Errorf("github: reading branch %s of %s: %d %s", branch, r, status, strings.TrimSpace(body))
	}
	return ref.Object.SHA, nil
}

// EditPR gives pull request number of r the title and text of pr.
func (c Client) EditPR(ctx context.Context, r Repo, number int, pr PR) error {
	in := map[string]string{"title": pr.Title, "body": pr.Body}
	status, body, err := c.call(ctx, http.MethodPatch, fmt.Sprintf("/repos/%s/pulls/%d", r, number), in, nil)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("github: editing pull request %s#%d: %d %s", r, number, status, strings.TrimSpace(body))
	}
	return nil
}

// maxBody is the most kamar reads of one GitHub response.
var maxBody int64 = 32 << 20

func readBody(r io.Reader, what string) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxBody+1))
	if err != nil {
		return nil, fmt.Errorf("github: reading the response to %s: %w", what, err)
	}
	if int64(len(data)) > maxBody {
		return nil, fmt.Errorf("github: the response to %s is larger than %d bytes", what, maxBody)
	}
	return data, nil
}

// call asks GitHub's API, again while the network fails.
func (c Client) call(ctx context.Context, method, path string, in, out any) (int, string, error) {
	status, body, _, err := c.ask(ctx, method, path, in, out, networkFailed)
	return status, body, err
}

// callOnce is call for what GitHub would do twice if asked twice, as leaving a comment: it asks again only when GitHub
// did not take the request.
func (c Client) callOnce(ctx context.Context, method, path string, in, out any) (int, string, error) {
	status, body, _, err := c.ask(ctx, method, path, in, out, func(status int, err error) bool {
		return network.Unsent(err) || err == nil && status == http.StatusTooManyRequests
	})
	return status, body, err
}

// ask is call with when to ask again, and says too how many times it asked.
func (c Client) ask(ctx context.Context, method, path string, in, out any, again func(int, error) bool) (int, string, int, error) {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return 0, "", 0, err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.at(path), body)
	if err != nil {
		return 0, "", 0, err
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	status, data, tries, err := send(hc, req, method+" "+path, again)
	if err != nil {
		return status, "", tries, err
	}
	if status/100 == 2 && out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return status, string(data), tries, fmt.Errorf("github: %w", err)
		}
	}
	return status, string(data), tries, nil
}

// at is the address of a path of the API. A GitHub Enterprise Server has GraphQL beside its REST API, not under it.
func (c Client) at(path string) string {
	api := strings.TrimSuffix(c.api(), "/")
	if root, ok := strings.CutSuffix(api, "/api/v3"); ok && path == "/graphql" {
		return root + "/api/graphql"
	}
	return api + path
}

func networkFailed(status int, err error) bool {
	if err != nil {
		return network.Failed(err)
	}
	return network.FailedStatus(status)
}

// send sends req, which what names, as many times as network.Retry does while again says of its answer that it may go
// again, and returns the status and body of the last one and how many times it sent it. One that still says so after
// more than one try is an error, with how many there were.
func send(hc *http.Client, req *http.Request, what string, again func(status int, err error) bool) (int, []byte, int, error) {
	var status int
	var data []byte
	var err error
	tries := network.Retry(req.Context(), func() bool {
		status, data, err = sendOnce(hc, req, what)
		return again(status, err)
	})
	if err == nil && tries > 1 && again(status, nil) {
		err = fmt.Errorf("github: %s: %d %s", what, status, strings.TrimSpace(string(data)))
	}
	return status, data, tries, network.Tried(tries, err)
}

func sendOnce(hc *http.Client, req *http.Request, what string) (int, []byte, error) {
	if req.GetBody != nil {
		// A try before this one may have read the body.
		body, err := req.GetBody()
		if err != nil {
			return 0, nil, err
		}
		req = req.Clone(req.Context())
		req.Body = body
	}
	resp, err := hc.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("github: %w", err)
	}
	defer resp.Body.Close()
	data, err := readBody(resp.Body, what)
	return resp.StatusCode, data, err
}

// Publisher pushes a worktree's branch to a repository and opens its pull request there, with one token.
type Publisher struct {
	Repo   Repo
	Client Client
}

// Push sends the worktree's branch to the repository.
func (p Publisher) Push(ctx context.Context, w repo.Worktree) error {
	return w.Push(ctx, p.Repo.CloneURL(), p.Client.Token)
}

// Pushed says whether the repository's branch already points to commit sha.
func (p Publisher) Pushed(ctx context.Context, branch, sha string) (bool, error) {
	head, err := p.Client.BranchHead(ctx, p.Repo, branch)
	return err == nil && head != "" && head == sha, err
}

// OpenPR opens the pull request on the repository.
func (p Publisher) OpenPR(ctx context.Context, pr PR) (Opened, error) {
	return p.Client.OpenPR(ctx, p.Repo, pr)
}

// Public says whether the repository is public, as GitHub says now.
func (p Publisher) Public(ctx context.Context) (bool, error) {
	return p.Client.Public(ctx, p.Repo)
}

// PublicSource says whether the GitHub repository a task's source stands for is public, as GitHub says now.
func PublicSource(ctx context.Context, source, token string) (bool, error) {
	r, err := Upstream(ctx, source)
	if err != nil {
		return false, err
	}
	return Client{Token: token}.Public(ctx, r)
}

// EditPR gives the repository's pull request number pr's title and text.
func (p Publisher) EditPR(ctx context.Context, number int, pr PR) error {
	return p.Client.EditPR(ctx, p.Repo, number, pr)
}

// PRBody is the text the repository's pull request number has now, as whoever edited it last left it.
func (p Publisher) PRBody(ctx context.Context, number int) (string, error) {
	s, err := p.Client.PullState(ctx, p.Repo, number)
	return s.Body, err
}

// Listed is a repository the token reaches, as the list of them says it.
type Listed struct {
	Repo    Repo
	Private bool
	Pushed  time.Time
	About   string
}

// Repos lists the repositories the token reaches, its user's and those of the organizations and people who let it
// in, the most recently pushed first, up to limit, leaving out the archived ones.
func (c Client) Repos(ctx context.Context, limit int) ([]Listed, error) {
	var out []Listed
	for page := 1; len(out) < limit; page++ {
		var batch []struct {
			Name     string                 `json:"name"`
			Owner    struct{ Login string } `json:"owner"`
			Private  bool                   `json:"private"`
			Archived bool                   `json:"archived"`
			Pushed   time.Time              `json:"pushed_at"`
			About    string                 `json:"description"`
		}
		path := fmt.Sprintf("/user/repos?affiliation=owner,collaborator,organization_member&sort=pushed&direction=desc&per_page=100&page=%d", page)
		status, body, err := c.call(ctx, http.MethodGet, path, nil, &batch)
		switch {
		case err != nil:
			return nil, err
		case status == http.StatusUnauthorized:
			return nil, errors.New("github: the token is not valid, or it expired")
		case status != http.StatusOK:
			return nil, fmt.Errorf("github: listing the repositories: %d %s", status, strings.TrimSpace(body))
		}
		for _, r := range batch {
			if !r.Archived && len(out) < limit {
				out = append(out, Listed{Repo: Repo{Owner: r.Owner.Login, Name: r.Name}, Private: r.Private, Pushed: r.Pushed, About: r.About})
			}
		}
		if len(batch) < 100 {
			break
		}
	}
	return out, nil
}

// Public reports whether a repository is public, where anyone may open a pull request; an organization's internal
// repository is not.
func (c Client) Public(ctx context.Context, r Repo) (bool, error) {
	var repo struct {
		Private    bool   `json:"private"`
		Visibility string `json:"visibility"`
	}
	status, body, err := c.call(ctx, http.MethodGet, "/repos/"+r.String(), nil, &repo)
	switch {
	case err != nil:
		return false, err
	case status != http.StatusOK:
		return false, fmt.Errorf("github: reading %s: %d %s", r, status, strings.TrimSpace(body))
	}
	return !repo.Private && (repo.Visibility == "" || repo.Visibility == "public"), nil
}
