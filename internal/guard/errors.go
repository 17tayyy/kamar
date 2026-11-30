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
	case "", config.TrackerSentry:
		return sentry{t: t, token: token, http: hc}, nil
	}
	return nil, fmt.Errorf("kamar does not read error trackers of kind %q", t.Kind)
}

// sentry reads the issues API that trackers compatible with Sentry have, the newest first seen first.
type sentry struct {
	t     config.ErrorTracker
	token string
	http  *http.Client
}

func (s sentry) Issues(ctx context.Context) ([]Issue, error) {
	q := url.Values{"query": {s.t.Search()}, "sort": {"first_seen"}, "limit": {"50"}}
	if s.t.Project != "" {
		q.Set("project", s.t.Project)
	}
	if s.t.Environment != "" {
		q.Set("environment", s.t.Environment)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(s.t.URL, "/")+"/api/0/issues/?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.Header.Set("Accept", "application/json")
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
		return nil, fmt.Errorf("%s does not take the token in %s: %d", s.t.Name, s.t.Token, resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("%s: reading its issues: %d %s", s.t.Name, resp.StatusCode, clip(strings.TrimSpace(string(data)), 200))
	}
	var raw []struct {
		ID        string          `json:"id"`
		ShortID   string          `json:"shortId"`
		Title     string          `json:"title"`
		Culprit   string          `json:"culprit"`
		Level     string          `json:"level"`
		Count     json.RawMessage `json:"count"`
		Permalink string          `json:"permalink"`
		FirstSeen time.Time       `json:"firstSeen"`
		LastSeen  time.Time       `json:"lastSeen"`
		Project   struct {
			Slug string `json:"slug"`
		} `json:"project"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("%s: its issues are not what kamar reads: %w", s.t.Name, err)
	}
	out := make([]Issue, 0, len(raw))
	for _, r := range raw {
		n, _ := strconv.Atoi(strings.Trim(string(r.Count), `"`))
		out = append(out, Issue{ID: r.ID, Title: r.Title, Culprit: r.Culprit, Level: r.Level, Count: n, URL: r.Permalink,
			Project: r.Project.Slug, FirstSeen: r.FirstSeen, LastSeen: r.LastSeen})
	}
	return out, nil
}

// newErrors asks an errors guard's tracker for new errors when it is time, and acts on each it had not seen: a task that
// looks into it and proposes the fix, up to its cap a day, or only a notice. Errors first seen before the guard was
// made are not new to the user.
func (r *Runner) newErrors(ctx context.Context, g store.Guard, now time.Time) error {
	cfg := r.config()
	t, ok := cfg.Tracker(g.Source)
	if !ok {
		return fmt.Errorf("kamar.yaml has no error tracker called %q", g.Source)
	}
	if len(g.Repos) == 0 {
		return errors.New("it names no repository for the tasks of its errors")
	}
	source := g.Repos[0]
	r.mu.Lock()
	if r.polled == nil {
		r.polled = map[string]time.Time{}
	}
	last, polled := r.polled[g.ID]
	if polled && now.Sub(last) < t.Interval() {
		r.mu.Unlock()
		return nil
	}
	r.polled[g.ID] = now
	r.mu.Unlock()
	token := ""
	if r.Secrets != nil {
		token = r.Secrets(source)[t.Token]
	}
	if token == "" {
		return fmt.Errorf("the repository has no secret %s with %s's token", t.Token, t.Name)
	}
	tr, err := NewTracker(t, token, r.HTTP)
	if err != nil {
		return err
	}
	issues, err := tr.Issues(ctx)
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
