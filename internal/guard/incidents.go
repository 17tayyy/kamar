package guard

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
)

// IncidentWindow is how close the tracker first saw new errors of one repository for kamar to take them for one
// incident, which one investigation looks into: each within this of another of the incident.
const IncidentWindow = 15 * time.Minute

// RegressedFor is how long an error that came back stays regressed in a tracker that says neither when nor in which
// release: within it, kamar takes it for the same regression.
const RegressedFor = 7 * Day

// MinBurst is the fewest events in an hour that make an open error a burst, however few it had the day before.
const MinBurst = 10

// incidentIssue is an issue an errors guard went off for, as it keeps it with its run: what set it off and, for a
// burst, its events in the last hour and in the day before it.
type incidentIssue struct {
	Issue
	Cause     string `json:"cause"`
	LastHour  int    `json:"last_hour,omitempty"`
	DayBefore int    `json:"day_before,omitempty"`
}

// trigger is an issue that sets an errors guard off now, by its key, and when the tracker saw what set it off.
type trigger struct {
	incidentIssue
	key  string
	when time.Time
}

// ref is an issue of tracker t as the store keeps it, "tracker:id".
func ref(t config.ErrorTracker, id string) string { return t.Name + ":" + id }

// newErrors asks an errors guard's tracker for its errors when it is time, and acts on what sets it off: an error first
// seen since the guard was made, one that was resolved and came back, and one that is open and bursts. New errors the
// tracker first saw close together are one incident, which one task investigates. Up to its cap a day, each incident
// makes its task; past it, it waits, and makes it once the cap allows, in the order they came. A guard that only tells
// tells of each.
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
	triggers, err := r.triggers(g, t, issues, now)
	if err != nil {
		return err
	}
	counts := map[string]int{}
	for _, is := range issues {
		counts[ref(t, is.ID)] = is.Count
	}
	if err := r.Store.KeepGuardCounts(g.ID, now, counts); err != nil {
		return err
	}
	name := r.name(ctx, source)
	if g.Start == store.Notify {
		for _, tr := range triggers {
			run := tr.run(t, name)
			run.Outcome = store.GuardTold
			if _, _, err := r.fire(g, run, nil, now); err != nil {
				return err
			}
		}
		return nil
	}
	if why := r.held(now); why != "" {
		// It is not kept: once the plan allows it, what set the guard off makes its task.
		return nil
	}
	if err := r.startWaiting(g, t, source, now); err != nil {
		return err
	}
	for _, tr := range triggers {
		if err := r.act(ctx, g, t, token, source, name, tr, now); err != nil {
			return err
		}
	}
	return nil
}

