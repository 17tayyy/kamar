package strange

import (
	"context"
	"maps"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/wong/memory/check"
	"github.com/17tayyy/wong/memory/note"
)

// noteMarks keeps how the notes whose sources changed are marked, while the main branches of kamar's clones stay where
// they are: the brain's own check asks git about each file a note cites, and a burst of tasks asks for the same notes.
type noteMarks struct {
	mu    sync.Mutex
	heads string
	cache *check.Cache
	marks map[string]string
}

// at is how to mark a note as the clones in dirs are now, by the name the notes cite each by, and what keeps in the
// file at path what git said of them.
func (m *noteMarks) at(ctx context.Context, dirs map[string]string, path string) (mark func(n *note.Note, written time.Time) string, save func()) {
	var heads strings.Builder
	for _, name := range slices.Sorted(maps.Keys(dirs)) {
		head, _ := exec.CommandContext(ctx, "git", "-C", dirs[name], "rev-parse", "--verify", "-q", "origin/HEAD^{commit}").Output()
		heads.WriteString(name + "\x00" + dirs[name] + "\x00" + string(head) + "\x00")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cache == nil || m.heads != heads.String() {
		m.heads, m.cache, m.marks = heads.String(), check.OpenCache(path), map[string]string{}
	}
	mark = func(n *note.Note, written time.Time) string {
		since := check.Since(n, written)
		key := since.String() + "\x00" + strings.Join(n.Sources, "\x00")
		m.mu.Lock()
		defer m.mu.Unlock()
		if was, ok := m.marks[key]; ok {
			return was
		}
		said := check.Mark(m.cache.Changes(n.Sources, dirs, "origin/HEAD", since))
		// What did not change costs no git again, as the cache keeps it, and may be git failing to tell.
		if said != "" {
			m.marks[key] = said
		}
		return said
	}
	return mark, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		_ = m.cache.Save()
	}
}
