package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/store"
)

func init() {
	tools = append(tools, tool{
		Name:  "investigate_error",
		Title: "Investigate an error of an error tracker",
		Description: "Have kamar investigate one issue of an error tracker of kamar.yaml, as an errors guard does with a new one: a task that " +
			"reads the issue whole from the tracker, follows the method of the skill investigate-error, changes nothing and ends with its " +
			"report and a decision on what kamar does with the error (make the task that fixes it, comment the report on it, resolve or " +
			"silence it, or nothing). Also for an issue from the past, to see how kamar reads it. Only when the user asks.",
		InputSchema: object([]string{"tracker", "issue"}, map[string]any{
			"tracker": str("The name of the error tracker in kamar.yaml, as list_guards or the settings give it."),
			"issue":   str("The issue's id in that tracker, such as 17."),
			"repo": str("The repository whose code it investigates, as owner/name; empty for the one the errors guards of that tracker " +
				"make their tasks in."),
			"start":   boolean("Whether it starts at once, or waits in the backlog for the user to start it. Default true."),
			"machine": str(machineArg + " Empty for the one kamar's settings give."),
		}),
		Annotations: writes,
		run:         investigateError,
	})
}

func investigateError(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Tracker string  `json:"tracker"`
		Issue   string  `json:"issue"`
		Repo    string  `json:"repo"`
		Start   *bool   `json:"start"`
		Machine *string `json:"machine"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if s.Errors == nil {
		return nil, errors.New("this kamar does not reach the error trackers: kamar's server does, with the secrets of its repositories")
	}
	source := ""
	if strings.TrimSpace(a.Repo) != "" {
		rp, err := s.configured(ctx, a.Repo)
		if err != nil {
			return nil, err
		}
		source = rp.Source
	}
	t, err := s.Errors.Investigate(ctx, a.Tracker, a.Issue, source)
	if err != nil {
		return nil, err
	}
	if !s.inScope(ctx, t.Source, "") {
		return nil, fmt.Errorf("the repository of that issue is not one of the project %s's", s.Project)
	}
	if a.Machine != nil {
		if t.Machine, err = s.Machine(*a.Machine); err != nil {
			return nil, err
		}
		if err := s.Store.CheckTakes(t.Machine, t.Source); err != nil {
			return nil, err
		}
	}
	t.State = store.Backlog
	if a.Start == nil || *a.Start {
		t.State = store.Queued
	}
	t.Chat = s.chat(ctx)
	added, err := s.Store.Add(t)
	if err != nil {
		return nil, err
	}
	if session := s.session(ctx); session != "" {
		if err := s.Store.Follow(session, store.FollowTask, added.ID); err != nil {
			return nil, err
		}
	}
	return map[string]any{"id": added.ID, "state": added.State, "repo": s.repoOf(ctx, added.Source), "issue_url": added.Investigates.URL,
		"note": "it ends with its report and the decision on what kamar does with the error; get_task " + added.ID + " says how it goes"}, nil
}

// closeError does what the user picked, o, of the decision a task that investigated an error ends with: the task that
// fixes it, the report as a comment, a state in the tracker, or nothing; then the task is done, with what kamar did.
func (s *Server) closeError(ctx context.Context, t store.Task, r factory.Report, o factory.Option, note string) (any, error) {
	e := t.Investigates
	if e == nil {
		return nil, fmt.Errorf("task %s investigates no error: kamar cannot %s", t.ID, o.Do)
	}
	out := map[string]any{"id": t.ID, "chose": o.Label}
	var did string
	switch o.Do {
	case factory.DoFix:
		fix, err := s.fixTask(ctx, t, r, note)
		if err != nil {
			return nil, err
		}
		out["task"] = fix.ID
		es := factory.Spanish(s.Config.Get().Strange.Language)
		did = "made task " + fix.ID + ", which fixes it, in the backlog"
		if es {
			did = "creó la tarea " + fix.ID + ", que lo arregla, en el backlog"
		}
		if fix.Issue != "" {
			did += map[bool]string{false: ", tied to ", true: ", ligada a "}[es] + fix.Issue
		}
	case factory.DoNothing:
		did = "did nothing more"
		if factory.Spanish(s.Config.Get().Strange.Language) {
			did = "no hizo nada más"
		}
	default:
		if s.Errors == nil {
			return nil, errors.New("this kamar does not reach the error trackers: kamar's server does, with the secrets of its repositories")
		}
		var err error
		if did, err = s.Errors.CloseError(ctx, t, r.Written, o.Do); err != nil {
			if did == "" {
				return nil, err
			}
			// Half of it went: the task keeps what did and, apart, what failed, which its page shows.
			r.ClosedFailed = err.Error()
			out["problem"] = err.Error()
		}
	}
	r.Decision, r.Question, r.Closed = nil, "", did
	data, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	if ok, err := s.Store.Settle(t.ID, t.State, data); err != nil {
		return nil, err
	} else if !ok {
		return nil, fmt.Errorf("task %s changed while kamar did it: %s", t.ID, did)
	}
	out["state"], out["did"] = store.Done, did
	return out, nil
}

// fixTask is the task that fixes the error t investigated, with its report as context, in the backlog: tied to the
// issue of Linear linked to the error, if one is, and with a pull request as a task of the repository has.
func (s *Server) fixTask(ctx context.Context, t store.Task, r factory.Report, note string) (store.Task, error) {
	e := t.Investigates
	var rp config.Repo
	for _, c := range s.Config.Get().Repos {
		if c.Source == t.Source {
			rp = c
		}
	}
	if rp.Source == "" {
		return store.Task{}, fmt.Errorf("%s is no longer one of kamar's repositories", t.Source)
	}
	es := factory.Spanish(s.Config.Get().Strange.Language)
	text := factory.FixText(e.Title, e.URL, r.Written, es)
	if note = strings.TrimSpace(note); note != "" {
		text += map[bool]string{false: "\nThe user adds: ", true: "\nEl usuario añade: "}[es] + note + "\n"
	}
	// It runs where t would, and changes the repository where t only reported on it.
	n := s.Store.Again(t)
	n.Base, n.Text, n.Gates, n.Issue, n.Chat = rp.Base, text, gates.Parse(rp.Gates), "", s.chat(ctx)
	n.WantsPR, n.ReportOnly, n.Investigates = s.GitHub == nil || s.GitHub(), false, nil
	if e.Linear != "" && issueRef.MatchString(e.Linear) {
		n.Issue = e.Linear
	}
	return s.Store.Add(n)
}
