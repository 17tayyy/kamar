package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
)

// What kamar reads of a pull request besides its files, to show it whole, and what it does on it when the user asks:
// merge, close or reopen it, mark it ready, review it and comment on it.

// State is where a pull request stands for merging: whether GitHub can merge it and why not.
type State struct {
	NodeID         string `json:"-"`
	Body           string `json:"body"`
	Draft          bool   `json:"draft"`
	State          string `json:"state"`
	Merged         bool   `json:"merged"`
	Mergeable      *bool  `json:"mergeable"`
	MergeableState string `json:"mergeable_state"`
	HeadSHA        string `json:"head_sha"`
	BaseSHA        string `json:"base_sha"`
	// HeadRef is the branch the pull request is of.
	HeadRef string `json:"head_ref"`
}

// PullState reads where a pull request stands.
func (c Client) PullState(ctx context.Context, r Repo, number int) (State, error) {
	var a struct {
		NodeID         string `json:"node_id"`
		Body           string `json:"body"`
		Draft          bool   `json:"draft"`
		State          string `json:"state"`
		Merged         bool   `json:"merged"`
		Mergeable      *bool  `json:"mergeable"`
		MergeableState string `json:"mergeable_state"`
		Head           struct {
			SHA string `json:"sha"`
			Ref string `json:"ref"`
		} `json:"head"`
		Base struct {
			SHA string `json:"sha"`
		} `json:"base"`
	}
	status, body, err := c.call(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/pulls/%d", r, number), nil, &a)
	if err != nil {
		return State{}, err
	}
	if status != http.StatusOK {
		return State{}, fmt.Errorf("github: reading %s#%d: %d %s", r, number, status, strings.TrimSpace(body))
	}
	return State{NodeID: a.NodeID, Body: a.Body, Draft: a.Draft, State: a.State, Merged: a.Merged, Mergeable: a.Mergeable,
		MergeableState: a.MergeableState, HeadSHA: a.Head.SHA, BaseSHA: a.Base.SHA, HeadRef: a.Head.Ref}, nil
}

// Check is a check run or a commit status on a pull request's head.
type Check struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion,omitempty"`
	URL        string `json:"url,omitempty"`
	// ID is a check run's, and Summary what it said of itself, for an agent to fix a failure with.
	ID      int64  `json:"-"`
	Summary string `json:"-"`
	// At is when it ended, or, while it runs, when it started or last changed.
	At time.Time `json:"-"`
}

// checkPages is how many pages of check runs, and of commit statuses, kamar reads of a commit at most.
const checkPages = 10

// Failed says whether a check ended in a way that blocks a merge.
func (c Check) Failed() bool {
	return c.Status == "completed" && c.Conclusion != "success" && c.Conclusion != "neutral" && c.Conclusion != "skipped"
}

// Annotation is what a check run says of a line, such as a failing test or a lint error.
type Annotation struct {
	Path    string `json:"path"`
	Line    int    `json:"start_line"`
	Level   string `json:"annotation_level"`
	Message string `json:"message"`
}

