package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/account"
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
	Data string
	Env  []string
	// Identity is who the commits the user makes from a conversation are by, as kamar's own; empty for git's own.
	Identity repo.Identity
	// Account, when set, is the folder of the Claude Code configuration and login the conversations run with; empty for
	// those kamar runs with.
	Account func() (string, error)
	OnLine  func(id string, line []byte)
	OnEnd   func(id, why string, err error)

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

// leaveAfter is how long a conversation whose account is no longer its own waits for the user before it stops: enough
// for the next message of its queue to come.
const leaveAfter = 2 * time.Second

type running struct {
	c    session
	idle time.Duration
	// config is the folder of the account it runs with, as Account gave it, and moved says the conversations have
	// another now: it stops as soon as it waits for the user, and goes on in its session with that one.
	config string
	moved  bool
	timer  *time.Timer
	busy   bool
	asking bool
	why    string
	// leaving says closeQuiet ends it, so that nothing more is written to it.
	leaving bool
	// spec is how it started and session the one Claude Code said it is in, to go on in it. held is what was written to
	// it once it was stopping for having waited too long, and again says that has something of the user's: it starts
	// again with that, and nobody hears it stopped.
	spec    Spec
	session string
	held    [][]byte
	again   bool
	// watch follows what each turn changes in the conversation's worktree; nil when it has none.
	watch *turnWatch
	// reads follows the subagents Claude Code has in the background; left says one was as the latest turn ended.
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
	return h.run(id, spec, nil)
}

// claude says provider is Claude Code's, which the conversations run when they name none.
func claude(provider string) bool { return provider == "" || provider == "claude" }

// errClosedFirst is how run says the conversation was closed before it ran again.
var errClosedFirst = errors.New("the conversation was closed")

// run starts the conversation id's Claude Code as spec says, in the place of was, when not nil, which stopped while the
// user said something more: what was holds is written to the new one, before anything else.
func (h *Host) run(id string, spec Spec, was *running) error {
	dir, err := Dir(h.Data, id, spec)
	if err != nil {
		return err
	}
	files := FilesDir(h.Data, id)
	if err := os.MkdirAll(files, 0o700); err != nil {
		return err
	}
	config := ""
	// The account of the conversations is Claude Code's: another agent runs with its own login.
	if h.Account != nil && claude(spec.Provider) {
		if config, err = h.Account(); err != nil {
			return err
		}
		if err := account.CarrySession(h.Data, config, spec.Resume); err != nil {
			return fmt.Errorf("taking the conversation to the account of the conversations: %w", err)
		}
	}
	r := &running{idle: spec.Idle, config: config, spec: spec, busy: was != nil, gone: make(chan struct{})}
	if was != nil {
		// The turn what was holds starts is seen from here on.
		r.watch = was.watch
		r.watch.starts(was.left)
	} else if dir == worktreeDir(h.Data, id) {
		r.watch = &turnWatch{w: repo.Worktree{Dir: dir}, base: spec.Base, repo: sourceDir(h.Data, spec.Repo)}
	}
	ready := make(chan struct{})
	heard := func(line []byte) {
		<-ready
		h.saw(id, r, line)
		h.say(id, line)
	}
	var c session
	if claude(spec.Provider) {
		c, err = agent.StartChat(h.Binary, agent.Chat{Dir: dir, Model: spec.Model, Effort: spec.Effort, Permission: spec.Permission, Resume: spec.Resume, Env: h.Env,
			AddDirs: []string{files}, ConfigDir: config}, heard)
	} else {
		c, err = startACP(acpSpec{Provider: spec.Provider, Dir: dir, Model: spec.Model, Resume: spec.Resume, Permission: spec.Permission,
			Data: h.Data, Chat: id, Env: h.Env}, heard)
	}
	if err != nil {
		return err
	}
	r.c = c
	h.mu.Lock()
	for was != nil && was.why == EndIdle && len(was.held) > 0 {
		lines := was.held
		was.held = nil
		h.mu.Unlock()
		for _, line := range lines {
			if err := c.Write(line); err != nil {
				log.Printf("conversation %s: writing what was said while it stopped: %v", id, err)
			}
		}
		h.mu.Lock()
	}
	if was != nil && was.why != EndIdle {
		h.mu.Unlock()
		close(ready)
		c.Close()
		<-c.Done()
		return errClosedFirst
	}
	if h.convs == nil {
		h.convs = map[string]*running{}
	}
	h.convs[id] = r
	h.arm(id, r)
	h.mu.Unlock()
	if line, err := json.Marshal(map[string]string{"type": accountLine, "claude_config": account.Named(config)}); err == nil && claude(spec.Provider) {
		h.say(id, line)
	}
	close(ready)
	_ = c.Write(agent.CommandsLine("kamar-commands"))
	// The account may have changed since it was asked for.
	h.Moved("")
	go h.follow(id, r)
	return nil
}

