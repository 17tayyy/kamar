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
)

// workView is a piece of work whole, for one request to open it: a task with its rounds, their evidence, its pull
// request and the decisions that made, or someone else's pull request, which has no task. Its code and its session are
// asked for apart.
type workView struct {
	// Task is what get_task says of it, and Pull what get_pull does.
	Task      any            `json:"task,omitempty"`
	Pull      any            `json:"pull,omitempty"`
	Decisions *pullQuestions `json:"decisions,omitempty"`
	// Doing is the last tool the agent of a running task used, as on the board.
	Doing *part `json:"doing,omitempty"`
	// Lines are those a running task has changed so far, as on the board; none before it changed any.
	Lines *workLines `json:"lines,omitempty"`
	// Own says GitHub does not let the user review the pull request, theirs or of one of kamar's tasks, and Auto that it
	// is merged once its checks pass, asked by the user or by kamar.
	Own  bool   `json:"own,omitempty"`
	Auto string `json:"auto,omitempty"`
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
	return v, s.addPull(ctx, &v, p)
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
	me, err := s.userLogin()
	if err != nil {
		return err
	}
	v.Own = p.TaskID != "" || me != "" && strings.EqualFold(me, p.Pull.Author)
	if !p.Pull.Open() {
		return nil
	}
	b, err := s.prReads(ctx, "", prFilter{})
	if err != nil {
		return err
	}
	row, _ := b.row(p)
	v.Auto = row.Auto
	return nil
}

func (s *Server) ask(ctx context.Context, tool string, args map[string]any) (any, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	return s.Tools.Call(ctx, tool, raw)
}
