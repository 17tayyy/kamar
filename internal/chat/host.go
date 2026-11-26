package chat

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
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
}

// Start starts the conversation id's Claude Code as spec says.
func (h *Host) Start(id string, spec Spec) error {
	h.mu.Lock()
	if _, ok := h.convs[id]; ok {
		h.mu.Unlock()
		return ErrRunning
	}
	h.mu.Unlock()
	dir, err := Dir(h.Data, spec.Repo, spec.GitHub)
	if err != nil {
		return err
	}
	r := &running{idle: spec.Idle}
	ready := make(chan struct{})
	c, err := agent.StartChat(h.Binary, agent.Chat{Dir: dir, Model: spec.Model, Permission: spec.Permission, Resume: spec.Resume, Env: h.Env},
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

// Close ends the conversation's Claude Code, and returns once it ended.
func (h *Host) Close(id string) {
	h.mu.Lock()
	r, ok := h.convs[id]
	if ok && r.why == "" {
		r.why = EndClosed
	}
	h.mu.Unlock()
	if ok {
		r.c.Close()
		<-r.c.Done()
	}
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

// Dir is the folder a conversation on the repository at source runs in on this computer: the repository itself when
// source is a folder here, or else kamar's clone of it, made with token the first time; the home folder when source
// is empty.
func Dir(data, source, token string) (string, error) {
	if source == "" {
		return os.UserHomeDir()
	}
	if filepath.IsAbs(source) {
		if info, err := os.Stat(source); err == nil && info.IsDir() {
			return source, nil
		}
	}
	dir := repo.CloneDir(data, source)
	if info, err := os.Stat(filepath.Join(dir, ".git")); err == nil && info.IsDir() {
		return dir, nil
	}
	var err error
	repo.Locked(dir, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		_, err = repo.Sync(ctx, source, dir, token)
	})
	if err != nil {
		return "", err
	}
	return dir, nil
}
