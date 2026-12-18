package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/repo"
)

// Spec is how a conversation's Claude Code starts on the computer that runs it: in the checkout of Repo, one of
// kamar's repositories by its source, or the home folder when empty; with Model, Effort and Permission, going on in Resume
// when it ran before. Idle is how long it may wait for the user before it stops; GitHub, the token to clone Repo with
// when this computer has no checkout of it yet.
type Spec struct {
	Repo       string        `json:"repo,omitempty"`
	Model      string        `json:"model,omitempty"`
	Effort     string        `json:"effort,omitempty"`
	Permission string        `json:"permission,omitempty"`
	Resume     string        `json:"resume,omitempty"`
	Idle       time.Duration `json:"idle,omitempty"`
	GitHub     string        `json:"github,omitempty"`
	// Worktree has it run in a worktree of its own also when Repo is a folder here, and Base is the branch its worktree
	// starts from, the default one when empty.
	Worktree bool   `json:"worktree,omitempty"`
	Base     string `json:"base,omitempty"`
	// Provider is the agent it talks with: Claude Code when empty or claude, or one of ACPAgents.
	Provider string `json:"provider,omitempty"`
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
	// folders hold each conversation's folder while it starts there or its worktree goes, one at a time.
	folders map[string]*sync.Mutex
}

// holdFolder keeps the folder of the conversation id to its caller until the function it returns is called.
func (h *Host) holdFolder(id string) func() {
	h.mu.Lock()
	if h.folders == nil {
		h.folders = map[string]*sync.Mutex{}
	}
	f, ok := h.folders[id]
	if !ok {
		f = &sync.Mutex{}
		h.folders[id] = f
	}
	h.mu.Unlock()
	f.Lock()
	return f.Unlock
}

type running struct {
	c      session
	idle   time.Duration
	timer  *time.Timer
	busy   bool
	asking bool
	why    string
	// leaving says closeQuiet ends it, so that nothing more is written to it.
	leaving bool
	// watch follows what each turn changes in the conversation's worktree; nil when it has none.
	watch *turnWatch
	// reads follows the subagents Claude Code has in the background, for watch; left says one was as the latest turn ended.
	reads Reader
	left  bool
	// writing is held while a line is written, with what goes before it, so that the lines go in the order they came.
	writing sync.Mutex
	// gone closes once the conversation is no longer here and OnEnd heard it ended.
	gone chan struct{}
}

// Start starts the conversation id's Claude Code as spec says.
func (h *Host) Start(id string, spec Spec) error {
	defer h.holdFolder(id)()
	h.mu.Lock()
	if _, ok := h.convs[id]; ok {
		h.mu.Unlock()
		return ErrRunning
	}
	h.mu.Unlock()
	dir, err := Dir(h.Data, id, spec)
	if err != nil {
		return err
	}
	files := FilesDir(h.Data, id)
	if err := os.MkdirAll(files, 0o700); err != nil {
		return err
	}
	r := &running{idle: spec.Idle, gone: make(chan struct{})}
	if dir == worktreeDir(h.Data, id) {
		r.watch = &turnWatch{w: repo.Worktree{Dir: dir}, base: spec.Base, repo: sourceDir(h.Data, spec.Repo)}
	}
	ready := make(chan struct{})
	heard := func(line []byte) {
		<-ready
		h.saw(id, r, line)
		h.say(id, line)
	}
	var c session
	if spec.Provider == "" || spec.Provider == "claude" {
		c, err = agent.StartChat(h.Binary, agent.Chat{Dir: dir, Model: spec.Model, Effort: spec.Effort, Permission: spec.Permission, Resume: spec.Resume, Env: h.Env,
			AddDirs: []string{files}}, heard)
	} else {
		c, err = startACP(acpSpec{Provider: spec.Provider, Dir: dir, Model: spec.Model, Resume: spec.Resume, Permission: spec.Permission,
			Data: h.Data, Env: h.Env}, heard)
	}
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
	_ = c.Write(agent.CommandsLine("kamar-commands"))
	go func() {
		<-c.Done()
		h.mu.Lock()
		if r.timer != nil {
			r.timer.Stop()
		}
		why := r.why
		cut := r.busy
		h.mu.Unlock()
		if cut {
			h.say(id, r.watch.ends())
		}
		h.mu.Lock()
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

// say has OnLine hear a line of the conversation's, when there is one.
func (h *Host) say(id string, line []byte) {
	if h.OnLine != nil && len(line) > 0 {
		h.OnLine(id, line)
	}
}

// saw keeps whether the conversation is in a turn, also one Claude Code starts by itself, or asks the user something, for
// it to stop only once it waits for the user with nothing asked. What a turn changed is said before the line that ends it.
func (h *Host) saw(id string, r *running, line []byte) {
	var head struct {
		Type    string `json:"type"`
		Subtype string `json:"subtype"`
		Request struct {
			Subtype string `json:"subtype"`
		} `json:"request"`
		// Event is what a line of kamar's own carries of an agent of the Agent Client Protocol.
		Event struct {
			Kind string `json:"kind"`
		} `json:"event"`
	}
	if json.Unmarshal(line, &head) != nil {
		return
	}
	if r.watch != nil && head.Type != "stream_event" {
		r.reads.Line(line)
	}
	ends := head.Type == "result" || (head.Type == eventLine && head.Event.Kind == TurnEnd)
	if ends {
		h.say(id, r.watch.ends())
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case head.Type == "system" && head.Subtype == "init":
		if !r.busy {
			// The lock is not held while git reads the worktree: busy keeps anybody else from taking it away.
			r.busy = true
			h.mu.Unlock()
			r.watch.starts(true)
			h.mu.Lock()
		}
		h.arm(id, r)
	case ends:
		r.busy, r.asking, r.left = false, false, r.reads.Background()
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

// Write sends line to the conversation's Claude Code, after those of the calls before it.
func (h *Host) Write(id string, line []byte) error {
	h.mu.Lock()
	r, ok := h.convs[id]
	h.mu.Unlock()
	if !ok {
		return ErrNotRunning
	}
	r.writing.Lock()
	defer r.writing.Unlock()
	h.mu.Lock()
	starts, left := false, r.left
	if ok = h.convs[id] == r && !r.leaving; ok {
		var head struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(line, &head) == nil && head.Type == "user" {
			starts, r.busy = !r.busy, true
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
	if starts {
		r.watch.starts(left)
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

// closeQuiet ends the conversation's Claude Code as Close does, unless it is in a turn or asks the user something, which
// it says with false. Write starts a turn under the same lock, so that none starts once this decided to end it.
func (h *Host) closeQuiet(id string) bool {
	h.mu.Lock()
	r, ok := h.convs[id]
	if ok && (r.busy || r.asking) {
		h.mu.Unlock()
		return false
	}
	if ok {
		r.leaving = true
	}
	h.mu.Unlock()
	h.Close(id)
	return true
}

// End closes the conversation id and then takes away its worktree, as Remove does.
func (h *Host) End(id, source string) error {
	defer h.holdFolder(id)()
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
