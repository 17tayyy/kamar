package factory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/vault"
)

// A session is a conversation with a Claude Code of the user's, in a worktree of its own on a repository, outside
// Strange and the queue: it may do anything, as Claude Code with bypass permissions, and what it changes stays on its
// branch until the user publishes it as a draft pull request or discards it.

// SessionTurn is one message of the user's in a session: the agent goes on in its session, in its worktree, made the
// first time from Base.
type SessionTurn struct {
	ID      string
	Source  string
	Base    string
	Text    string
	Resume  string
	Model   string
	Effort  string
	Seq     int
	OnEvent func(agent.Event)
	// Inbox is what the user said meanwhile, which the agent reads in the same turn.
	Inbox func() []string
	// Setup readies the session's worktree the first time: the repository's setup command, if it has one.
	Setup string
	// Secrets are the repository's secrets, name to value, in the agent's environment and hidden from its log.
	Secrets map[string]string
	// Untrusted says the branch is someone else's, such as a teammate's pull request: the repository's own Claude
	// Code settings, which that code carries, are not loaded, so its hooks and env never run.
	Untrusted bool
}

// SessionResult is how a turn ended and how the session's branch stands after it.
type SessionResult struct {
	Agent    agent.Result
	Dir      string
	Branch   string
	Base     string
	Changes  []repo.Change
	Log      []repo.Made
	DiffStat string
}

// sessionWorktree is the session's worktree, made the first time from base on its own branch.
func (f Factory) sessionWorktree(ctx context.Context, t SessionTurn) (repo.Worktree, error) {
	dir := filepath.Join(f.Data, "sessions", t.ID)
	branch := "kamar/session-" + t.ID
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		base := t.Base
		if base == "" {
			base = "main"
		}
		return repo.Worktree{Dir: dir, Branch: branch, Base: "origin/" + strings.TrimPrefix(base, "origin/")}, nil
	}
	w, err := f.worktreeAt(ctx, Task{Source: t.Source, Base: t.Base}, dir, branch)
	if err != nil || t.Setup == "" || t.Untrusted {
		return w, err
	}
	if o := f.setup(ctx, Task{Source: t.Source, Setup: t.Setup}, "session-"+t.ID, w); !o.OK {
		// The next turn makes the worktree again and sets it up anew, once the setup is fixed.
		_ = f.DiscardSession(ctx, t)
		return w, fmt.Errorf("the setup of its worktree failed (exit %d):\n%s", o.ExitCode, lastLines(o.Output, 30))
	}
	return w, nil
}

// Session runs one turn of a session.
func (f Factory) Session(ctx context.Context, t SessionTurn) (SessionResult, error) {
	w, err := f.sessionWorktree(ctx, t)
	if err != nil {
		return SessionResult{}, err
	}
	res := SessionResult{Dir: w.Dir, Branch: w.Branch, Base: w.Base}
	path := filepath.Join(f.Data, "runs", "sessions", t.ID, strconv.Itoa(t.Seq)+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return res, err
	}
	log, err := os.Create(path)
	if err != nil {
		return res, err
	}
	defer log.Close()
	runner := f.Runner
	if t.OnEvent != nil {
		runner.OnEvent = t.OnEvent
	}
	var logged io.Writer = log
	if len(t.Secrets) > 0 {
		logged = redactWriter{w: log, secrets: t.Secrets}
		if on := runner.OnEvent; on != nil {
			runner.OnEvent = func(e agent.Event) {
				e.Raw = json.RawMessage(vault.Redact(string(e.Raw), t.Secrets))
				on(e)
			}
		}
	}
	model, effort := t.Model, t.Effort
	if model == "" {
		model = f.Model
	}
	if effort == "" {
		effort = f.Effort
	}
	actx, cancel := context.WithTimeout(ctx, f.limit(f.Limits.Agent, 60*time.Minute))
	defer cancel()
	settings := agentSettings
	if t.Untrusted {
		settings = untrustedSettings
	}
	res.Agent, err = runner.Run(actx, agent.Spec{Dir: w.Dir, Prompt: t.Text, Tools: []string{"default"}, Bypass: true, Resume: t.Resume,
		Model: model, Effort: effort, MaxTurns: 300, Settings: settings, Untrusted: t.Untrusted, Env: append(f.Identity.Env(), secretEnv(t.Secrets)...),
		Log: logged, Partial: true, Inbox: t.Inbox, AppendSystem: sessionSecrets(t.Secrets)})
	res.Agent.Text = vault.Redact(res.Agent.Text, t.Secrets)
	if err != nil {
		return res, err
	}
	res.Changes, _ = w.WorkingChanges(ctx, 1<<20)
	res.Log, _ = w.Log(ctx)
	res.DiffStat, _ = w.WorkingDiffStat(ctx)
	return res, nil
}