// Annotations lists what a check run says of lines.
func (c Client) Annotations(ctx context.Context, r Repo, run int64) ([]Annotation, error) {
	var out []Annotation
	status, body, err := c.call(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/check-runs/%d/annotations?per_page=50", r, run), nil, &out)
	if err != nil {
		return nil, err
	}
	if status == http.StatusForbidden {
		if app, ok := c.orApp(ctx, r); ok {
			return app.Annotations(ctx, r, run)
		}
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("github: reading the annotations of %s's check %d: %d %s", r, run, status, strings.TrimSpace(body))
	}
	return out, nil
}

// orApp is kamar's app on r's owner, for what a token of the user's own cannot read: a fine-grained token never
// reaches the checks. False when the app is not installed there, c is the app already or c asks another GitHub than
// the app's, as for kamar's own builds.
func (c Client) orApp(ctx context.Context, r Repo) (Client, bool) {
	if strings.TrimRight(c.api(), "/") != config.GitHubNow().API {
		return c, false
	}
	app, err := AppToken(ctx)
	if err != nil || app == c.Token || !installed.reaches(ctx, app, r.Owner) {
		return c, false
	}
	return Client{Token: app, API: c.API}, true
}

// Checks lists the check runs and commit statuses of a commit. The statuses it cannot read it leaves out.
func (c Client) Checks(ctx context.Context, r Repo, sha string) ([]Check, error) {
	out, _, err := c.checks(ctx, r, sha)
	return out, err
}

// AllChecks lists them as Checks does, but fails when it cannot read the statuses either, for what must not miss one
// that failed, such as a merge.
func (c Client) AllChecks(ctx context.Context, r Repo, sha string) ([]Check, error) {
	out, unread, err := c.checks(ctx, r, sha)
	if err == nil {
		err = unread
	}
	return out, err
}

// checks lists the check runs and commit statuses of a commit, every page of them, and says why it could not read the
// statuses, or all of them.
func (c Client) checks(ctx context.Context, r Repo, sha string) ([]Check, error, error) {
	out := []Check{}
	var unread error
	for page, seen := 1, 0; ; page++ {
		var runs struct {
			TotalCount int `json:"total_count"`
			CheckRuns  []struct {
				ID          int64     `json:"id"`
				Name        string    `json:"name"`
				Status      string    `json:"status"`
				Conclusion  string    `json:"conclusion"`
				HTMLURL     string    `json:"html_url"`
				StartedAt   time.Time `json:"started_at"`
				CompletedAt time.Time `json:"completed_at"`
				Output      struct {
					Title   string `json:"title"`
					Summary string `json:"summary"`
				} `json:"output"`
			} `json:"check_runs"`
		}
		path := fmt.Sprintf("/repos/%s/commits/%s/check-runs?per_page=100&page=%d", r, sha, page)
		status, body, err := c.call(ctx, http.MethodGet, path, nil, &runs)
		if err != nil {
			return nil, nil, err
		}
		if status == http.StatusForbidden && page == 1 {
			if app, ok := c.orApp(ctx, r); ok {
				return app.checks(ctx, r, sha)
			}
		}
		if status != http.StatusOK {
			return nil, nil, fmt.Errorf("github: reading the checks of %s@%s: %d %s", r, sha, status, strings.TrimSpace(body))
		}
		for _, cr := range runs.CheckRuns {
			at := cr.CompletedAt
			if at.IsZero() {
				at = cr.StartedAt
			}
			out = append(out, Check{Name: cr.Name, Status: cr.Status, Conclusion: cr.Conclusion, URL: cr.HTMLURL, ID: cr.ID,
				Summary: strings.TrimSpace(cr.Output.Title + "\n" + cr.Output.Summary), At: at})
		}
		seen += len(runs.CheckRuns)
		if len(runs.CheckRuns) == 0 || seen >= runs.TotalCount {
			break
		}
		if page == checkPages {
			unread = fmt.Errorf("github: %s@%s has %d check runs, more than the %d kamar reads", r, sha, runs.TotalCount, seen)
			break
		}
	}
	failed := false
	for page, seen := 1, 0; ; page++ {
		var combined struct {
			State      string `json:"state"`
			TotalCount int    `json:"total_count"`
			Statuses   []struct {
				Context   string    `json:"context"`
				State     string    `json:"state"`
				TargetURL string    `json:"target_url"`
				UpdatedAt time.Time `json:"updated_at"`
			} `json:"statuses"`
		}
		path := fmt.Sprintf("/repos/%s/commits/%s/status?per_page=100&page=%d", r, sha, page)
		status, body, err := c.call(ctx, http.MethodGet, path, nil, &combined)
		switch {
		case err != nil:
			return out, err, nil
		case status != http.StatusOK:
			return out, fmt.Errorf("github: reading the statuses of %s@%s: %d %s", r, sha, status, strings.TrimSpace(body)), nil
		}
		for _, st := range combined.Statuses {
			ck := Check{Name: st.Context, Status: "completed", URL: st.TargetURL, At: st.UpdatedAt}
			switch st.State {
			case "pending":
				ck.Status = "in_progress"
			case "success":
				ck.Conclusion = "success"
			default:
				ck.Conclusion = "failure"
				failed = true
			}
			out = append(out, ck)
		}
		seen += len(combined.Statuses)
		if len(combined.Statuses) == 0 || seen >= combined.TotalCount {
			// GitHub sums them up too: a failure it counts that kamar did not read is one kamar cannot leave out.
			if (combined.State == "failure" || combined.State == "error") && !failed && unread == nil {
				unread = fmt.Errorf("github: a status of %s@%s failed that kamar did not read", r, sha)
			}
			break
		}
		if page == checkPages {
			if unread == nil {
				unread = fmt.Errorf("github: %s@%s has %d statuses, more than the %d kamar reads", r, sha, combined.TotalCount, seen)
			}
			break
		}
	}
	return out, unread, nil
}

// Review is a review of a pull request.
type Review struct {
	Author string    `json:"author"`
	State  string    `json:"state"`
	Body   string    `json:"body,omitempty"`
	At     time.Time `json:"at"`
}

// Reviews lists a pull request's reviews, oldest first.
func (c Client) Reviews(ctx context.Context, r Repo, number int) ([]Review, error) {
	var batch []struct {
		User struct {
			Login string `json:"login"`
		} `json:"user"`
		State       string    `json:"state"`
		Body        string    `json:"body"`
		SubmittedAt time.Time `json:"submitted_at"`
	}
	status, body, err := c.call(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/pulls/%d/reviews?per_page=100", r, number), nil, &batch)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("github: reading the reviews of %s#%d: %d %s", r, number, status, strings.TrimSpace(body))
	}
	out := []Review{}
	for _, b := range batch {
		out = append(out, Review{Author: b.User.Login, State: b.State, Body: b.Body, At: b.SubmittedAt})
	}
	return out, nil
}

// LineComment is a comment on a line of a pull request's diff.
type LineComment struct {
	Author string    `json:"author"`
	Body   string    `json:"body"`
	Path   string    `json:"path"`
	Line   int       `json:"line,omitempty"`
	At     time.Time `json:"at"`
	URL    string    `json:"url"`
}

// LineComments lists the comments on a pull request's diff, oldest first.
func (c Client) LineComments(ctx context.Context, r Repo, number int) ([]LineComment, error) {
	var batch []struct {
		User struct {
			Login string `json:"login"`
		} `json:"user"`
		Body      string    `json:"body"`
		Path      string    `json:"path"`
		Line      int       `json:"line"`
		CreatedAt time.Time `json:"created_at"`
		HTMLURL   string    `json:"html_url"`
	}
	status, body, err := c.call(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/pulls/%d/comments?per_page=100", r, number), nil, &batch)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("github: reading the comments on %s#%d: %d %s", r, number, status, strings.TrimSpace(body))
	}
	out := []LineComment{}
	for _, b := range batch {
		out = append(out, LineComment{Author: b.User.Login, Body: b.Body, Path: b.Path, Line: b.Line, At: b.CreatedAt, URL: b.HTMLURL})
	}
	return out, nil
}

// Merge merges a pull request with a method: merge, squash or rebase.
func (c Client) Merge(ctx context.Context, r Repo, number int, method, sha string) error {
	in := map[string]string{"merge_method": method}
	if sha != "" {
		in["sha"] = sha
	}
	status, body, tries, err := c.ask(ctx, http.MethodPut, fmt.Sprintf("/repos/%s/pulls/%d/merge", r, number), in, nil, networkFailed)
	if err != nil {
		return err
	}
	if status == http.StatusMethodNotAllowed && tries > 1 {
		// A merge whose answer the network lost was done all the same, and GitHub refuses the next try; one refused at
		// the first try was not kamar's, even when somebody else merged it meanwhile.
		if st, serr := c.PullState(ctx, r, number); serr == nil && st.Merged {
			return nil
		}
	}
	if status != http.StatusOK {
		return fmt.Errorf("github: merging %s#%d: %d %s", r, number, status, message(body))
	}
	return nil
}

// SetPullState closes or reopens a pull request.
func (c Client) SetPullState(ctx context.Context, r Repo, number int, state string) error {
	status, body, err := c.call(ctx, http.MethodPatch, fmt.Sprintf("/repos/%s/pulls/%d", r, number), map[string]string{"state": state}, nil)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("github: changing %s#%d: %d %s", r, number, status, message(body))
	}
	return nil
}

