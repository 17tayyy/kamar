package guard

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
)

// Issue is an error an error tracker saw: one kind of error, however many times it happened. Users is how many users it
// hit; Status its state in the tracker, Regressed whether it came back after it was resolved, and when; FirstRelease
// and LastRelease the releases of its first and last events, and FixedIn the release the tracker says resolves it;
// Environments where it happened, the most frequent first; Linear the identifier of the issue of Linear linked to it in
// the tracker, with its link. Kind is the tracker's API as the issue came: config.TrackerSentry, or config.TrackerOther
// for a tracker that answers in snake_case inside {"data": [...]}.
type Issue struct {
	ID           string
	Title        string
	Culprit      string
	Level        string
	Count        int
	Users        int
	URL          string
	Project      string
	FirstSeen    time.Time
	LastSeen     time.Time
	Status       string
	Regressed    bool
	RegressedAt  time.Time
	FirstRelease string
	LastRelease  string
	FixedIn      string
	Environments []string
	Linear       string
	LinearURL    string
	Kind         string
}

// Tracker reads an error tracker's latest errors.
type Tracker interface {
	Issues(ctx context.Context) ([]Issue, error)
}

// NewTracker reaches the error tracker kamar.yaml describes with its token. Each kind of tracker kamar reads has its
// case here.
func NewTracker(t config.ErrorTracker, token string, hc *http.Client) (Tracker, error) {
	switch t.Kind {
	case "", config.TrackerSentry, config.TrackerOther:
		return sentry{t: t, token: token, http: hc}, nil
	}
	return nil, fix(FixTracker, fmt.Errorf("kamar does not read error trackers of kind %q", t.Kind))
}

// trackerStatus is a tracker that answered with an HTTP error: Code is its status.
type trackerStatus struct {
	Code int
	msg  string
}

func (e trackerStatus) Error() string { return e.msg }

// refusedSearch says whether the tracker refused what kamar asked, as it does with a search it does not take.
func (e trackerStatus) refusedSearch() bool {
	return e.Code == http.StatusBadRequest || e.Code == http.StatusUnprocessableEntity
}

// sentry reads the issues API that trackers compatible with Sentry have, the newest first seen first.
type sentry struct {
	t     config.ErrorTracker
	token string
	http  *http.Client
}

func (s sentry) Issues(ctx context.Context) ([]Issue, error) {
	issues, _, err := s.read(ctx)
	return issues, err
}

// read reads the tracker's issues, and says whether they came inside {"data": [...]}, as no Sentry sends them.
func (s sentry) read(ctx context.Context) ([]Issue, bool, error) {
	q := url.Values{"sort": {"first_seen"}, "limit": {"50"}}
	if search := s.t.Search(); search != "" {
		q.Set("query", search)
	}
	if s.t.Project != "" {
		q.Set("project", s.t.Project)
	}
	if s.t.Environment != "" {
		q.Set("environment", s.t.Environment)
	}
	data, err := s.send(ctx, http.MethodGet, "/api/0/issues/?"+q.Encode(), nil, "reading its issues")
	if err != nil {
		return nil, false, err
	}
	issues, err := readIssues(data, s.base())
	if err != nil {
		return nil, false, fix(FixTracker, fmt.Errorf("%s: its issues are not what kamar reads: %w", s.t.Name, err))
	}
	return issues, strings.HasPrefix(strings.TrimSpace(string(data)), "{"), nil
}

// Issue reads one issue of the tracker whole, by its id: with the environments it happened in and the issue of Linear
// linked to it, which the list of issues does not say.
func (s sentry) Issue(ctx context.Context, id string) (Issue, error) {
	path := "/api/0/issues/" + url.PathEscape(id) + "/"
	if s.t.Environment != "" {
		path += "?" + url.Values{"environment": {s.t.Environment}}.Encode()
	}
	data, err := s.send(ctx, http.MethodGet, path, nil, "reading its issue "+id)
	if err != nil {
		return Issue{}, err
	}
	is, err := readIssue(data, s.base())
	if err != nil {
		return Issue{}, fix(FixTracker, fmt.Errorf("%s: its issue %s is not what kamar reads: %w", s.t.Name, id, err))
	}
	if len(is.Environments) == 0 && s.t.Environment != "" {
		is.Environments = []string{s.t.Environment}
	}
	return is, nil
}