// sessionSecrets tells a session's agent which secrets it has in its environment and how to ask for one it lacks, so
// that no value goes through the conversation.
func sessionSecrets(secrets map[string]string) string {
	s := "Kamar runs this session. Never ask the user to paste a secret (an API key, a token, a password) in the conversation, and never print, echo, log or commit one."
	if names := secretNames(secrets); len(names) > 0 {
		s += " These secrets are in your environment, by name: " + strings.Join(names, ", ") + ". Use them through the environment variable, without printing them."
	}
	return s + " If you need one you lack, end your reply with a line that says only " + secretMarker + ", followed by a line with its name as an environment variable (capitals, digits and underscores) and what it is for: the user stores it in kamar, which gives it to you in your environment from your next turn."
}

// PublishSession commits what a session left, pushes its branch and opens a draft pull request with title and body.
func (f Factory) PublishSession(ctx context.Context, t SessionTurn, title, body string, p Publisher) (github.Opened, error) {
	w, err := f.sessionWorktree(ctx, t)
	if err != nil {
		return github.Opened{}, err
	}
	if dirty, err := w.Dirty(ctx); err != nil {
		return github.Opened{}, err
	} else if dirty {
		if err := w.CommitAll(ctx, f.Identity, title); err != nil {
			return github.Opened{}, err
		}
	}
	if commits, err := w.Commits(ctx); err != nil {
		return github.Opened{}, err
	} else if len(commits) == 0 {
		return github.Opened{}, errors.New("the session changed nothing to publish")
	}
	if err := p.Push(ctx, w); err != nil {
		return github.Opened{}, fmt.Errorf("pushing %s: %w", w.Branch, err)
	}
	return p.OpenPR(ctx, github.PR{Title: clip(title, 72), Head: w.Branch, Base: strings.TrimPrefix(w.Base, "origin/"), Body: body, Draft: true})
}

// DiscardSession removes a session's worktree and its branch.
func (f Factory) DiscardSession(ctx context.Context, t SessionTurn) error {
	return f.removeWorktree(ctx, t.Source, filepath.Join(f.Data, "sessions", t.ID), "kamar/session-"+t.ID)
}

// Cleanup removes a task's worktree and its local branch, once its pull request is merged or closed: what it made
// lives on in the pull request and GitHub's branch.
func (f Factory) Cleanup(ctx context.Context, source, id string) error {
	return f.removeWorktree(ctx, source, filepath.Join(f.Data, "worktrees", id), "kamar/"+id)
}

func (f Factory) removeWorktree(ctx context.Context, source, dir, branch string) error {
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	clone := repo.Clone{Dir: repo.CloneDir(f.Data, source)}
	var err error
	repo.Locked(clone.Dir, func() {
		if err = clone.RemoveWorktree(ctx, repo.Worktree{Dir: dir, Branch: branch}); err == nil {
			_ = clone.DeleteBranch(ctx, branch)
		}
	})
	if err != nil {
		return os.RemoveAll(dir)
	}
	return nil
}