// triggers are the issues that set g off at now, in the order the tracker saw what did: new errors, errors that came
// back after they were resolved, and open errors that burst.
func (r *Runner) triggers(g store.Guard, t config.ErrorTracker, issues []Issue, now time.Time) ([]trigger, error) {
	var out []trigger
	for _, is := range issues {
		id := ref(t, is.ID)
		key := "error:" + id
		if !is.FirstSeen.Before(g.Created) {
			seen, err := r.Store.GuardSaw(g.ID, key)
			if err != nil {
				return nil, err
			}
			if !seen {
				out = append(out, trigger{incidentIssue{Issue: is, Cause: store.CauseNew}, key, is.FirstSeen})
				continue
			}
		}
		last, ran, err := r.Store.LastGuardRunOf(g.ID, id, "")
		if err != nil {
			return nil, err
		}
		if is.Regressed {
			when, at := is.RegressedAt, stamp(is.RegressedAt)
			if when.IsZero() {
				// The tracker does not say when: the release it came back in tells one coming back from another, and
				// without one, the day it was last seen does, so that each time it comes back after its last run of
				// the guard goes off again.
				when, at = is.LastSeen, is.LastRelease
				if at == "" {
					at = is.LastSeen.UTC().Format(time.DateOnly)
					// An error the tracker keeps as regressed while it happens is one regression, not one a day.
					if back, ok, err := r.Store.LastGuardRunOf(g.ID, id, store.CauseRegression); err != nil {
						return nil, err
					} else if ok && now.Sub(back.At) < RegressedFor {
						when = time.Time{}
					}
				}
			}
			key := "regression:" + id + "@" + at
			if !when.IsZero() && !when.Before(g.Created) && (!ran || last.At.Before(when)) {
				seen, err := r.Store.GuardSaw(g.ID, key)
				if err != nil {
					return nil, err
				}
				if !seen {
					out = append(out, trigger{incidentIssue{Issue: is, Cause: store.CauseRegression}, key, when})
					continue
				}
			}
		}
		if is.Status == "resolved" || is.Status == "resolved_next" || is.Status == "ignored" || is.Status == "silenced" {
			continue
		}
		hour, day, burst, err := r.burst(g, id, is.Count, now)
		if err != nil {
			return nil, err
		}
		if !burst {
			continue
		}
		if b, ok, err := r.Store.LastGuardRunOf(g.ID, id, store.CauseBurst); err != nil {
			return nil, err
		} else if ok && now.Sub(b.At) < Day {
			continue
		}
		out = append(out, trigger{incidentIssue{Issue: is, Cause: store.CauseBurst, LastHour: hour, DayBefore: day},
			"burst:" + id + "@" + stamp(now), now})
	}
	slices.SortStableFunc(out, func(a, b trigger) int { return a.when.Compare(b.when) })
	return out, nil
}

// burst says whether an issue that has count events at now had more in its last hour than in the whole day before, and
// at least MinBurst, as the counts the guard kept say: it needs one from about an hour ago and one from a day before.
func (r *Runner) burst(g store.Guard, id string, count int, now time.Time) (hour, day int, ok bool, err error) {
	before, at, found, err := r.Store.GuardCountAt(g.ID, id, now.Add(-time.Hour))
	if err != nil || !found || now.Sub(at) > 2*time.Hour {
		return 0, 0, false, err
	}
	dayBefore, _, found, err := r.Store.GuardCountAt(g.ID, id, at.Add(-Day))
	if err != nil || !found {
		return 0, 0, false, err
	}
	hour, day = count-before, before-dayBefore
	return hour, day, hour >= MinBurst && hour > day, nil
}

// run is what the guard keeps of tr, in the repository name.
func (tr trigger) run(t config.ErrorTracker, name string) store.GuardRun {
	data, _ := json.Marshal(tr.incidentIssue)
	return store.GuardRun{Repo: name, Key: tr.key, Subject: clip(tr.Title, 200), Detail: clip(tr.Culprit, 200), Who: t.Name, URL: tr.URL,
		Cause: tr.Cause, Issue: ref(t, tr.ID), Seen: tr.when, Data: string(data)}
}

// act acts on what set g off: a new error joins the incident of the new errors the tracker first saw close to it, while
// its task waits or runs, and else opens one, as an error that came back or bursts does.
func (r *Runner) act(ctx context.Context, g store.Guard, t config.ErrorTracker, token, source, name string, tr trigger, now time.Time) error {
	if tr.Cause == store.CauseNew {
		head, near, err := r.Store.IncidentNear(g.ID, tr.FirstSeen, IncidentWindow)
		if err != nil {
			return err
		}
		if near {
			joined, err := r.join(g, t, name, head, tr, now)
			if err != nil || joined {
				return err
			}
		}
	}
	tr.incidentIssue = r.whole(ctx, t, token, tr.incidentIssue)
	run := tr.run(t, name)
	task, err := r.incidentTask(source, g.Machine, t, []incidentIssue{tr.incidentIssue})
	if err != nil {
		return err
	}
	if run.At.IsZero() {
		run.At = now
	}
	got, fresh, err := r.Store.OpenIncident(g, run, task, now.Add(-Day))
	if err != nil || !fresh {
		return err
	}
	switch got.Outcome {
	case store.GuardTask:
		r.say("guard %s on %s made task %s: %s", g.Name, got.Repo, got.Task, got.Subject)
	case store.GuardWaiting:
		r.say("guard %s on %s keeps %s for later, as it made %d tasks today", g.Name, got.Repo, got.Subject, g.Cap)
	}
	return nil
}

