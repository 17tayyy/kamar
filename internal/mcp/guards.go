package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/guard"
	"github.com/17tayyy/kamar/internal/store"
)

const guardArg = "The guard: its id, the start of it, or its name."

var guardProps = map[string]any{
	"name": str("A short name for it, such as Red main."),
	"kind": enum("What sets it off: ci, the CI of a repository's main branch going red; errors, a new error in an error tracker of "+
		"kamar.yaml; stale_pulls, an open pull request of someone else's, not of a task of kamar's, without activity for some days.",
		store.GuardKinds...),
	"repos": list("The repositories it looks at, as owner/name; none for every repository of kamar's. An errors guard takes one, " +
		"the repository the tasks of its errors work on, whose secrets hold the tracker's token."),
	"start": enum("What it does: auto makes a task that starts as an automatic task of the backlog does; ask makes one that waits for the "+
		"user's OK on the board; notify only tells, by push. A ci guard runs the failed jobs again once before it makes a task, "+
		"unless it only tells. A stale_pulls guard only tells.", "auto", "ask", "notify"),
	"cap": integer(fmt.Sprintf("The most tasks it makes a day in each repository, from 1 to %d; past it, a ci guard tells with no task, and an errors "+
		"guard keeps what comes for when the cap allows. Default 1 for ci and 3 for errors.", store.MaxGuardCap)),
	"machine": str("Where its tasks run: \"server\" for kamar's server, the name of one of the user's computers, or \"any\" for the first of them that can take each; empty for the one kamar's settings give."),
	"source":  str("With errors, the name of the error tracker of kamar.yaml it reads."),
	"days":    integer(fmt.Sprintf("With stale_pulls, how many days without activity a pull request sits before it tells, from 1 to %d; default %d.", store.MaxStaleDays, store.DefaultStaleDays)),
	"on":      boolean("Whether it acts. Default true."),
}

func init() {
	edit := map[string]any{"id": str(guardArg)}
	for k, v := range guardProps {
		if k != "kind" {
			edit[k] = v
		}
	}
	tools = append(tools,
		tool{
			Name:  "list_guards",
			Title: "List the guards",
			Description: "The guards: what kamar does on its own when something happens, the CI of main going red, a new error in an " +
				"error tracker, or someone else's pull request sitting idle. Each with what sets it off, on which repositories, what it does, " +
				"its cap of tasks a day, whether it is on, what keeps it from looking if anything does, and the last time it went off.",
			InputSchema: object(nil, map[string]any{}),
			Annotations: readOnly,
			run:         listGuards,
		},
		tool{
			Name:  "get_guard",
			Title: "Read a guard",
			Description: "A guard whole, with its history: each time it went off, on which repository, about what, and what it did: the task it made, a flaky CI, a CI GitHub did not start for billing, a notice, or no task past its cap. " +
				"For an errors guard, each run says its cause (a new error, a regression or a burst) and its incident: the runs that share one are the errors one " +
				"investigation looks into, the first as task and the rest as added; waiting lists the errors it keeps for when its cap allows, in the order it investigates them.",
			InputSchema: object([]string{"id"}, map[string]any{"id": str(guardArg)}),
			Annotations: readOnly,
			run:         getGuard,
		},
		tool{
			Name:  "add_guard",
			Title: "Add a guard",
			Description: "Have kamar act on its own when something happens: the CI of main going red (it runs the failed jobs again once, " +
				"and makes the task to fix it if they fail again), an error in an error tracker that is new, came back after it was resolved, or bursts (a task that investigates it without changing anything and ends with its report and a decision on what kamar does with it; " +
				"new errors first seen within minutes of each other are one incident, which one task investigates), " +
				"or someone else's pull request sitting idle (a notice with kamar's brief). Each goes off once for the same thing. Only when the user asks.",
			InputSchema: object([]string{"name", "kind"}, guardProps),
			Annotations: writes,
			run:         addGuard,
		},
		tool{
			Name:        "edit_guard",
			Title:       "Change a guard",
			Description: "Change what a guard says: only what is given changes; its kind stays. Only when the user asks.",
			InputSchema: object([]string{"id"}, edit),
			Annotations: idempotent,
			run:         editGuard,
		},
		tool{
			Name:        "switch_guard",
			Title:       "Turn a guard on or off",
			Description: "Turn a guard on or off. Only when the user asks.",
			InputSchema: object([]string{"id", "on"}, map[string]any{"id": str(guardArg), "on": boolean("On or off.")}),
			Annotations: idempotent,
			run:         switchGuard,
		},
		tool{
			Name:  "retry_alert",
			Title: "Try again what kamar stopped",
			Description: "Clear an alert: something of kamar's that runs on its own, such as a guard, failed again and again and kamar stopped " +
				"trying it; this has kamar try it again now. The alerts are in the status, under alerts. Only when the user asks, once they saw to its cause.",
			InputSchema: object([]string{"key"}, map[string]any{"key": str("The alert's key, as the status gives it, such as guard:<id>.")}),
			Annotations: idempotent,
			run:         retryAlert,
		},
		tool{
			Name:        "delete_guard",
			Title:       "Remove a guard",
			Description: "Remove a guard and its history; the tasks it made stay. Only when the user asks.",
			InputSchema: object([]string{"id"}, map[string]any{"id": str(guardArg)}),
			Annotations: stops,
			run:         deleteGuard,
		},
	)
}

