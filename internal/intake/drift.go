package intake

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/linear"
	"github.com/17tayyy/kamar/internal/store"
)

// How a task and its issue no longer say the same.
const (
	// IssueClosed is a task still to finish whose issue is closed or cancelled.
	IssueClosed = "issue_closed"
	// IssueOpen is an issue still open whose task merged its pull request.
	IssueOpen = "issue_open"
)

// Drift is a task that no longer agrees with its issue: What is IssueClosed or IssueOpen, and State the issue's, in
// its tracker's words.
type Drift struct {
	Task  string `json:"task"`
	Issue string `json:"issue"`
	What  string `json:"what"`
	State string `json:"issue_state"`
	URL   string `json:"issue_url,omitempty"`
}

// Drifts compares each task with its issue, of Linear or GitHub, and keeps those that no longer agree for the user to
// settle: it changes neither. Linear fails when kamar has no key.
type Drifts struct {
	Store  *store.Store
	Config *config.Live
	Linear func() (linear.Client, error)
	GitHub func(ctx context.Context, source string) (github.Repo, github.Client, error)
}

// mergedFor is how long after its pull request merged a task is still compared with its issue, unless its issue was
// already found open: that one is until it is settled.
const mergedFor = 30 * 24 * time.Hour

const driftFlag = "issue_drift"

var githubIssue = regexp.MustCompile(`^([\w.-]+/[\w.-]+)#([0-9]+)$`)

// Check reads the issue of every task that may have drifted from it and keeps those that did. One it cannot read stays
// as the last check left it, and one its tracker no longer has, or of a repository kamar no longer has, is left out.
func (d *Drifts) Check(ctx context.Context) error {
	last, err := kept(d.Store)
	if err != nil {
		return err
	}
	tasks, err := candidates(d.Store, last, time.Now())
	if err != nil {
		return err
	}
	read, err := d.read(ctx, tasks)
	found := []Drift{}
	for _, c := range tasks {
		i, ok := read[c.task.Issue]
		if !ok {
			if k := slices.IndexFunc(last, func(o Drift) bool { return o.Task == c.task.ID && o.What == c.what }); k >= 0 {
				found = append(found, last[k])
			}
			continue
		}
		if !i.gone && i.closed == (c.what == IssueClosed) {
			found = append(found, Drift{Task: c.task.ID, Issue: c.task.Issue, What: c.what, State: i.state, URL: i.url})
		}
	}
	b, merr := json.Marshal(found)
	if merr != nil {
		return errors.Join(err, merr)
	}
	if err != nil {
		err = fmt.Errorf("comparing the tasks with their issues: %w", err)
	}
	return errors.Join(err, d.Store.SetFlag(driftFlag, string(b)))
}

func kept(s *store.Store) ([]Drift, error) {
	raw, _, err := s.Flag(driftFlag)
	if err != nil || raw == "" {
		return nil, err
	}
	var out []Drift
	return out, json.Unmarshal([]byte(raw), &out)
}

// Drifted are the tasks the last check found to disagree with their issue, without those that went on since: one that
// ended or was cancelled, or that another task of its issue followed.
func Drifted(s *store.Store) ([]Drift, error) {
	last, err := kept(s)
	if err != nil {
		return nil, err
	}
	var out []Drift
	for _, o := range last {
		t, err := s.Get(o.Task)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		latest, err := s.LatestForIssue(t.Issue)
		if err != nil {
			return nil, err
		}
		if t.Issue == o.Issue && mayDrift(t, latest == t.ID, o.What == IssueOpen) {
			out = append(out, o)
		}
	}
	return out, nil
}

// mayDrift says whether a task may disagree with its issue: one still to finish, with an issue closed, or one whose
// pull request merged, with an issue open. Of the tasks of an issue that ended, only its latest may: the issue goes on
// with that one. One cancelled with no pull request merged is not it.
func mayDrift(t store.Task, latest, merged bool) bool {
	switch t.State {
	case store.Backlog, store.Queued, store.Running, store.Waiting:
		return !merged
	case store.NeedsHuman, store.NotDone, store.Failed:
		return latest
	}
	return latest && merged
}

// candidate is a task and how it may disagree with its issue.
type candidate struct {
	task store.Task
	what string
}

