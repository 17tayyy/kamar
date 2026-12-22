package strange

import (
	"context"
	"log"
	"maps"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/wong/memory/check"
	"github.com/17tayyy/wong/memory/note"
)

// marksWait is how long a task waits for git to say which of its notes are to review.
const marksWait = time.Minute

// noteMarks keeps how the notes whose sources changed are marked, while the main branches of kamar's clones stay where
// they are: the brain's own check asks git about each file a note cites, and a burst of tasks asks for the same notes.
type noteMarks struct {
	// wait, when set, is how long a task waits for its marks, instead of marksWait.
	wait time.Duration

	// mu is never held while git runs, which may hang.
	mu    sync.Mutex
	heads string
	marks map[string]string
	// cache is what git said of the clones, while no task has it: one alone may use it at a time.
	cache *check.Cache
	// hung counts the questions to git that nobody waits for any longer.
	hung int
}

// at is how to mark a note as the clones in dirs are now, by the name the notes cite each by, and what keeps in the
// file at path what git said of them. The brain's check does not end git with a context: once ctx is over, or marksWait,
// the notes go without marks, as they do while a git of before still hangs.
func (m *noteMarks) at(ctx context.Context, dirs map[string]string, path string) (mark func(n *note.Note, written time.Time) string, done func()) {
	wait := marksWait
	if m.wait > 0 {
		wait = m.wait
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	var read strings.Builder
	for _, name := range slices.Sorted(maps.Keys(dirs)) {
		head, _ := exec.CommandContext(ctx, "git", "-C", dirs[name], "rev-parse", "--verify", "-q", "origin/HEAD^{commit}").Output()
		read.WriteString(name + "\x00" + dirs[name] + "\x00" + string(head) + "\x00")
	}
	heads := read.String()
	m.mu.Lock()
	if m.marks == nil || m.heads != heads {
		m.heads, m.marks, m.cache = heads, map[string]string{}, nil
	}
	marks, cache, gaveUp := m.marks, m.cache, m.hung > 0
	m.cache = nil
	m.mu.Unlock()
	if cache == nil {
		cache = check.OpenCache(path)
	}
	mark = func(n *note.Note, written time.Time) string {
		since := check.Since(n, written)
		key := since.String() + "\x00" + strings.Join(n.Sources, "\x00")
		m.mu.Lock()
		was, ok := marks[key]
		m.mu.Unlock()
		if ok || gaveUp {
			return was
		}
		said := make(chan string, 1)
		go func() { said <- check.Mark(cache.Changes(n.Sources, dirs, "origin/HEAD", since)) }()
		select {
		case now := <-said:
			// What did not change costs no git again, as the cache keeps it, and may be git failing to tell.
			if now != "" {
				m.mu.Lock()
				marks[key] = now
				m.mu.Unlock()
			}
			return now
		case <-ctx.Done():
			log.Printf("git did not say in time which notes of the brain are to review: a task goes without it")
			gaveUp = true
			m.mu.Lock()
			m.hung++
			m.mu.Unlock()
			go func() {
				<-said
				m.mu.Lock()
				m.hung--
				m.mu.Unlock()
			}()
			return ""
		}
	}
	return mark, func() {
		cancel()
		if gaveUp {
			// The git that hangs has the cache.
			return
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		_ = cache.Save()
		if m.heads == heads {
			m.cache = cache
		}
	}
}