// Ready marks a draft pull request ready for review, which GitHub does only through GraphQL.
func (c Client) Ready(ctx context.Context, r Repo, number int) error {
	st, err := c.PullState(ctx, r, number)
	if err != nil {
		return err
	}
	return c.graph(ctx, fmt.Sprintf("marking %s#%d ready", r, number), st.NodeID,
		`mutation($id: ID!) { markPullRequestReadyForReview(input: {pullRequestId: $id}) { pullRequest { isDraft } } }`, nil)
}

// Draft makes a pull request a draft again, by its node.
func (c Client) Draft(ctx context.Context, r Repo, number int, node string) error {
	return c.graph(ctx, fmt.Sprintf("making %s#%d a draft", r, number), node,
		`mutation($id: ID!) { convertPullRequestToDraft(input: {pullRequestId: $id}) { pullRequest { isDraft } } }`, nil)
}

// ReviewDecision is what the reviews of a pull request amount to, by its node: APPROVED, CHANGES_REQUESTED or
// REVIEW_REQUIRED, or nothing where its branch asks for none.
func (c Client) ReviewDecision(ctx context.Context, node string) (string, error) {
	var out struct {
		Node struct {
			ReviewDecision string `json:"reviewDecision"`
		} `json:"node"`
	}
	err := c.graph(ctx, "reading the reviews it needs", node, `query($id: ID!) { node(id: $id) { ... on PullRequest { reviewDecision } } }`, &out)
	return out.Node.ReviewDecision, err
}