func (s sentry) base() string { return strings.TrimSuffix(s.t.URL, "/") }

// send asks the tracker's API for path, with body as JSON when it has one, and returns what it answered; what says
// what kamar was doing, for its errors.
func (s sentry) send(ctx context.Context, method, path string, body any, what string) ([]byte, error) {
	var in io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		in = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.base()+path, in)
	if err != nil {
		return nil, fix(FixTracker, err)
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	hc := s.http
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", s.t.Name, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", s.t.Name, err)
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, fix(FixToken, trackerStatus{resp.StatusCode, fmt.Sprintf("%s does not take the token in %s: %d", s.t.Name, s.t.Token, resp.StatusCode)})
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		st := trackerStatus{resp.StatusCode, fmt.Sprintf("%s: %s: %d %s", s.t.Name, what, resp.StatusCode, clip(strings.TrimSpace(string(data)), 200))}
		if method == http.MethodGet && st.refusedSearch() {
			return nil, fix(FixSearch, st)
		}
		return nil, st
	}
	return data, nil
}

// issues reads the latest issues of t, with token. A tracker of no kind is taken for Sentry and asked with Sentry's
// search, unless it has its own; if it answers in another tracker's form, or refuses that search, kamar asks it again
// without one, as a tracker of kind TrackerOther, and from then on while kamar runs.
func (r *Runner) issues(ctx context.Context, t config.ErrorTracker, token string) ([]Issue, error) {
	guess := t.Kind == "" && strings.TrimSpace(t.Query) == ""
	id := t.Name + "\x00" + t.URL
	r.mu.Lock()
	other := r.other[id]
	r.mu.Unlock()
	if guess && !other {
		issues, wrapped, err := sentry{t: t, token: token, http: r.HTTP}.read(ctx)
		var st trackerStatus
		if !wrapped && !(errors.As(err, &st) && st.refusedSearch()) {
			return issues, err
		}
		r.mu.Lock()
		if r.other == nil {
			r.other = map[string]bool{}
		}
		r.other[id] = true
		r.mu.Unlock()
		r.say("error tracker %s is not Sentry: kamar asks it for its latest issues with no search", t.Name)
	}
	if guess {
		t.Kind = config.TrackerOther
	}
	tr, err := NewTracker(t, token, r.HTTP)
	if err != nil {
		return nil, err
	}
	return tr.Issues(ctx)
}

// rawIssue is an issue as trackers send it. Sentry sends a list of them in camelCase, with its id and count as text, its
// project as an object and a permalink. Other trackers send the list inside {"data": [...]}, in snake_case, with its id and
// count as numbers, its project as text and no link: their issue's page is issues/<id> under the tracker's URL. One issue
// whole comes as an object of the same form, with what each tracker adds: Sentry, the top values of its tags and the
// annotations that link it to other trackers; the others, the top values of its environments and its links.
type rawIssue struct {
	ID                json.RawMessage `json:"id"`
	Title             string          `json:"title"`
	Culprit           string          `json:"culprit"`
	Level             string          `json:"level"`
	Count             json.RawMessage `json:"count"`
	Permalink         string          `json:"permalink"`
	FirstSeen         time.Time       `json:"firstSeen"`
	LastSeen          time.Time       `json:"lastSeen"`
	SnakeFirstSeen    time.Time       `json:"first_seen"`
	SnakeLastSeen     time.Time       `json:"last_seen"`
	Project           json.RawMessage `json:"project"`
	Status            string          `json:"status"`
	Substatus         string          `json:"substatus"`
	UserCount         json.RawMessage `json:"userCount"`
	SnakeUserCount    json.RawMessage `json:"user_count"`
	FirstRelease      json.RawMessage `json:"firstRelease"`
	LastRelease       json.RawMessage `json:"lastRelease"`
	SnakeFirstRelease json.RawMessage `json:"first_release"`
	SnakeLastRelease  json.RawMessage `json:"last_release"`
	LastRegression    *time.Time      `json:"last_regression"`
	FixedInRelease    json.RawMessage `json:"fixed_in_release"`
	ResolvedInRelease json.RawMessage `json:"resolved_in_release"`
	StatusDetails     struct {
		InRelease string `json:"inRelease"`
	} `json:"statusDetails"`
	Annotations []json.RawMessage `json:"annotations"`
	Links       []struct {
		Provider   string `json:"provider"`
		Identifier string `json:"identifier"`
		URL        string `json:"url"`
	} `json:"links"`
	TopValues map[string][]struct {
		Value string `json:"value"`
	} `json:"top_values"`
	Tags []struct {
		Key       string `json:"key"`
		TopValues []struct {
			Value string `json:"value"`
		} `json:"topValues"`
	} `json:"tags"`
}

