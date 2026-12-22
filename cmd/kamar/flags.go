package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

// taskFlags say what a task is: the repository, what to do, the gates and whether it wants a pull request.
type taskFlags struct {
	source, base, text, textFile string
	gates                        []string
	pr                           bool
}

func (f *taskFlags) bind(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.source, "repo", "", "the repository: a path or a URL git can clone")
	cmd.Flags().StringVar(&f.text, "task", "", "what to do")
	cmd.Flags().StringVar(&f.textFile, "task-file", "", "read what to do from this file")
	cmd.Flags().StringVar(&f.base, "base", "", "the branch to start from (default: the repository's default branch)")
	cmd.Flags().StringArrayVar(&f.gates, "gate", nil, "a check to run after the agent, NAME=COMMAND or COMMAND (repeatable)")
	cmd.Flags().BoolVar(&f.pr, "pr", false, "push a done task's branch and open a draft pull request on GitHub")
	_ = cmd.MarkFlagRequired("repo")
	cmd.MarkFlagsMutuallyExclusive("task", "task-file")
}

func (f *taskFlags) task() (store.Task, error) {
	text := f.text
	if f.textFile != "" {
		data, err := os.ReadFile(f.textFile)
		if err != nil {
			return store.Task{}, err
		}
		text = string(data)
	}
	if strings.TrimSpace(text) == "" {
		return store.Task{}, errors.New("say what to do with --task or --task-file")
	}
	return store.Task{Source: f.source, Base: f.base, Text: text, Gates: gates.Parse(f.gates), WantsPR: f.pr}, nil
}

// agentFlags say how agents run: their model, effort and limits, and who their commits are by.
type agentFlags struct {
	model, effort, claude, author string
	maxTurns, rounds              int
	noReview                      bool
	agentTime, gateTime           time.Duration
}

func (f *agentFlags) bind(cmd *cobra.Command) {
	cmd.Flags().IntVar(&f.maxTurns, "max-turns", 0, "the most turns an agent may take (default: no limit but --timeout)")
	cmd.Flags().DurationVar(&f.agentTime, "timeout", 0, "the most time an agent may take (default 30m)")
	cmd.Flags().DurationVar(&f.gateTime, "gate-timeout", 0, "the most time each gate may take (default 15m)")
	cmd.Flags().IntVar(&f.rounds, "rounds", 0, "the most rounds of implementing, checking and reviewing before a task needs a human (default: kamar.yaml's rounds, or 2)")
	cmd.Flags().BoolVar(&f.noReview, "no-review", false, "skip the reviewer: a task is done once the gates pass")
	cmd.Flags().StringVar(&f.model, "model", "", "the model every agent uses, over kamar.yaml's agents block (default: each agent's own there)")
	cmd.Flags().StringVar(&f.effort, "effort", "", "the effort every agent uses, over kamar.yaml's agents block (default: each agent's own there)")
	cmd.Flags().StringVar(&f.author, "author", "", `who the commits are by, as "Name <email>" (default: your git identity)`)
	cmd.Flags().StringVar(&f.claude, "claude", "", "the claude binary to run")
	_ = cmd.Flags().MarkHidden("claude")
}

func (f *agentFlags) factory(data string, onEvent func(agent.Event)) (factory.Factory, error) {
	id, err := identity(f.author)
	if err != nil {
		return factory.Factory{}, err
	}
	self, _ := os.Executable()
	return factory.Factory{
		Kamar:    self,
		Data:     data,
		Runner:   agent.Runner{Binary: f.claude, OnEvent: onEvent},
		Model:    f.model,
		Effort:   f.effort,
		Limits:   factory.Limits{MaxTurns: f.maxTurns, Agent: f.agentTime, Gate: f.gateTime, Rounds: f.rounds},
		Identity: id,
		Review:   !f.noReview,
		Token: func(source string) string {
			r, ok := github.ParseRemote(source)
			if !ok {
				return ""
			}
			t, _ := github.TokenFor(r.Owner)
			return t
		},
		Visibility: func(ctx context.Context, source string) (bool, error) {
			r, err := github.Upstream(ctx, source)
			if err != nil {
				return false, err
			}
			t, err := github.TokenFor(r.Owner)
			if err != nil {
				return false, err
			}
			return github.PublicSource(ctx, source, t)
		},
	}, nil
}