// guardView is a guard as the user reads it: its repositories as owner/name, and the plan's threshold its tasks never
// pass.
type guardView struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Kind    string   `json:"kind"`
	Repos   []string `json:"repos"`
	Start   string   `json:"start"`
	Cap     int      `json:"cap,omitempty"`
	Machine string   `json:"machine"`
	On      bool     `json:"on"`
	Source  string   `json:"source,omitempty"`
	Days    int      `json:"days,omitempty"`
	Plan    int      `json:"plan_percent,omitempty"`
	Problem string   `json:"problem,omitempty"`
	// Stopped is the alert that stops it after it failed again and again, until the user sees to it.
	Stopped *store.Alert   `json:"stopped,omitempty"`
	Last    *guardRunView  `json:"last,omitempty"`
	Runs    []guardRunView `json:"runs,omitempty"`
	// Waiting are the errors an errors guard keeps for when its cap allows, in the order it investigates them.
	Waiting []guardRunView `json:"waiting,omitempty"`
	Created time.Time      `json:"created"`
}

// guardRunView is one time a guard went off: what about, and what it did, with where its task stands.
type guardRunView struct {
	Seq     int64     `json:"seq"`
	At      time.Time `json:"at"`
	Repo    string    `json:"repo,omitempty"`
	Outcome string    `json:"outcome"`
	Subject string    `json:"subject,omitempty"`
	Detail  string    `json:"detail,omitempty"`
	Who     string    `json:"who,omitempty"`
	URL     string    `json:"url,omitempty"`
	Task    string    `json:"task,omitempty"`
	State   string    `json:"state,omitempty"`
	// Start is how its task starts, while it is in the backlog: ask when it waits for the user's OK.
	Start   string `json:"start,omitempty"`
	PR      string `json:"pr,omitempty"`
	PRState string `json:"pr_state,omitempty"`
	// Incident, for an errors guard, is the key of the first run of the incident the run is part of: the runs that share
	// it are the errors one investigation looks into. Cause is what set it off (new, regression or burst), and Tasked
	// when the task of a run that waited for the cap was made.
	Incident string    `json:"incident,omitempty"`
	Cause    string    `json:"cause,omitempty"`
	Tasked   time.Time `json:"tasked_at,omitzero"`
}

