package strange

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// The user's brain around kamar's tasks: what it says for each, which its agents read, and what each learned, which
// the user approves into it.

// shelvesOf are the brain's shelves for the projects of the repositories at these sources, as its remotes.yaml maps
// them by owner/name.
func (s *Strange) shelvesOf(ctx context.Context, sources ...string) []string {
	var repos []string
	for _, src := range sources {
		if gr, ok := github.ParseRemote(src); ok {
			repos = append(repos, gr.String())
		} else if gr, err := github.Upstream(ctx, src); err == nil {
			repos = append(repos, gr.String())
		}
	}
	return memory.Brain{Store: s.Store}.ShelvesOf(repos)
}

// NotesFor is what the user's brain says for a task: their preferences, and what its project's shelves say.
func (s *Strange) NotesFor(ctx context.Context, t store.Task) string {
	return memory.Brain{Store: s.Store}.ForWork(s.shelvesOf(ctx, t.Source), repo.Name(t.Source))
}

// shelfFor is the shelf where what a task on a repository learned goes: its project's in the brain, or one named
// after kamar's project of the repository, or after the repository.
func (s *Strange) shelfFor(ctx context.Context, source string) string {
	if shelves := s.shelvesOf(ctx, source); len(shelves) > 0 {
		return shelves[0]
	}
	for _, name := range []string{s.Config.Get().ProjectOf(source), repo.Name(source)} {
		if id, err := memory.Stem(strings.ToLower(name)); err == nil {
			if _, err := memory.Folder(id); err == nil {
				return id
			}
		}
	}
	return "me"
}

// Learned proposes to the user, as a card on kamar's home page, the notes a task's agent proposed from what it
// learned, each checked as the brain checks a note, and none that would take the place of one the brain has.
func (s *Strange) Learned(ctx context.Context, id string) {
	t, err := s.Store.Get(id)
	if err != nil || len(t.Report) == 0 {
		return
	}
	var r struct{ Learned []memory.Lesson }
	if json.Unmarshal(t.Report, &r) != nil || len(r.Learned) == 0 {
		return
	}
	project := s.shelfFor(ctx, t.Source)
	var items []store.Item
	for _, l := range r.Learned {
		shelf, content, err := l.Note(project)
		if err != nil {
			continue
		}
		folder, _ := memory.Folder(shelf)
		stem, _ := memory.Stem(strings.TrimSpace(l.Name))
		if _, err := s.Store.BrainFile(folder + "/" + stem + ".md"); err == nil {
			continue
		}
		items = append(items, store.Item{Kind: store.ItemNote, Shelf: shelf, Note: string(content),
			Task: stem + ": " + strings.TrimSpace(l.Description)})
	}
	if len(items) == 0 {
		return
	}
	why := fmt.Sprintf("What task %s (%s) learned, to keep in your brain.", t.ID, clip(firstLine(t.Text), 80))
	if s.speaksSpanish() {
		why = fmt.Sprintf("Lo que aprendió el trabajo %s (%s), para guardarlo en tu cerebro.", t.ID, clip(firstLine(t.Text), 80))
	}
	_, _ = s.Store.Propose(store.Proposal{Why: why, Items: items})
}

// speaksSpanish says whether kamar writes in Spanish for the user.
func (s *Strange) speaksSpanish() bool {
	l := strings.ToLower(strings.TrimSpace(s.Config.Get().Strange.Language))
	return strings.HasPrefix(l, "es") || strings.HasPrefix(l, "spanish") || strings.HasPrefix(l, "castellano")
}
