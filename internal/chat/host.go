package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/repo"
)

// Spec is how a conversation's Claude Code starts on the computer that runs it: in the checkout of Repo, one of
// kamar's repositories by its source, or the home folder when empty; with Model and Permission, going on in Resume
// when it ran before. Idle is how long it may wait for the user before it stops; GitHub, the token to clone Repo with
// when this computer has no checkout of it yet.
type Spec struct {
	Repo       string        `json:"repo,omitempty"`
	Model      string        `json:"model,omitempty"`
	Permission string        `json:"permission,omitempty"`
	Resume     string        `json:"resume,omitempty"`
	Idle       time.Duration `json:"idle,omitempty"`
	GitHub     string        `json:"github,omitempty"`
}

// Why a conversation's Claude Code ended, besides failing.
const (
	EndClosed = "closed"
	EndIdle   = "idle"
	EndFailed = "failed"
)

// ErrRunning and ErrNotRunning are how Host says a conversation runs here already, or does not.
var (
	ErrRunning    = errors.New("the conversation runs already")
	ErrNotRunning = errors.New("the conversation does not run here")
)

// Host runs conversations' Claude Code on this computer, kamar's server or one of the user's: OnLine hears each line
// each writes, in order, and OnEnd once it ended, why, and the error it failed with, after its last line.
type Host struct {
	Binary string
	// Data is kamar's data folder here, where the clones of its repositories are.
	Data   string
	Env    []string
	OnLine func(id string, line []byte)
	OnEnd  func(id, why string, err error)

	mu    sync.Mutex
	convs map[string]*running
}

type running struct {
	c      *agent.Conversation
	idle   time.Duration
	timer  *time.Timer
	busy   bool
	asking bool
	why    string
	// gone closes once the conversation is no longer here and OnEnd heard it ended.
	gone chan struct{}
}

// Start starts the conversation id's Claude Code as spec says.
func (h *Host) Start(id string, spec Spec) error {
	h.mu.Lock()
	if _, ok := h.convs[id]; ok {
		h.mu.Unlock()
		return ErrRunning
	}
	h.mu.Unlock()
	dir, err := Dir(h.Data, id, spec.Repo, spec.GitHub)
	if err != nil {
		return err
	}
	files := FilesDir(h.Data, id)
	if err := os.MkdirAll(files, 0o700); err != nil {
		return err
	}
	r := &running{idle: spec.Idle, gone: make(chan struct{})}
	ready := make(chan struct{})
	c, err := agent.StartChat(h.Binary, agent.Chat{Dir: dir, Model: spec.Model, Permission: spec.Permission, Resume: spec.Resume, Env: h.Env,
		AddDirs: []string{files}},
		func(line []byte) {
			<-ready
			h.saw(id, r, line)
			if h.OnLine != nil {
				h.OnLine(id, line)
			}
		})
	if err != nil {
		return err
	}
	r.c = c
	h.mu.Lock()
	if h.convs == nil {
		h.convs = map[string]*running{}
	}
	h.convs[id] = r
	h.arm(id, r)
	h.mu.Unlock()
	close(ready)
	go func() {
		<-c.Done()
		h.mu.Lock()
		if r.timer != nil {
			r.timer.Stop()
		}
		why := r.why
		if h.convs[id] == r {
			delete(h.convs, id)
		}
		h.mu.Unlock()
		err := c.Err()
		if why == "" {
			why = EndFailed
			if err == nil {
				why = EndClosed
			}
		}
		if h.OnEnd != nil {
			h.OnEnd(id, why, err)
		}
		close(r.gone)
	}()
	return nil
}

// saw keeps whether the conversation is in a turn, or asks the user something, for it to stop only once it waits for
// the user with nothing asked.
func (h *Host) saw(id string, r *running, line []byte) {
	var head struct {
		Type    string `json:"type"`
		Request struct {
			Subtype string `json:"subtype"`
		} `json:"request"`
	}
	if json.Unmarshal(line, &head) != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case head.Type == "result":
		r.busy, r.asking = false, false
		h.arm(id, r)
	case head.Type == "control_request" && head.Request.Subtype == "can_use_tool":
		r.asking = true
	}
}

// arm starts counting how long the conversation waits for the user, when it does.
func (h *Host) arm(id string, r *running) {
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
	if r.idle <= 0 || r.busy || r.asking {
		return
	}
	r.timer = time.AfterFunc(r.idle, func() {
		h.mu.Lock()
		if h.convs[id] != r || r.busy || r.asking {
			h.mu.Unlock()
			return
		}
		r.why = EndIdle
		h.mu.Unlock()
		r.c.Close()
	})
}

// Write sends line to the conversation's Claude Code.
func (h *Host) Write(id string, line []byte) error {
	h.mu.Lock()
	r, ok := h.convs[id]
	if ok {
		var head struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(line, &head) == nil && head.Type == "user" {
			r.busy = true
		}
		if head.Type == "control_response" {
			r.asking = false
		}
		h.arm(id, r)
	}
	h.mu.Unlock()
	if !ok {
		return ErrNotRunning
	}
	return r.c.Write(line)
}

