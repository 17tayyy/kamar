package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/busy"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

type commentView struct {
	Author string    `json:"author"`
	Body   string    `json:"body"`
	At     time.Time `json:"at"`
}

func pullOf(r *http.Request) (github.Repo, int, error) {
	number, err := strconv.Atoi(r.PathValue("number"))
	if err != nil {
		return github.Repo{}, 0, errors.New("a pull request's number")
	}
	return github.Repo{Owner: r.PathValue("owner"), Name: r.PathValue("name")}, number, nil
}

// pullActivity is where a pull request stands on GitHub: whether it can be merged, its checks, reviews and
// comments, read when the user opens it.
func (s *Server) pullActivity(w http.ResponseWriter, r *http.Request) {
	repo, number, err := pullOf(r)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	c := github.Client{Token: s.tokenFor(ctx, repo.CloneURL()), API: s.GitHubAPI}
	st, err := c.PullState(ctx, repo, number)
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	var (
		wg       sync.WaitGroup
		checks   []github.Check
		reviews  []github.Review
		comments []github.Comment
		lines    []github.LineComment
	)
	wg.Add(4)
	var checksErr error
	go func() { defer wg.Done(); checks, checksErr = c.Checks(ctx, repo, st.HeadSHA) }()
	go func() { defer wg.Done(); reviews, _ = c.Reviews(ctx, repo, number) }()
	go func() { defer wg.Done(); comments, _ = c.IssueComments(ctx, repo, number, 100) }()
	go func() { defer wg.Done(); lines, _ = c.LineComments(ctx, repo, number) }()
	wg.Wait()
	cs := []commentView{}
	for _, cm := range comments {
		cs = append(cs, commentView{Author: cm.Author, Body: cm.Body, At: cm.At})
	}
	if checks == nil {
		checks = []github.Check{}
	}
	if reviews == nil {
		reviews = []github.Review{}
	}
	if lines == nil {
		lines = []github.LineComment{}
	}
	auto, _, _ := s.Store.Flag(watch.AutoMerge(repo.String(), number))
	out := map[string]any{"state": st, "checks": checks, "reviews": reviews, "comments": cs, "line_comments": lines, "automerge": auto}
	if checksErr != nil && strings.Contains(checksErr.Error(), ": 403 ") {
		// GitHub's app for kamar needs the Checks and Commit statuses permissions to read the CI.
		out["checks_forbidden"] = true
	}
	reply(w, http.StatusOK, out)
}