// candidates are the tasks that may disagree with their issue, those whose pull request merged only for mergedFor or
// while last, what the check before found, has them.
func candidates(s *store.Store, last []Drift, now time.Time) ([]candidate, error) {
	tasks, err := s.TasksWithIssue()
	if err != nil {
		return nil, err
	}
	byTask, byURL, err := s.Merges()
	if err != nil {
		return nil, err
	}
	var out []candidate
	seen := map[string]bool{}
	for _, t := range tasks {
		if !identifier.MatchString(t.Issue) && !githubIssue.MatchString(t.Issue) {
			continue
		}
		merged, ok := byTask[t.ID]
		if !ok && t.PRURL != "" {
			merged, ok = byURL[t.PRURL]
		}
		if t.State == store.Cancelled && !ok {
			continue
		}
		latest := !seen[t.Issue]
		seen[t.Issue] = true
		if !mayDrift(t, latest, ok) {
			continue
		}
		if ok && now.Sub(merged) >= mergedFor && !slices.ContainsFunc(last, func(o Drift) bool { return o.Task == t.ID && o.What == IssueOpen }) {
			continue
		}
		c := candidate{t, IssueClosed}
		if ok {
			c.what = IssueOpen
		}
		out = append(out, c)
	}
	return out, nil
}

// issueNow is an issue as its tracker has it: gone, when it answers that it has none.
type issueNow struct {
	gone       bool
	closed     bool
	state, url string
}

// read is each issue of the tasks as its tracker has it now, without those it could not read, which its error says.
func (d *Drifts) read(ctx context.Context, tasks []candidate) (map[string]issueNow, error) {
	out := map[string]issueNow{}
	var ids, refs []string
	for _, c := range tasks {
		to := &ids
		if githubIssue.MatchString(c.task.Issue) {
			to = &refs
		}
		if !slices.Contains(*to, c.task.Issue) {
			*to = append(*to, c.task.Issue)
		}
	}
	return out, errors.Join(d.readLinear(ctx, ids, out), d.readGitHub(ctx, refs, out))
}

func (d *Drifts) readLinear(ctx context.Context, ids []string, out map[string]issueNow) error {
	if len(ids) == 0 {
		return nil
	}
	c, err := d.Linear()
	if err != nil {
		// Without a key there is nothing to compare with.
		return nil
	}
	got, err := c.Closings(ctx, ids)
	if err != nil {
		return err
	}
	for _, id := range ids {
		i, ok := got[id]
		closed := i.Type == "completed" || i.Type == "canceled" || i.Type == "duplicate"
		out[id] = issueNow{gone: !ok, closed: closed, state: i.State, url: i.URL}
	}
	return nil
}

func (d *Drifts) readGitHub(ctx context.Context, refs []string, out map[string]issueNow) error {
	if len(refs) == 0 {
		return nil
	}
	var errs []error
	// known are the repositories kamar has, and all is false when it could not tell which one of them is.
	known, all := map[string]bool{}, true
	for _, r := range d.Config.Get().Repos {
		gr, client, err := d.GitHub(ctx, r.Source)
		if gr.Name == "" {
			all = false
			continue
		}
		known[strings.ToLower(gr.String())] = true
		if err != nil {
			continue
		}
		for _, ref := range refs {
			m := githubIssue.FindStringSubmatch(ref)
			if _, ok := out[ref]; ok || !strings.EqualFold(m[1], gr.String()) {
				continue
			}
			n, err := strconv.Atoi(m[2])
			if err != nil {
				continue
			}
			i, err := client.Issue(ctx, gr, n)
			if errors.Is(err, github.ErrNoIssue) {
				// It is gone only when the token may read the others.
				if _, lerr := client.Issues(ctx, gr, 1); lerr == nil {
					out[ref] = issueNow{gone: true}
					continue
				}
			}
			if err != nil {
				errs = append(errs, err)
				continue
			}
			out[ref] = issueNow{closed: i.State == "closed", state: i.State, url: i.URL}
		}
	}
	for _, ref := range refs {
		if all && !known[strings.ToLower(githubIssue.FindStringSubmatch(ref)[1])] {
			out[ref] = issueNow{gone: true}
		}
	}
	return errors.Join(errs...)
}