// join has tr join the incident whose first run is head, while the incident waits for the cap or its task has not
// started or runs: a task that waits to run then lists it too, and a running task's agent is told of it as it works.
// It says whether it joined; an error that can reach no task of its incident, such as one whose agent waits for the
// user, does not join it, and opens an investigation of its own.
func (r *Runner) join(g store.Guard, t config.ErrorTracker, name string, head store.GuardRun, tr trigger, now time.Time) (bool, error) {
	run := tr.run(t, name)
	run.At = now
	if head.Outcome == store.GuardWaiting {
		got, fresh, err := r.Store.JoinIncident(g, run, head)
		if err != nil || !fresh {
			return fresh, err
		}
		if got.Outcome == store.GuardWaiting {
			r.say("guard %s on %s keeps %s with its incident, which waits for the cap", g.Name, got.Repo, got.Subject)
			return true, nil
		}
		// The incident got its task meanwhile: it lists what it had then.
		return true, nil
	}
	if head.Task == "" {
		return false, nil
	}
	task, err := r.Store.Get(head.Task)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	reached := false
	if task.State == store.Backlog || task.State == store.Queued {
		before, err := r.Store.IncidentRuns(g.ID, head.Incident)
		if err != nil {
			return false, err
		}
		items := issuesOf(before)
		if reached, err = r.Store.SetGuardTaskText(task.ID, r.incidentText(t, items), r.incidentText(t, append(items, tr.incidentIssue))); err != nil {
			return false, err
		}
		if !reached {
			// The user edited it: what joined goes at its end.
			if reached, err = r.Store.AddToGuardTask(task.ID, r.joinedText(tr.Issue)); err != nil {
				return false, err
			}
		}
	}
	if !reached {
		// It runs, or it started since kamar read it: its agent reads it as it works.
		if reached, err = r.Store.TellTaskForKamar(task.ID, r.toldText(tr.Issue)); err != nil {
			return false, err
		}
	}
	if !reached {
		return false, nil
	}
	got, fresh, err := r.Store.JoinIncident(g, run, head)
	if err != nil || !fresh {
		return fresh, err
	}
	r.say("guard %s on %s added %s to task %s, of the same incident", g.Name, got.Repo, got.Subject, got.Task)
	return true, nil
}

// startWaiting makes the tasks of the incidents of g that wait for its cap, the oldest first, as long as the cap allows.
func (r *Runner) startWaiting(g store.Guard, t config.ErrorTracker, source string, now time.Time) error {
	heads, err := r.Store.WaitingIncidents(g.ID)
	if err != nil {
		return err
	}
	for _, head := range heads {
		runs, err := r.Store.IncidentRuns(g.ID, head.Incident)
		if err != nil {
			return err
		}
		task, err := r.incidentTask(source, g.Machine, t, issuesOf(runs))
		if err != nil {
			return err
		}
		id, made, err := r.Store.StartIncident(g, head, *task, now, now.Add(-Day))
		if err != nil {
			return err
		}
		if !made {
			// The rest wait behind it.
			return nil
		}
		r.say("guard %s on %s made task %s, which waited for the cap: %s", g.Name, head.Repo, id, head.Subject)
	}
	return nil
}

// issuesOf are the issues the runs of an incident kept, in their order.
func issuesOf(runs []store.GuardRun) []incidentIssue {
	var out []incidentIssue
	for _, run := range runs {
		var is incidentIssue
		if json.Unmarshal([]byte(run.Data), &is) != nil || is.ID == "" {
			is = incidentIssue{Issue: Issue{ID: strings.TrimPrefix(run.Issue, run.Who+":"), Title: run.Subject, Culprit: run.Detail, URL: run.URL,
				FirstSeen: run.Seen}, Cause: cmp.Or(run.Cause, store.CauseNew)}
		}
		out = append(out, is)
	}
	return out
}