// follow waits for the conversation's Claude Code to end and says so, with what the turn it cut had changed, unless the
// user said something while it stopped: then it starts again, in its session and with the account the conversations have
// now. One that does not start again is no longer here from the moment that is decided, so that Write takes nothing more
// for it.
func (h *Host) follow(id string, r *running) {
	<-r.c.Done()
	h.mu.Lock()
	if r.timer != nil {
		r.timer.Stop()
	}
	if r.busy && !r.again {
		h.mu.Unlock()
		h.say(id, r.watch.ends())
		h.mu.Lock()
	}
	err := r.c.Err()
	if r.again && r.why == EndIdle {
		spec := r.spec
		if r.session != "" {
			spec.Resume = r.session
		}
		h.mu.Unlock()
		e := h.run(id, spec, r)
		if e == nil {
			close(r.gone)
			return
		}
		h.mu.Lock()
		if !errors.Is(e, errClosedFirst) {
			err = e
			if r.why == EndIdle {
				r.why = EndFailed
			}
		}
	}
	why := r.why
	if h.convs[id] == r {
		delete(h.convs, id)
	}
	h.mu.Unlock()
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
		Session string `json:"session_id"`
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
	if head.Type != "stream_event" {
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
		if head.Session != "" {
			r.session = head.Session
		}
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
	idle := r.idle
	// A subagent left in the background would go with it: once that ends Claude Code starts a turn, and this comes again.
	if r.moved && !r.left && (idle <= 0 || idle > leaveAfter) {
		idle = leaveAfter
	}
	if idle <= 0 || r.busy || r.asking {
		return
	}
	r.timer = time.AfterFunc(idle, func() {
		h.mu.Lock()
		if h.convs[id] != r || r.busy || r.asking || r.why != "" {
			h.mu.Unlock()
			return
		}
		r.why = EndIdle
		h.mu.Unlock()
		r.c.Close()
	})
}

// Moved has the conversations that run with another account than the one they have now stop once they wait for the
// user, so that the next message goes on with it. Those that run with dir, when not empty, do too: the user signed in
// there again.
func (h *Host) Moved(dir string) {
	if h.Account == nil {
		return
	}
	now, err := h.Account()
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, r := range h.convs {
		if !r.moved && claude(r.spec.Provider) && (err != nil || r.config != now || dir != "" && r.config == dir) {
			r.moved = true
			h.arm(id, r)
		}
	}
}

// Write sends line to the conversation's Claude Code, after those of the calls before it. One that is stopping for having
// waited too long keeps it, and starts again with it when the user says something.
func (h *Host) Write(id string, line []byte) error {
	for {
		h.mu.Lock()
		r, ok := h.convs[id]
		h.mu.Unlock()
		if !ok {
			return ErrNotRunning
		}
		if here, err := h.writeTo(id, r, line); here {
			return err
		}
	}
}

// writeTo is Write for r, which it says is no longer the conversation's when it ended, or started again, meanwhile.
func (h *Host) writeTo(id string, r *running, line []byte) (here bool, err error) {
	r.writing.Lock()
	defer r.writing.Unlock()
	h.mu.Lock()
	if h.convs[id] != r {
		h.mu.Unlock()
		return false, nil
	}
	starts, left, ok := false, r.left, !r.leaving
	if ok {
		var head struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(line, &head) == nil && head.Type == "user" {
			starts, r.busy = !r.busy, true
			r.again = r.why == EndIdle
		}
		if head.Type == "control_response" {
			r.asking = false
		}
		if r.why == EndIdle {
			r.held = append(r.held, line)
			h.mu.Unlock()
			return true, nil
		}
		h.arm(id, r)
	}
	h.mu.Unlock()
	if !ok {
		return true, ErrNotRunning
	}
	if starts {
		r.watch.starts(left)
	}
	return true, r.c.Write(line)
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
	if ok {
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

// holdTurns keeps the conversation id from starting a turn here until the function it returns is called: what is
// written to it meanwhile waits. It says whether it is in one already.
func (h *Host) holdTurns(id string) (release func(), busy bool) {
	h.mu.Lock()
	r, ok := h.convs[id]
	h.mu.Unlock()
	if !ok {
		return func() {}, false
	}
	r.writing.Lock()
	h.mu.Lock()
	busy = r.busy || r.asking
	h.mu.Unlock()
	return r.writing.Unlock, busy
}

// InTurn says whether the conversation id runs here and is in a turn or asks the user something now.
func (h *Host) InTurn(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	r, ok := h.convs[id]
	return ok && (r.busy || r.asking)
}