// actOnPull does what the user asks on a pull request: land it, as the one button of the new app does, or hold it back,
// merge, close, reopen, mark ready, approve, ask for changes or comment.
func (s *Server) actOnPull(w http.ResponseWriter, r *http.Request) {
	repo, number, err := pullOf(r)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	var in struct {
		Action string `json:"action"`
		Method string `json:"method"`
		Body   string `json:"body"`
		SHA    string `json:"sha"`
		Sure   bool   `json:"sure"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if in.Action == "merge" {
		// GitHub refuses a merge while another changes its base: those that come together, as the app sends a batch whose
		// page closes, go one at a time.
		m, _ := s.merges.LoadOrStore(strings.ToLower(repo.String()), &sync.Mutex{})
		m.(*sync.Mutex).Lock()
		defer m.(*sync.Mutex).Unlock()
	}
	// What the user asked is done though the page that asked is gone by the time its turn comes.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 30*time.Second)
	defer cancel()
	c := github.Client{Token: s.tokenFor(ctx, repo.CloneURL()), API: s.GitHubAPI}
	text, did := strings.TrimSpace(in.Body), in.Action
	if in.Action == "merge" || in.Action == "automerge" {
		// One that waits for its turn to catch up with its base goes next: GitHub cannot merge it before.
		if _, err := watch.GoFirst(s.Store, repo.String(), number); err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
	}
	switch in.Action {
	case "land":
		method := in.Method
		if method != "merge" && method != "rebase" {
			method = "squash"
		}
		did, err = s.land(ctx, c, repo, number, landing{method: method, sha: in.SHA, sure: in.Sure})
	case "hold":
		err = s.hold(ctx, c, repo, number)
	case "merge":
		method := in.Method
		if method != "merge" && method != "rebase" {
			method = "squash"
		}
		done := s.Work.Start(busy.Merge)
		err = c.Merge(ctx, repo, number, method, in.SHA)
		done()
	case "automerge", "automerge_off":
		method := in.Method
		if method != "merge" && method != "rebase" {
			method = "squash"
		}
		if in.Action == "automerge_off" {
			method = ""
			if err = watch.DraftAgain(ctx, s.Store, c, repo, number); err != nil {
				break
			}
			// It no longer goes next either.
			if err = s.Store.SetFlag(watch.BaseFirst(repo.String(), number), ""); err != nil {
				break
			}
		}
		// A mark the user puts is theirs, and one of kamar's the user takes off stays off.
		mark, _, _ := s.Store.Flag(watch.ByKamar(repo.String(), number))
		switch {
		case method != "":
			mark = ""
		case mark != "":
			mark = watch.Declined
		}
		err = errors.Join(s.Store.SetFlag(watch.ByKamar(repo.String(), number), mark), watch.Unasked(s.Store, repo.String(), number),
			s.Store.SetFlag(watch.AutoMerge(repo.String(), number), method))
	case "close":
		// Opened again, it waits for the user: what they asked before they closed it is over.
		if err = watch.DraftAgain(ctx, s.Store, c, repo, number); err != nil {
			break
		}
		if err = c.SetPullState(ctx, repo, number, "closed"); err == nil {
			err = watch.Unasked(s.Store, repo.String(), number)
		}
	case "reopen":
		err = c.SetPullState(ctx, repo, number, "open")
	case "ready":
		err = c.Ready(ctx, repo, number)
	case "approve":
		err = c.ReviewPull(ctx, repo, number, "APPROVE", text)
	case "request_changes":
		if text == "" {
			fail(w, http.StatusBadRequest, errors.New("say what to change"))
			return
		}
		err = c.ReviewPull(ctx, repo, number, "REQUEST_CHANGES", text)
	case "comment":
		if text == "" {
			fail(w, http.StatusBadRequest, errors.New("write the comment"))
			return
		}
		err = c.Comment(ctx, repo, number, text)
	default:
		fail(w, http.StatusBadRequest, errors.New("no such action on a pull request"))
		return
	}
	var refused *refusal
	if errors.As(err, &refused) {
		reply(w, http.StatusConflict, map[string]any{"error": refused.text, "code": refused.code, "red": refused.red, "high": refused.high})
		return
	}
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	if state := map[string]string{landMerged: "merged", "merge": "merged", "close": "closed", "reopen": "open"}[did]; state != "" {
		s.settle(pullKeyOf(repo.String(), number), state)
	}
	if s.WakeWatcher != nil {
		s.WakeWatcher()
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"done": did})
}

// revertPull opens the pull request that undoes one kamar merged by itself, with the reason the user wrote, if any.
// When undoing it conflicts with what merged after it, it opens nothing and says which files conflict.
func (s *Server) revertPull(w http.ResponseWriter, r *http.Request) {
	repo, number, err := pullOf(r)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if s.Revert == nil {
		fail(w, http.StatusServiceUnavailable, errors.New("this kamar does not follow pull requests: it cannot undo one"))
		return
	}
	if len(in.Reason) > 4000 {
		fail(w, http.StatusBadRequest, errors.New("write the reason in at most 4000 characters"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	opened, err := s.Revert(ctx, repo.String(), number, in.Reason)
	var conflict *watch.RevertConflict
	switch {
	case errors.As(err, &conflict):
		reply(w, http.StatusConflict, map[string]any{"error": err.Error(), "conflicts": conflict.Files})
		return
	case errors.Is(err, watch.ErrNotAlone):
		fail(w, http.StatusBadRequest, err)
		return
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, err)
		return
	case err != nil:
		fail(w, http.StatusBadGateway, err)
		return
	}
	if s.WakeWatcher != nil {
		s.WakeWatcher()
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, opened)
}