// readIssues reads a tracker's list of issues in either form; base is the tracker's URL, for the links of the issues
// that come without one.
func readIssues(data []byte, base string) ([]Issue, error) {
	var raw []rawIssue
	wrapped := strings.HasPrefix(strings.TrimSpace(string(data)), "{")
	if wrapped {
		var page struct {
			Data *[]rawIssue `json:"data"`
		}
		if err := json.Unmarshal(data, &page); err != nil {
			return nil, err
		}
		if page.Data == nil {
			return nil, errors.New(`an object without "data"`)
		}
		raw = *page.Data
	} else if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	out := make([]Issue, 0, len(raw))
	for _, r := range raw {
		is, err := r.issue(base, wrapped)
		if err != nil {
			return nil, err
		}
		out = append(out, is)
	}
	return out, nil
}

// readIssue reads one issue whole, as an object of either form.
func readIssue(data []byte, base string) (Issue, error) {
	var r rawIssue
	if err := json.Unmarshal(data, &r); err != nil {
		return Issue{}, err
	}
	return r.issue(base, !r.SnakeFirstSeen.IsZero())
}

// issue is the issue r is; snake says it came in the form of trackers that are not Sentry.
func (r rawIssue) issue(base string, snake bool) (Issue, error) {
	id := unquote(r.ID)
	if id == "" {
		return Issue{}, errors.New("an issue without its id")
	}
	n, _ := strconv.Atoi(unquote(r.Count))
	is := Issue{ID: id, Title: r.Title, Culprit: r.Culprit, Level: r.Level, Count: n, URL: r.Permalink,
		FirstSeen: r.FirstSeen, LastSeen: r.LastSeen, Status: r.Status, Kind: config.TrackerSentry}
	if snake {
		is.Kind = config.TrackerOther
	}
	if is.FirstSeen.IsZero() {
		is.FirstSeen = r.SnakeFirstSeen
	}
	if is.LastSeen.IsZero() {
		is.LastSeen = r.SnakeLastSeen
	}
	is.Users, _ = strconv.Atoi(cmp.Or(unquote(r.UserCount), unquote(r.SnakeUserCount)))
	is.FirstRelease = cmp.Or(release(r.FirstRelease), release(r.SnakeFirstRelease))
	is.LastRelease = cmp.Or(release(r.LastRelease), release(r.SnakeLastRelease))
	is.FixedIn = cmp.Or(release(r.FixedInRelease), release(r.ResolvedInRelease), r.StatusDetails.InRelease)
	switch {
	case r.LastRegression != nil && !r.LastRegression.IsZero():
		is.Regressed, is.RegressedAt = true, *r.LastRegression
	case r.Substatus == "regressed":
		is.Regressed = true
	}
	var project struct {
		Slug string `json:"slug"`
	}
	if json.Unmarshal(r.Project, &project) == nil {
		is.Project = project.Slug
	} else {
		is.Project = unquote(r.Project)
	}
	if is.URL == "" && snake && base != "" {
		is.URL = base + "/issues/" + url.PathEscape(id)
	}
	for _, v := range r.TopValues["environment"] {
		is.Environments = append(is.Environments, v.Value)
	}
	for _, t := range r.Tags {
		if t.Key == "environment" && len(is.Environments) == 0 {
			for _, v := range t.TopValues {
				is.Environments = append(is.Environments, v.Value)
			}
		}
	}
	for _, l := range r.Links {
		if strings.EqualFold(l.Provider, "linear") && is.Linear == "" {
			is.Linear, is.LinearURL = l.Identifier, l.URL
		}
	}
	for _, a := range r.Annotations {
		var link struct {
			DisplayName string `json:"displayName"`
			URL         string `json:"url"`
		}
		if json.Unmarshal(a, &link) == nil && strings.Contains(link.URL, "linear.app/") && is.Linear == "" {
			is.Linear, is.LinearURL = link.DisplayName, link.URL
		}
	}
	return is, nil
}