// kamar is what the commands share: the data folder and the store in it.
type kamar struct {
	data  string
	store *store.Store
}

func open() (*kamar, error) {
	data, err := dataDir()
	if err != nil {
		return nil, err
	}
	s, err := store.Open(filepath.Join(data, "kamar.db"))
	if err != nil {
		return nil, err
	}
	return &kamar{data: data, store: s}, nil
}

func (k *kamar) Close() error { return k.store.Close() }

func (k *kamar) exec(f factory.Factory) queue.Exec {
	f.Overlaps = func(id string, public bool) []factory.Overlap {
		if public {
			return k.overlaps(id, watch.OverlapsOpen)
		}
		return k.overlaps(id, watch.OverlapsOf)
	}
	return queue.Exec{Store: k.store, Factory: f, Publisher: publishers(), FixesFor: fixesFor, PublicFor: publicFor}
}

// overlaps is the other work on the files the task called id touches, as of gives it. The task and its pull request go
// on all the same when it cannot be read.
func (k *kamar) overlaps(id string, of func(*store.Store, string, store.Task) ([]factory.Overlap, error)) []factory.Overlap {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	overlaps, _ := watch.Overlapping(ctx, k.store, id, of)
	return overlaps
}

// fixesFor says whether the pull request of a task of source with an issue says "Fixes <issue>", as kamar.yaml says
// now: unless its repository turns it off.
func fixesFor(source string) bool {
	c, err := config.Load()
	if err != nil {
		return true
	}
	for _, rp := range c.Repos {
		if rp.Source == source {
			return rp.LinksFixes()
		}
	}
	return true
}

// publicFor says whether kamar.yaml marks the repository of source public now, so that what kamar writes in it is for
// anyone to read whatever GitHub says.
func publicFor(source string) bool {
	c, err := config.Load()
	if err != nil {
		return false
	}
	for _, rp := range c.Repos {
		if rp.Source == source {
			return rp.Public
		}
	}
	return false
}

// githubAccess is how kamar reaches GitHub: its token, read each time so that one saved in the apps counts at once,
// and the repository each source stands for, which each token is checked to reach and write to once a run.
func githubAccess() watch.GitHub {
	type pair struct {
		token string
		repo  github.Repo
	}
	var mu sync.Mutex
	checked := map[pair]bool{}
	return func(ctx context.Context, source string) (github.Repo, github.Client, error) {
		r, uerr := github.Upstream(ctx, source)
		token, err := github.TokenFor(r.Owner)
		if err != nil {
			return r, github.Client{}, err
		}
		if uerr != nil {
			return r, github.Client{}, uerr
		}
		c := github.Client{Token: token}
		mu.Lock()
		defer mu.Unlock()
		if !checked[pair{token, r}] {
			if err := c.CheckAccess(ctx, r); err != nil {
				return r, c, err
			}
			checked[pair{token, r}] = true
		}
		return r, c, nil
	}
}

// publishers is how tasks reach GitHub: a publisher on the repository each source stands for.
func publishers() func(ctx context.Context, source string) (factory.Publisher, error) {
	access := githubAccess()
	return func(ctx context.Context, source string) (factory.Publisher, error) {
		r, c, err := access(ctx, source)
		if err != nil {
			return nil, err
		}
		return github.Publisher{Repo: r, Client: c}, nil
	}
}

// identity is who the commits are by: the one given as "Name <email>", or the user's own in git's global settings.
func identity(given string) (repo.Identity, error) {
	if given != "" {
		name, email, ok := strings.Cut(strings.TrimSuffix(strings.TrimSpace(given), ">"), "<")
		if !ok || strings.TrimSpace(name) == "" || !strings.Contains(email, "@") {
			return repo.Identity{}, fmt.Errorf("--author %q: write it as \"Name <email>\"", given)
		}
		return repo.Identity{Name: strings.TrimSpace(name), Email: strings.TrimSpace(email)}, nil
	}
	var id repo.Identity
	for key, to := range map[string]*string{"user.name": &id.Name, "user.email": &id.Email} {
		out, err := exec.Command("git", "config", "--global", "--get", key).Output()
		if err != nil {
			return id, fmt.Errorf("git has no %s: set it, or pass --author \"Name <email>\"", key)
		}
		*to = strings.TrimSpace(string(out))
	}
	return id, nil
}
