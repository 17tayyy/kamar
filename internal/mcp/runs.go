package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/store"
)

func init() {
	tools = append(tools, tool{
		Name:  "list_runs",
		Title: "List the latest runs of the scheduled tasks and the guards",
		Description: "What the scheduled tasks and the guards did lately, all together and the newest first: which one it was, " +
			"when, and the task it made and how that stands, or why it made none.",
		InputSchema: object(nil, map[string]any{
			"project": str(projArg),
			"limit":   integer("At most how many, 20 by default."),
			"after":   str("The cursor of the last run of the page before, for the next page."),
		}),
		Annotations: readOnly,
		scoped:      true,
		run:         listRuns,
	})
}

// anyRunView is a run of a scheduled task or of a guard, with which one it was.
type anyRunView struct {
	Cursor   string        `json:"cursor"`
	At       time.Time     `json:"at"`
	ID       string        `json:"id"`
	Name     string        `json:"name"`
	Zone     string        `json:"zone"`
	Schedule *runView      `json:"schedule,omitempty"`
	Guard    *guardRunView `json:"guard,omitempty"`
	// Kind and Cap are the guard's.
	Kind string `json:"kind,omitempty"`
	Cap  int    `json:"cap,omitempty"`
}

func cursorOf(m store.RunMark) string {
	kind := "schedule"
	if m.Guard {
		kind = "guard"
	}
	return fmt.Sprintf("%s:%d:%d", kind, m.At.Unix(), m.Seq)
}

func markOf(cursor string) (*store.RunMark, error) {
	if cursor == "" {
		return nil, nil
	}
	kind, rest, _ := strings.Cut(cursor, ":")
	var at, seq int64
	if _, err := fmt.Sscanf(rest, "%d:%d", &at, &seq); err != nil || (kind != "schedule" && kind != "guard") {
		return nil, errors.New("after is the cursor of the last run of the page before")
	}
	return &store.RunMark{At: time.Unix(at, 0).UTC(), Guard: kind == "guard", Seq: seq}, nil
}

func listRuns(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Limit int    `json:"limit"`
		After string `json:"after"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	mark, err := markOf(a.After)
	if err != nil {
		return nil, err
	}
	schedules, err := s.Store.Schedules()
	if err != nil {
		return nil, err
	}
	guards, err := s.Store.Guards()
	if err != nil {
		return nil, err
	}
	mine := map[string]store.Schedule{}
	for _, sc := range schedules {
		if s.inScope(ctx, sc.Source, "") {
			mine[sc.ID] = sc
		}
	}
	watching := map[string]store.Guard{}
	for _, g := range guards {
		if s.guardInScope(ctx, g) {
			watching[g.ID] = g
		}
	}
	zone := s.Config.Get().Location().String()
	most := limit(a.Limit, 20)
	out := []anyRunView{}
	for len(out) < most {
		runs, err := s.Store.LatestRuns(mark, most)
		if err != nil {
			return nil, err
		}
		for _, r := range runs {
			m := r.Mark()
			mark = &m
			v := anyRunView{Cursor: cursorOf(m), At: m.At, Zone: zone}
			if r.Guard != nil {
				g, ok := watching[r.Guard.Guard]
				if !ok || (r.Guard.Repo != "" && !s.inScope(ctx, "", r.Guard.Repo)) {
					continue
				}
				run := s.guardRunView(*r.Guard)
				v.ID, v.Name, v.Kind, v.Cap, v.Guard = g.ID, g.Name, g.Kind, g.Cap, &run
			} else {
				sc, ok := mine[r.Schedule.Schedule]
				if !ok {
					continue
				}
				run := s.runView(*r.Schedule)
				v.ID, v.Name, v.Schedule = sc.ID, sc.Name, &run
			}
			if out = append(out, v); len(out) == most {
				break
			}
		}
		if len(runs) < most {
			break
		}
	}
	return out, nil
}