// whole is the issue as kamar reads it whole, with what only the list said; for one that came back, with what the
// tracker's history of it says. When kamar cannot, it is what the list said.
func (r *Runner) whole(ctx context.Context, t config.ErrorTracker, token string, is incidentIssue) incidentIssue {
	s := sentry{t: t, token: token, http: r.HTTP}
	if whole, err := s.Issue(ctx, is.ID); err == nil {
		is.Issue = fill(whole, is.Issue)
	}
	if is.Cause == store.CauseRegression {
		if lines, err := s.history(ctx, is.ID); err == nil && len(lines) > 0 {
			is.History = lines
		}
	}
	return is
}

// incidentTask is the task that investigates the issues of an incident of tracker t in the repository source: the
// first is the one it acts on as the user decides.
func (r *Runner) incidentTask(source, machine string, t config.ErrorTracker, items []incidentIssue) (*store.Task, error) {
	task, err := r.reportTask(source, machine, t, items[0].Issue)
	if err != nil {
		return nil, err
	}
	task.Text = r.incidentText(t, items)
	return task, nil
}

// history reads what the tracker's history of issue id says happened to it, a line each, the oldest first.
func (s sentry) history(ctx context.Context, id string) ([]string, error) {
	data, err := s.send(ctx, http.MethodGet, "/api/0/issues/"+url.PathEscape(id)+"/history/", nil, "reading the history of its issue "+id)
	if err != nil {
		return nil, err
	}
	var list []map[string]any
	if json.Unmarshal(data, &list) != nil {
		var page struct {
			Data    []map[string]any `json:"data"`
			Results []map[string]any `json:"results"`
		}
		if err := json.Unmarshal(data, &page); err != nil {
			return nil, err
		}
		list = append(page.Data, page.Results...)
	}
	return historyLines(list), nil
}

// maxHistory is how many of the latest entries of an issue's history a task carries.
const maxHistory = 12

// historyLines are entries of an issue's history as trackers send them, a line each, the oldest first: when, what
// happened, and what it says of it, such as a release or a note.
func historyLines(entries []map[string]any) []string {
	type line struct {
		at   time.Time
		text string
	}
	var lines []line
	for _, e := range entries {
		when := text(e, "at", "date", "dateCreated", "date_created", "created_at", "timestamp", "time")
		what := text(e, "type", "action", "kind", "event", "status")
		var details []string
		for _, keys := range [][]string{{"status", "substatus"}, {"version", "release", "in_release", "inRelease"},
			{"text", "message", "note", "comment", "description"}, {"user", "actor", "by"}} {
			for _, m := range []map[string]any{e, sub(e, "data"), sub(e, "release")} {
				if d := text(m, keys...); d != "" && d != what && !slices.Contains(details, d) {
					details = append(details, d)
				}
			}
		}
		if what == "" && len(details) == 0 {
			continue
		}
		at, _ := time.Parse(time.RFC3339, when)
		s := cmp.Or(what, "?")
		if len(details) > 0 {
			s += ": " + clip(strings.Join(details, " · "), 300)
		}
		if when != "" {
			s = when + " " + s
		}
		lines = append(lines, line{at, s})
	}
	slices.SortStableFunc(lines, func(a, b line) int { return a.at.Compare(b.at) })
	if len(lines) > maxHistory {
		lines = lines[len(lines)-maxHistory:]
	}
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		out = append(out, l.text)
	}
	return out
}

// text is the first of keys m has as text or a number, trimmed.
func text(m map[string]any, keys ...string) string {
	for _, k := range keys {
		switch v := m[k].(type) {
		case string:
			if v = strings.TrimSpace(v); v != "" {
				return v
			}
		case float64:
			return fmt.Sprint(v)
		}
	}
	return ""
}

func sub(m map[string]any, key string) map[string]any {
	v, _ := m[key].(map[string]any)
	return v
}