// Say sends Claude Code what the user says, with the files attached to it, which it writes to the conversation's
// folder of files here.
func (h *Host) Say(id string, m Message) error {
	h.mu.Lock()
	_, ok := h.convs[id]
	h.mu.Unlock()
	if !ok {
		return ErrNotRunning
	}
	line, err := m.Line(FilesDir(h.Data, id))
	if err != nil {
		return err
	}
	return h.Write(id, line)
}

// Close ends the conversation's Claude Code, and returns once it ended and is no longer here, so that it can start
// again at once.
func (h *Host) Close(id string) {
	h.mu.Lock()
	r, ok := h.convs[id]
	if ok && r.why == "" {
		r.why = EndClosed
	}
	h.mu.Unlock()
	if ok {
		r.c.Close()
		<-r.gone
	}
}

// End closes the conversation id and then takes away its worktree, as Remove does.
func (h *Host) End(id, source string) error {
	h.Close(id)
	return Remove(h.Data, id, source)
}

// CloseAll ends every conversation here.
func (h *Host) CloseAll() {
	var wg sync.WaitGroup
	for _, id := range h.Running() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h.Close(id)
		}()
	}
	wg.Wait()
}

// Running are the conversations whose Claude Code runs here.
func (h *Host) Running() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	ids := make([]string, 0, len(h.convs))
	for id := range h.convs {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// Len is how many conversations run here.
func (h *Host) Len() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.convs)
}

// Dir is the folder the conversation id on the repository at source runs in on this computer: the repository itself
// when source is a folder here, or else a worktree of its own of kamar's clone, on the branch kamar/chat-<id> from
// the tip of origin's default branch, made with token the first time and kept for it to go on in; the home folder
// when source is empty. kamar's clone itself, which the tasks share, it never works in.
func Dir(data, id, source, token string) (string, error) {
	if source == "" {
		return os.UserHomeDir()
	}
	if filepath.IsAbs(source) {
		if info, err := os.Stat(source); err == nil && info.IsDir() {
			return source, nil
		}
	}
	dir := filepath.Join(data, "chats", id)
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		return dir, nil
	}
	clone := repo.CloneDir(data, source)
	branch := "kamar/chat-" + id
	var err error
	repo.Locked(clone, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		var c repo.Clone
		if c, err = repo.Sync(ctx, source, clone, token); err != nil {
			return
		}
		if err = os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
			return
		}
		if branches, berr := c.LocalBranches(ctx, branch); berr == nil && len(branches) > 0 {
			// Its worktree went, but not its branch, which may hold what it committed: it goes on from there.
			// git still knows the worktree that went, and adds none at its folder until it forgets it.
			if err = git(ctx, clone, "worktree", "prune"); err != nil {
				return
			}
			err = git(ctx, clone, "worktree", "add", "--quiet", dir, branch)
			return
		}
		var base string
		if base, err = c.DefaultBranch(ctx); err != nil {
			return
		}
		_, err = c.AddWorktree(ctx, dir, branch, base)
	})
	if err != nil {
		return "", err
	}
	return dir, nil
}

// Remove takes away the worktree Dir made for the conversation id on the repository at source, and its branch, once
// the conversation is closed: the worktree only when it holds no change left uncommitted, and the branch only when it
// holds no commit origin lacks, so that nothing of the user's goes. A repository that is a folder here, and the home
// folder, it leaves as they are. The files the user attached go always.
func Remove(data, id, source string) error {
	if err := os.RemoveAll(FilesDir(data, id)); err != nil {
		return err
	}
	if source == "" {
		return nil
	}
	if filepath.IsAbs(source) {
		if info, err := os.Stat(source); err == nil && info.IsDir() {
			return nil
		}
	}
	dir := filepath.Join(data, "chats", id)
	clone := repo.CloneDir(data, source)
	if _, err := os.Stat(filepath.Join(clone, ".git")); err != nil {
		return nil
	}
	branch := "kamar/chat-" + id
	var err error
	repo.Locked(clone, func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if _, serr := os.Stat(filepath.Join(dir, ".git")); serr == nil {
			var out string
			if out, err = gitOut(ctx, dir, "status", "--porcelain"); err != nil || out != "" {
				return
			}
			if err = (repo.Clone{Dir: clone}).RemoveWorktree(ctx, repo.Worktree{Dir: dir}); err != nil {
				return
			}
		} else if err = git(ctx, clone, "worktree", "prune"); err != nil {
			return
		}
		c := repo.Clone{Dir: clone}
		if branches, berr := c.LocalBranches(ctx, branch); berr != nil || len(branches) == 0 {
			return
		}
		var ahead string
		if ahead, err = gitOut(ctx, clone, "rev-list", "--count", branch, "--not", "--remotes"); err != nil || ahead != "0" {
			return
		}
		err = c.DeleteBranch(ctx, branch)
	})
	return err
}

func gitOut(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %v", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out)), nil
}

func git(ctx context.Context, dir string, args ...string) error {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Busy is how many conversations here are in a turn or ask the user something now: those stopping kamar would cut.
// One that waits for the user goes on in its session the next time.
func (h *Host) Busy() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, r := range h.convs {
		if r.busy || r.asking {
			n++
		}
	}
	return n
}

// InTurn says whether the conversation id runs here and is in a turn or asks the user something now.
func (h *Host) InTurn(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	r, ok := h.convs[id]
	return ok && (r.busy || r.asking)
}
