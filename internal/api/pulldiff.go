package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
)

// diffView is how the web shows a change, sent with it: the lines a file's diff folds at, and the globs of the files
// it closes.
func (s *Server) diffView() (int, []string) {
	var d config.Diff
	if s.Config != nil {
		d = s.Config.Get().Diff
	}
	return d.Folds(), d.Closed()
}

// pullChanges is what a pull request changes, file by file with its diff, and its commits, read from GitHub when the
// user opens it.
func (s *Server) pullChanges(w http.ResponseWriter, r *http.Request) {
	number, err := strconv.Atoi(r.PathValue("number"))
	if err != nil {
		fail(w, http.StatusBadRequest, errors.New("a pull request's number"))
		return
	}
	repo := github.Repo{Owner: r.PathValue("owner"), Name: r.PathValue("name")}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	c := github.Client{Token: s.tokenFor(ctx, repo.CloneURL()), API: s.GitHubAPI}
	var files []github.Patch
	var commits []github.Commit
	var ferr, cerr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); files, ferr = c.Patches(ctx, repo, number) }()
	go func() { defer wg.Done(); commits, cerr = c.PullCommits(ctx, repo, number) }()
	wg.Wait()
	if err := errors.Join(ferr, cerr); err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	if files == nil {
		files = []github.Patch{}
	}
	if commits == nil {
		commits = []github.Commit{}
	}
	fold, closed := s.diffView()
	reply(w, http.StatusOK, map[string]any{"files": files, "commits": commits, "fold_lines": fold, "generated": closed})
}