// graph asks GraphQL about the node id, and reads the data it answers into data when there is one.
func (c Client) graph(ctx context.Context, what, id, query string, data any) error {
	var out struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	status, body, err := c.call(ctx, http.MethodPost, "/graphql", map[string]any{"query": query, "variables": map[string]string{"id": id}}, &out)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("github: %s: %d %s", what, status, message(body))
	}
	if len(out.Errors) > 0 {
		return fmt.Errorf("github: %s: %s", what, out.Errors[0].Message)
	}
	if data == nil || len(out.Data) == 0 {
		return nil
	}
	return json.Unmarshal(out.Data, data)
}

// Review leaves a review on a pull request: APPROVE, REQUEST_CHANGES or COMMENT, with a body.
func (c Client) ReviewPull(ctx context.Context, r Repo, number int, event, text string) error {
	in := map[string]string{"event": event}
	if text != "" {
		in["body"] = text
	}
	status, body, err := c.callOnce(ctx, http.MethodPost, fmt.Sprintf("/repos/%s/pulls/%d/reviews", r, number), in, nil)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("github: reviewing %s#%d: %d %s", r, number, status, message(body))
	}
	return nil
}

// Comment leaves a comment on a pull request or issue.
func (c Client) Comment(ctx context.Context, r Repo, number int, text string) error {
	status, body, err := c.callOnce(ctx, http.MethodPost, fmt.Sprintf("/repos/%s/issues/%d/comments", r, number), map[string]string{"body": text}, nil)
	if err != nil {
		return err
	}
	if status != http.StatusCreated {
		return fmt.Errorf("github: commenting on %s#%d: %d %s", r, number, status, message(body))
	}
	return nil
}

// message is what GitHub says in an error's body, short.
func message(body string) string {
	// The name of a check comes between quotes of its own.
	var said struct{ Message string }
	if json.Unmarshal([]byte(body), &said) == nil && said.Message != "" {
		return said.Message
	}
	if i := strings.Index(body, `"message":"`); i >= 0 {
		rest := body[i+len(`"message":"`):]
		if j := strings.Index(rest, `"`); j >= 0 {
			return rest[:j]
		}
	}
	return strings.TrimSpace(body)
}
