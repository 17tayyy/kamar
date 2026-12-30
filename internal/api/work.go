package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

// workView is a piece of work whole, for one request to open it: a task with its rounds, their evidence, its pull
// request and the decisions that made, or someone else's pull request, which has no task. Its code and its session are
// asked for apart.
type workView struct {
	// Task is what get_task says of it, and Pull what get_pull does.
	Task      any            `json:"task,omitempty"`
	Pull      any            `json:"pull,omitempty"`
	Decisions *pullQuestions `json:"decisions,omitempty"`
	// From is the issue its pull request comes from. Why and Does are why its task was asked and what it does, for one with no
	// brief: in the words of its text, or in those its description opens with.
	From *workFrom `json:"from,omitempty"`
	Why  string    `json:"why,omitempty"`
	Does string    `json:"does,omitempty"`
	// Notes are those of the brain its agent was given and those it wrote; none for a pull request with no task.
	Notes *workNotes `json:"notes,omitempty"`
	// Doing is the last tool the agent of a running task used, as on the board.
	Doing *part `json:"doing,omitempty"`
	// Lines are those a running task has changed so far, as on the board; none before it changed any.
	Lines *workLines `json:"lines,omitempty"`
	// Own says GitHub does not let the user review the pull request, theirs or of one of kamar's tasks, and Auto that it
	// is merged once its checks pass, asked by the user or by kamar.
	Own  bool   `json:"own,omitempty"`
	Auto string `json:"auto,omitempty"`
	// Stayed and Marked are those of its line in the page of the pull requests, and Counts says the number of that page has
	// it while it is open and it does not only wait for its checks.
	Stayed string `json:"stayed,omitempty"`
	Marked bool   `json:"marked,omitempty"`
	Counts bool   `json:"counts,omitempty"`
	// WentIn says that the task went in with its pull request, though it ended without making it.
	WentIn bool `json:"went_in,omitempty"`
}

type workLines struct {
	Additions int `json:"additions"`
	Deletions int `json:"deletions"`
}

// getWork answers a task by its id.
func (s *Server) getWork(w http.ResponseWriter, r *http.Request) {
	s.replyWork(w, r, func(ctx context.Context) (workView, error) { return s.workOfTask(ctx, r.PathValue("id")) })
}

// getPullWork answers a pull request, with its task when it is of one.
func (s *Server) getPullWork(w http.ResponseWriter, r *http.Request) {
	repo, number, err := pullOf(r)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.replyWork(w, r, func(ctx context.Context) (workView, error) {
		p, err := s.Store.GetPull(repo.String(), number)
		if err != nil {
			return workView{}, err
		}
		if p.TaskID != "" {
			// A task the user deleted leaves its pull request behind.
			if v, err := s.workOfTask(ctx, p.TaskID); !errors.Is(err, store.ErrNotFound) {
				return v, err
			}
		}
		var v workView
		return v, s.addPull(ctx, &v, p)
	})
}

func (s *Server) replyWork(w http.ResponseWriter, r *http.Request, read func(context.Context) (workView, error)) {
	v, err := read(asUser(r))
	switch {
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, err)
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
	default:
		reply(w, http.StatusOK, v)
	}
}

func (s *Server) workOfTask(ctx context.Context, id string) (workView, error) {
	t, err := s.Store.Glance(id)
	if err != nil {
		return workView{}, err
	}
	var v workView
	if v.Task, err = s.ask(ctx, "get_task", map[string]any{"id": t.ID}); err != nil {
		return v, err
	}
	if v.Notes, err = s.notesOf(ctx, t, learnedIn(v.Task)); err != nil {
		return v, err
	}
	if t.State == store.Running {
		if s.Data != "" {
			_, _, log := mcp.Phase(s.Data, t.ID)
			v.Doing = doingNow(log)
		}
		live, err := s.Store.LiveLines()
		if err != nil {
			return v, err
		}
		if n := changedBy(live, t, outlineOf(t)); n.Additions+n.Deletions > 0 {
			v.Lines = &workLines{Additions: n.Additions, Deletions: n.Deletions}
		}
	}
	name, ok := github.ParseRemote(strings.SplitN(t.PRURL, "/pull/", 2)[0])
	if !ok || t.PRNumber == 0 {
		return v, nil
	}
	p, err := s.Store.GetPull(name.String(), t.PRNumber)
	if errors.Is(err, store.ErrNotFound) {
		// kamar has not read it from GitHub yet.
		return v, nil
	}
	if err != nil {
		return v, err
	}
	if watch.Short(t.State) {
		of, err := s.pairOf(t, p)
		if err != nil {
			return v, err
		}
		v.WentIn = of.in
	}
	return v, s.addPull(ctx, &v, p)
}

// learnedIn are the notes get_task says a task learned.
func learnedIn(task any) json.RawMessage {
	raw, err := json.Marshal(task)
	if err != nil {
		return nil
	}
	var v struct {
		Notes json.RawMessage `json:"notes"`
	}
	_ = json.Unmarshal(raw, &v)
	return v.Notes
}

func (s *Server) addPull(ctx context.Context, v *workView, p store.Pull) error {
	var err error
	if v.Pull, err = s.ask(ctx, "get_pull", map[string]any{"repo": p.Repo, "number": p.Pull.Number}); err != nil {
		return err
	}
	answers, err := s.Store.PullAnswers(p.Repo, p.Pull.Number)
	if err != nil {
		return err
	}
	pq := s.questionsOf(ctx, p, answers[fmt.Sprintf("%s#%d", p.Repo, p.Pull.Number)], s.publicFor(ctx)(p.Repo))
	if len(pq.Questions) > 0 {
		v.Decisions = &pq
	}
	b, err := s.prReads(ctx, "", prFilter{})
	if err != nil {
		return err
	}
	now := s.settled(p)
	row, _ := b.row(now)
	if now.Pull.State != p.Pull.State {
		if v.Pull, err = stands(v.Pull, row); err != nil {
			return err
		}
	}
	v.Own, v.Auto, v.Stayed, v.Marked = p.TaskID != "" || row.Mine, row.Auto, row.Stayed, row.Marked
	row.Auto = ""
	home := groupOf(row, nil)
	v.Counts = home == groupYours || home == groupOthers && !p.Pull.Draft
	s.comesFrom(v, p)
	return nil
}

// stands is what get_pull says of a pull request, as the user just left it: its line has it.
func stands(pull any, row prRow) (any, error) {
	raw, err := json.Marshal(pull)
	if err != nil {
		return nil, err
	}
	var v map[string]any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	v["state"] = row.State
	if row.State == "merged" {
		v["merged"] = row.At
	}
	if row.State == "merged" || row.State == "closed" {
		delete(v, "automerge")
	}
	return v, nil
}

func (s *Server) ask(ctx context.Context, tool string, args map[string]any) (any, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	return s.Tools.Call(ctx, tool, raw)
}