func (s *Server) guardRunView(r store.GuardRun) guardRunView {
	v := guardRunView{Seq: r.Seq, At: r.At, Repo: r.Repo, Outcome: r.Outcome, Subject: r.Subject, Detail: r.Detail, Who: r.Who, URL: r.URL, Task: r.Task,
		Incident: r.Incident, Cause: r.Cause}
	if !r.TaskedAt.Equal(r.At) {
		v.Tasked = r.TaskedAt
	}
	if r.Task != "" {
		if t, err := s.Store.Glance(r.Task); err == nil {
			v.State, v.PR, v.PRState = string(t.State), t.PRURL, s.prState(t)
			if t.State == store.Backlog {
				v.Start = string(t.Start)
			}
		} else {
			v.State = "removed"
		}
	}
	return v
}

// planPercent is the share of the plan at which kamar starts no new task, the lower of its two windows'.
func (s *Server) planPercent() int {
	l := s.Limits()
	p := l.FiveHour
	if w := l.SevenDay; w > 0 && (p == 0 || w < p) {
		p = w
	}
	return int(p*100 + 0.5)
}

func (s *Server) guardView(ctx context.Context, g store.Guard, runs int) (guardView, error) {
	v := guardView{ID: g.ID, Name: g.Name, Kind: g.Kind, Repos: []string{}, Start: string(g.Start), Cap: g.Cap, Machine: g.Machine, On: g.On,
		Source: g.Source, Days: g.Days, Created: g.Created}
	if g.Start != store.Notify {
		v.Plan = s.planPercent()
	}
	for _, src := range g.Repos {
		v.Repos = append(v.Repos, s.repoOf(ctx, src))
	}
	if g.On {
		v.Problem, _, _ = s.Store.Flag(guard.Problem(g.ID))
		v.Stopped, _ = s.Store.AlertOf(guard.AlertKey(g.ID))
	}
	list, err := s.Store.GuardRuns(g.ID, max(runs, 1))
	if err != nil {
		return v, err
	}
	if len(list) > 0 {
		last := s.guardRunView(list[0])
		v.Last = &last
	}
	if g.Kind == store.GuardErrors {
		waiting, err := s.Store.GuardWaitingRuns(g.ID)
		if err != nil {
			return v, err
		}
		for _, r := range waiting {
			v.Waiting = append(v.Waiting, s.guardRunView(r))
		}
	}
	if runs > 1 {
		v.Runs = []guardRunView{}
		for _, r := range list {
			v.Runs = append(v.Runs, s.guardRunView(r))
		}
	}
	return v, nil
}

// guardInScope says whether a guard looks at a repository of the server's project.
func (s *Server) guardInScope(ctx context.Context, g store.Guard) bool {
	if len(g.Repos) == 0 {
		return true
	}
	for _, src := range g.Repos {
		if s.inScope(ctx, src, "") {
			return true
		}
	}
	return false
}

func (s *Server) guard(ctx context.Context, ref string) (store.Guard, error) {
	g, err := s.Store.GetGuard(ref)
	if err != nil {
		return g, err
	}
	if !s.guardInScope(ctx, g) {
		return g, fmt.Errorf("%w: %s", store.ErrNoGuard, ref)
	}
	return g, nil
}