// release is a release as trackers send it: its version as text, or an object with its version; null is none.
func release(v json.RawMessage) string {
	var r struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(v, &r) == nil && r.Version != "" {
		return r.Version
	}
	var s string
	if json.Unmarshal(v, &s) == nil {
		return s
	}
	return ""
}

// unquote is a JSON value that is text or a number, as text; null is empty.
func unquote(v json.RawMessage) string {
	var s string
	if json.Unmarshal(v, &s) == nil {
		return s
	}
	if t := strings.TrimSpace(string(v)); t != "null" {
		return t
	}
	return ""
}

// newErrors asks an errors guard's tracker for new errors when it is time, and acts on each it had not seen: a task that
// investigates it and changes nothing, up to its cap a day, or only a notice. Errors first seen before the guard was
// made are not new to the user.
func (r *Runner) newErrors(ctx context.Context, g store.Guard, now time.Time) error {
	cfg := r.config()
	t, ok := cfg.Tracker(g.Source)
	if !ok {
		return fix(FixTracker, fmt.Errorf("kamar.yaml has no error tracker called %q", g.Source))
	}
	if len(g.Repos) == 0 {
		return fix(FixGuard, errors.New("it names no repository for the tasks of its errors"))
	}
	source := g.Repos[0]
	r.mu.Lock()
	if r.polled == nil {
		r.polled = map[string]time.Time{}
	}
	last, polled := r.polled[g.ID]
	if polled && now.Sub(last) < t.Interval() {
		r.mu.Unlock()
		return errNotYet
	}
	r.polled[g.ID] = now
	r.mu.Unlock()
	token := ""
	if r.Secrets != nil {
		token = r.Secrets(source)[t.Token]
	}
	if token == "" {
		return fix(FixSecret, fmt.Errorf("the repository has no secret %s with %s's token", t.Token, t.Name))
	}
	issues, err := r.issues(ctx, t, token)
	if err != nil {
		return err
	}
	slices.SortStableFunc(issues, func(a, b Issue) int { return a.FirstSeen.Compare(b.FirstSeen) })
	name := r.name(ctx, source)
	for _, is := range issues {
		if is.FirstSeen.Before(g.Created) {
			continue
		}
		key := "error:" + t.Name + ":" + is.ID
		if seen, err := r.Store.GuardSaw(g.ID, key); err != nil {
			return err
		} else if seen {
			continue
		}
		run := store.GuardRun{Repo: name, Key: key, Subject: clip(is.Title, 200), Detail: clip(is.Culprit, 200), Who: t.Name, URL: is.URL}
		if g.Start == store.Notify {
			run.Outcome = store.GuardTold
			if _, _, err := r.fire(g, run, nil, now); err != nil {
				return err
			}
			continue
		}
		if why := r.held(now); why != "" {
			// It is not kept: once the plan allows it, the error makes its task.
			return nil
		}
		task, err := r.investigation(ctx, t, token, is, source, g.Machine)
		if err != nil {
			return err
		}
		if _, _, err := r.fire(g, run, task, now); err != nil {
			return err
		}
	}
	return nil
}

// name is a repository's "owner/name" on GitHub, or its folder's name when kamar does not know it.
func (r *Runner) name(ctx context.Context, source string) string {
	if r.GitHub != nil {
		if gr, _, _ := r.GitHub(ctx, source); gr.Owner != "" {
			return gr.String()
		}
	}
	return repoName(source)
}
