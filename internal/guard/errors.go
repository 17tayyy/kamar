package guard

import (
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

// Issue is an error an error tracker saw: one kind of error, however many times it happened.
type Issue struct {
	ID        string
	Title     string
	Culprit   string
	Level     string
	Count     int
	URL       string
	Project   string
	FirstSeen time.Time
	LastSeen  time.Time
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
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(s.t.URL, "/")+"/api/0/issues/?"+q.Encode(), nil)
	if err != nil {
		return nil, false, fix(FixTracker, err)
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.Header.Set("Accept", "application/json")
	hc := s.http
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, false, fmt.Errorf("%s: %w", s.t.Name, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, false, fmt.Errorf("%s: %w", s.t.Name, err)
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, false, fix(FixToken, trackerStatus{resp.StatusCode, fmt.Sprintf("%s does not take the token in %s: %d", s.t.Name, s.t.Token, resp.StatusCode)})
	case resp.StatusCode != http.StatusOK:
		st := trackerStatus{resp.StatusCode, fmt.Sprintf("%s: reading its issues: %d %s", s.t.Name, resp.StatusCode, clip(strings.TrimSpace(string(data)), 200))}
		if st.refusedSearch() {
			return nil, false, fix(FixSearch, st)
		}
		return nil, false, st
	}
	issues, err := readIssues(data, strings.TrimSuffix(s.t.URL, "/"))
	if err != nil {
		return nil, false, fix(FixTracker, fmt.Errorf("%s: its issues are not what kamar reads: %w", s.t.Name, err))
	}
	return issues, strings.HasPrefix(strings.TrimSpace(string(data)), "{"), nil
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
// count as numbers, its project as text and no link: their issue's page is issues/<id> under the tracker's URL.
type rawIssue struct {
	ID             json.RawMessage `json:"id"`
	Title          string          `json:"title"`
	Culprit        string          `json:"culprit"`
	Level          string          `json:"level"`
	Count          json.RawMessage `json:"count"`
	Permalink      string          `json:"permalink"`
	FirstSeen      time.Time       `json:"firstSeen"`
	LastSeen       time.Time       `json:"lastSeen"`
	SnakeFirstSeen time.Time       `json:"first_seen"`
	SnakeLastSeen  time.Time       `json:"last_seen"`
	Project        json.RawMessage `json:"project"`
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
		id := unquote(r.ID)
		if id == "" {
			return nil, errors.New("an issue without its id")
		}
		n, _ := strconv.Atoi(unquote(r.Count))
		is := Issue{ID: id, Title: r.Title, Culprit: r.Culprit, Level: r.Level, Count: n, URL: r.Permalink,
			FirstSeen: r.FirstSeen, LastSeen: r.LastSeen}
		if is.FirstSeen.IsZero() {
			is.FirstSeen = r.SnakeFirstSeen
		}
		if is.LastSeen.IsZero() {
			is.LastSeen = r.SnakeLastSeen
		}
		var project struct {
			Slug string `json:"slug"`
		}
		if json.Unmarshal(r.Project, &project) == nil {
			is.Project = project.Slug
		} else {
			is.Project = unquote(r.Project)
		}
		if is.URL == "" && wrapped && base != "" {
			is.URL = base + "/issues/" + url.PathEscape(id)
		}
		out = append(out, is)
	}
	return out, nil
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
// looks into it and proposes the fix, up to its cap a day, or only a notice. Errors first seen before the guard was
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
		task, err := r.task(g, source, r.errorText(t, is))
		if err != nil {
			return err
		}
		if _, _, err := r.fire(g, run, task, now); err != nil {
			return err
		}
	}
	return nil
}

// errorText is the task that looks into a new error and proposes its fix.
func (r *Runner) errorText(t config.ErrorTracker, is Issue) string {
	var b strings.Builder
	if r.spanish() {
		fmt.Fprintf(&b, "Investiga el error «%s» de %s y propone el arreglo\n\n", clip(is.Title, 120), t.Name)
		fmt.Fprintf(&b, "%s ha visto un error nuevo:\n- Error: %s\n", t.Name, is.Title)
		if is.Culprit != "" {
			fmt.Fprintf(&b, "- Dónde: %s\n", is.Culprit)
		}
		fmt.Fprintf(&b, "- Visto por primera vez: %s; %d veces hasta ahora", is.FirstSeen.UTC().Format(time.RFC3339), is.Count)
		if is.Level != "" {
			fmt.Fprintf(&b, "; nivel %s", is.Level)
		}
		if is.URL != "" {
			fmt.Fprintf(&b, "\n- Enlace: %s", is.URL)
		}
		b.WriteString("\n\nBusca en el código la causa, escribe un test que lo reproduzca y arréglalo. Si no es un fallo del código " +
			"(la configuración, los datos o un servicio de fuera), no cambies nada y explica qué pasa y qué harías.\n")
		return b.String()
	}
	fmt.Fprintf(&b, "Look into the error «%s» from %s and propose the fix\n\n", clip(is.Title, 120), t.Name)
	fmt.Fprintf(&b, "%s saw a new error:\n- Error: %s\n", t.Name, is.Title)
	if is.Culprit != "" {
		fmt.Fprintf(&b, "- Where: %s\n", is.Culprit)
	}
	fmt.Fprintf(&b, "- First seen: %s; %d times so far", is.FirstSeen.UTC().Format(time.RFC3339), is.Count)
	if is.Level != "" {
		fmt.Fprintf(&b, "; level %s", is.Level)
	}
	if is.URL != "" {
		fmt.Fprintf(&b, "\n- Link: %s", is.URL)
	}
	b.WriteString("\n\nFind its cause in the code, write a test that reproduces it and fix it. If it is not the code's fault " +
		"(the configuration, the data or a service outside), change nothing and say what happens and what you would do.\n")
	return b.String()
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
