package queue

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"sort"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/vault"
)

// LiveChanges is what a running task's worktree changes over its base, as it is sent: its files and commits, and when
// it was read.
type LiveChanges struct {
	repo.Live
	At time.Time `json:"at"`
}

// live sends, every so often while a task runs, what its worktree changes over its base, when that changed since it
// last sent it, and otherwise that it is still what it sent.
type live struct {
	record  Record
	id      string
	every   time.Duration
	limit   int
	secrets map[string]string
	mu      sync.Mutex
	wt      repo.Worktree
	sent    [sha256.Size]byte
	stamp   string
	ever    bool
	stopped chan struct{}
	done    chan struct{}
}

func startLive(ctx context.Context, record Record, id string, every time.Duration, limit int, secrets map[string]string) *live {
	l := &live{record: record, id: id, every: every, limit: limit, secrets: secrets, stopped: make(chan struct{}), done: make(chan struct{})}
	if every <= 0 {
		close(l.done)
		return l
	}
	go func() {
		defer close(l.done)
		tick := time.NewTicker(every)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-l.stopped:
				return
			case <-tick.C:
				l.send(ctx)
			}
		}
	}()
	return l
}

// at says where the task's worktree is, once it has one.
func (l *live) at(wt repo.Worktree) {
	if wt.Dir == "" {
		return
	}
	l.mu.Lock()
	l.wt = wt
	l.mu.Unlock()
}

// send reads the worktree and records what it changes, unless it is what it sent last: then it only says it looked.
// Git's status, cheaper than the diffs, tells first whether anything may have changed.
func (l *live) send(ctx context.Context) {
	l.mu.Lock()
	wt := l.wt
	l.mu.Unlock()
	if wt.Dir == "" {
		return
	}
	rctx, cancel := context.WithTimeout(ctx, max(l.every, 30*time.Second))
	defer cancel()
	stamp, err := wt.Stamp(rctx)
	if err != nil {
		return
	}
	if l.ever && stamp == l.stamp {
		_ = l.record.LiveChanges(l.id, nil)
		return
	}
	now, err := wt.Live(rctx, l.limit)
	if err != nil {
		return
	}
	sum := fingerprint(now)
	if l.ever && sum == l.sent {
		l.stamp = stamp
		_ = l.record.LiveChanges(l.id, nil)
		return
	}
	data, err := json.Marshal(LiveChanges{Live: now, At: time.Now().UTC()})
	if err != nil {
		return
	}
	if hide := account.Hide(l.secrets); len(hide) > 0 {
		data = []byte(vault.Redact(string(data), hide))
		if !json.Valid(data) {
			return
		}
	}
	if err := l.record.LiveChanges(l.id, data); err == nil {
		l.sent, l.stamp, l.ever = sum, stamp, true
	}
}

// fingerprint tells one state of a worktree's changes from another by what they change, not when the files were
// written.
func fingerprint(now repo.Live) [sha256.Size]byte {
	files := make([]repo.Change, len(now.Files))
	for i, f := range now.Files {
		files[i] = f.Change
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	data, _ := json.Marshal(struct {
		Files   []repo.Change
		Commits []repo.Made
	}{files, now.Commits})
	return sha256.Sum256(data)
}

// stop ends the sending, once what it was sending is sent.
func (l *live) stop() {
	select {
	case <-l.stopped:
	default:
		close(l.stopped)
	}
	<-l.done
}