func listGuards(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	all, err := s.Store.Guards()
	if err != nil {
		return nil, err
	}
	out := []guardView{}
	for _, g := range all {
		if !s.guardInScope(ctx, g) {
			continue
		}
		v, err := s.guardView(ctx, g, 1)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func getGuard(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		ID string `json:"id"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	g, err := s.guard(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	return s.guardView(ctx, g, 30)
}

type guardArgs struct {
	ID      string    `json:"id"`
	Name    *string   `json:"name"`
	Kind    string    `json:"kind"`
	Repos   *[]string `json:"repos"`
	Start   *string   `json:"start"`
	Cap     *int      `json:"cap"`
	Machine *string   `json:"machine"`
	Source  *string   `json:"source"`
	Days    *int      `json:"days"`
	On      *bool     `json:"on"`
}

// applyGuard puts what a says on g.
func (s *Server) applyGuard(ctx context.Context, g *store.Guard, a guardArgs) error {
	if a.Name != nil {
		g.Name = *a.Name
	}
	if a.Repos != nil {
		g.Repos = []string{}
		for _, ref := range *a.Repos {
			if strings.TrimSpace(ref) == "" {
				continue
			}
			r, err := s.configured(ctx, ref)
			if err != nil {
				return err
			}
			g.Repos = append(g.Repos, r.Source)
		}
	}
	if a.Start != nil {
		start, err := store.ParseGuardStart(*a.Start)
		if err != nil {
			return err
		}
		g.Start = start
	}
	if a.Cap != nil {
		// Said as 0 it is no cap, and not the usual one, as one that is not said.
		if g.Cap = *a.Cap; g.Cap == 0 && g.Kind != store.GuardStale {
			g.Cap = -1
		}
	}
	if a.Machine != nil {
		m := strings.TrimSpace(*a.Machine)
		if m != "" && !strings.EqualFold(m, "server") {
			name, err := s.Machine(m)
			if err != nil {
				return err
			}
			m = name
		} else if m != "" {
			m = "server"
		}
		g.Machine = m
	}
	if a.Source != nil {
		g.Source = strings.TrimSpace(*a.Source)
		if _, ok := s.Config.Get().Tracker(g.Source); g.Source != "" && !ok {
			var names []string
			for _, t := range s.Config.Get().Errors {
				names = append(names, t.Name)
			}
			if len(names) == 0 {
				return errors.New("kamar.yaml has no error trackers yet: add one under error_trackers, or in Settings")
			}
			return fmt.Errorf("%q is not an error tracker of kamar.yaml, which are %s", g.Source, strings.Join(names, ", "))
		}
	}
	if a.Days != nil {
		if g.Days = *a.Days; g.Days == 0 && g.Kind == store.GuardStale {
			g.Days = -1
		}
	}
	if a.On != nil {
		g.On = *a.On
	}
	return nil
}

func addGuard(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a guardArgs
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	g := store.NewGuard(strings.ToLower(strings.TrimSpace(a.Kind)))
	if g.Start == "" {
		return nil, fmt.Errorf("kind %q: say %s", a.Kind, strings.Join(store.GuardKinds, ", "))
	}
	if err := s.applyGuard(ctx, &g, a); err != nil {
		return nil, err
	}
	g, err := s.Store.AddGuard(g)
	if err != nil {
		return nil, err
	}
	return s.guardView(ctx, g, 1)
}

func editGuard(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a guardArgs
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	g, err := s.guard(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	// As in editSchedule, looked up before.
	seen := g
	if err := s.applyGuard(ctx, &seen, a); err != nil {
		return nil, err
	}
	again := false
	g, err = s.Store.ChangeGuard(g.ID, func(g *store.Guard) error {
		was := *g
		if err := s.applyGuard(ctx, g, a); err != nil {
			return err
		}
		again = g.Source != was.Source || g.On != was.On || !sameRepos(g.Repos, was.Repos)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// Another tracker or other repositories may be what it needed, and one turned on is asked to look: only then it does.
	if again {
		if _, err := s.Store.ClearAlert(guard.AlertKey(g.ID)); err != nil {
			return nil, err
		}
	}
	return s.guardView(ctx, g, 1)
}

// sameRepos says whether a guard looks at the same repositories, in whatever order they are said.
func sameRepos(a, b []string) bool {
	return !slices.ContainsFunc(a, func(r string) bool { return !slices.Contains(b, r) }) &&
		!slices.ContainsFunc(b, func(r string) bool { return !slices.Contains(a, r) })
}

func switchGuard(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		ID string `json:"id"`
		On *bool  `json:"on"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if a.On == nil {
		return nil, errors.New("say on true or false")
	}
	return editGuard(ctx, s, mustJSON(map[string]any{"id": a.ID, "on": *a.On}))
}

func deleteGuard(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		ID string `json:"id"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	g, err := s.guard(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	if err := s.Store.DeleteGuard(g.ID); err != nil {
		return nil, err
	}
	if _, err := s.Store.ClearAlert(guard.AlertKey(g.ID)); err != nil {
		return nil, err
	}
	return map[string]any{"id": g.ID, "removed": true}, nil
}

// guardNotice is a time a guard went off in the last week, as the user is told of it.
type guardNotice struct {
	guardRunView
	Guard string `json:"guard"`
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Days  int    `json:"days,omitempty"`
}

// guardNotices are the times the guards went off since since, newest first, of the repositories of the server's
// project that are still kamar's.
func (s *Server) guardNotices(ctx context.Context, since time.Time) ([]guardNotice, error) {
	runs, err := s.Store.GuardRunsSince(since)
	if err != nil {
		return nil, err
	}
	guards := map[string]store.Guard{}
	var out []guardNotice
	for i := len(runs) - 1; i >= 0; i-- {
		r := runs[i]
		g, ok := guards[r.Guard]
		if !ok {
			if g, err = s.Store.GetGuard(r.Guard); err != nil {
				continue
			}
			guards[r.Guard] = g
		}
		if r.Repo != "" && (!s.inScope(ctx, "", r.Repo) || !s.isConfigured(ctx, r.Repo)) {
			continue
		}
		out = append(out, guardNotice{guardRunView: s.guardRunView(r), Guard: g.ID, Name: g.Name, Kind: g.Kind, Days: g.Days})
	}
	return out, nil
}

func retryAlert(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Key string `json:"key"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	was, err := s.Store.AlertOf(a.Key)
	if err != nil {
		return nil, err
	}
	if was == nil && strings.HasPrefix(a.Key, store.AlertNoRoom+":") {
		return nil, errors.New("nothing to try again: the alert goes on its own once there is room on the disk")
	}
	if was == nil {
		return nil, fmt.Errorf("no alert %q: what it named runs already", a.Key)
	}
	if was.Kind == store.AlertGuard {
		if _, err := s.guard(ctx, was.Ref); err != nil {
			return nil, err
		}
	} else if !s.alertInScope(ctx, *was) {
		// One of another project's is not this session's to try again, as alerts does not show it.
		return nil, fmt.Errorf("no alert %q: what it named runs already", a.Key)
	}
	if _, err := s.Store.ClearAlert(a.Key); err != nil {
		return nil, err
	}
	return map[string]any{"key": a.Key, "cleared": true}, nil
}

// alertInScope says whether an alert, but a guard's, is of the server's project: of one of its repositories, of a GitHub
// token of the owner of one of them, or of what every project shares.
func (s *Server) alertInScope(ctx context.Context, a store.Alert) bool {
	if a.Repo != "" {
		return s.inScope(ctx, "", a.Repo)
	}
	if a.Kind == store.AlertSecretLeak {
		return s.inScope(ctx, a.Source, "")
	}
	if a.Kind != store.AlertGitHubToken || a.Name == "" || s.Project == "" {
		return true
	}
	for _, r := range s.repos() {
		if owner, _, ok := strings.Cut(s.repoOf(ctx, r.Source), "/"); ok && strings.EqualFold(owner, a.Name) {
			return true
		}
	}
	return false
}

// alerts are the alerts raised, of the guards, the repositories and the tokens of the server's project.
func (s *Server) alerts(ctx context.Context) ([]store.Alert, error) {
	all, err := s.Store.Alerts()
	if err != nil {
		return nil, err
	}
	out := []store.Alert{}
	for _, a := range all {
		if a.Kind == store.AlertGuard {
			if _, err := s.guard(ctx, a.Ref); err != nil {
				continue
			}
		} else if !s.alertInScope(ctx, a) {
			continue
		}
		if a.Kind == store.AlertNotesReviewer && s.Project != "" {
			// Its error names notes of any project, and the user's own.
			a.Why = ""
		}
		out = append(out, a)
	}
	return out, nil
}
