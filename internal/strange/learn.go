package strange

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"slices"
	"strings"

	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/memory/note"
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
		if gr, ok := upstream(ctx, src); ok {
			repos = append(repos, gr.String())
		}
	}
	return memory.Brain{Store: s.Store}.ShelvesOf(repos)
}

func upstream(ctx context.Context, source string) (github.Repo, bool) {
	if gr, ok := github.ParseRemote(source); ok {
		return gr, true
	}
	gr, err := github.Upstream(ctx, source)
	return gr, err == nil
}

// NotesFor is what the user's brain says for a task: their preferences, and what its project's shelves say.
func (s *Strange) NotesFor(ctx context.Context, t store.Task) string {
	return memory.Brain{Store: s.Store}.ForWork(s.shelvesOf(ctx, t.Source), repo.Name(t.Source))
}

// shelfFor is the shelf where what a task on a repository learned goes: its project's in the brain, or one named
// after kamar's project of the repository, or after the repository; known says whether remotes.yaml ties the
// repository to it.
func (s *Strange) shelfFor(ctx context.Context, source string) (shelf string, known bool) {
	if shelves := s.shelvesOf(ctx, source); len(shelves) > 0 {
		return shelves[0], true
	}
	for _, name := range []string{s.Config.Get().ProjectOf(source), repo.Name(source)} {
		if id, err := memory.Stem(strings.ToLower(name)); err == nil {
			if _, err := memory.Folder(id); err == nil {
				return id, false
			}
		}
	}
	return "me", false
}

// linkShelf adds a repository to remotes.yaml with the shelf where what its tasks learned goes, so that its next
// tasks read it.
func (s *Strange) linkShelf(ctx context.Context, source, shelf string) {
	gr, ok := upstream(ctx, source)
	if !ok || shelf == "me" {
		return
	}
	added, err := memory.Brain{Store: s.Store}.AddRemote(gr.String(), memory.Remote{Project: shelf, Dir: gr.Name}, "Strange")
	if err != nil {
		log.Printf("tying %s to the shelf %s in remotes.yaml: %v", gr, shelf, err)
	} else if added {
		log.Printf("%s had no project in remotes.yaml: tied to the shelf %s, where what its tasks learn goes", gr, shelf)
	}
}

// Learned proposes to the user, as a card on kamar's home page, the notes a task's agent proposed from what it
// learned, each checked as the brain checks a note, and none that would take the place of one the brain has. A task
// has one proposal waiting at most: a new one takes the place of the one before, with the notes of both, the newer
// text of those named the same.
func (s *Strange) Learned(ctx context.Context, id string) {
	t, err := s.Store.Get(id)
	if err != nil || len(t.Report) == 0 {
		return
	}
	var r struct{ Learned []memory.Lesson }
	if json.Unmarshal(t.Report, &r) != nil || len(r.Learned) == 0 {
		return
	}
	project, known := s.shelfFor(ctx, t.Source)
	var items []store.Item
	for _, l := range r.Learned {
		shelf, content, err := l.Note(project)
		if err != nil {
			continue
		}
		stem, _ := memory.Stem(strings.TrimSpace(l.Name))
		it := store.Item{Kind: store.ItemNote, Shelf: shelf, Note: string(content), Task: stem + ": " + strings.TrimSpace(l.Description)}
		if s.inBrain(it) {
			continue
		}
		items = append(items, it)
	}
	if len(items) == 0 {
		return
	}
	why := fmt.Sprintf("What task %s (%s) learned, to keep in your brain.", t.ID, clip(firstLine(t.Text), 80))
	if s.speaksSpanish() {
		why = fmt.Sprintf("Lo que aprendió el trabajo %s (%s), para guardarlo en tu cerebro.", t.ID, clip(firstLine(t.Text), 80))
	}
	for range 3 {
		pending, err := s.Store.PendingOf(t.ID)
		if err != nil {
			return
		}
		p := store.Proposal{Task: t.ID, Why: why, Items: s.carry(items, pending)}
		_, err = s.Store.ReplacePending(p, ids(pending))
		if err == nil && !known {
			s.linkShelf(ctx, t.Source, project)
		}
		if !errors.Is(err, store.ErrStale) {
			return
		}
	}
}

func ids(ps []store.Proposal) []string {
	var out []string
	for _, p := range ps {
		out = append(out, p.ID)
	}
	return out
}

// carry is items with those of the older proposals, the newest first, that none of items or of a newer one names,
// and that the brain does not have yet.
func (s *Strange) carry(items []store.Item, older []store.Proposal) []store.Item {
	out := slices.Clone(items)
	seen := map[string]bool{}
	for _, it := range out {
		seen[itemKey(it)] = true
	}
	for i := len(older) - 1; i >= 0; i-- {
		for _, it := range older[i].Items {
			if k := itemKey(it); !seen[k] && !s.inBrain(it) {
				seen[k] = true
				out = append(out, it)
			}
		}
	}
	return out
}

// itemKey is what makes two items the same: a note's path, or its shelf and name.
func itemKey(it store.Item) string {
	if it.Kind != store.ItemNote {
		return strings.Join([]string{it.Kind, it.Target, it.Repo, it.Task}, "\x00")
	}
	if it.Path != "" {
		return "path\x00" + it.Path
	}
	name, _ := NoteHead(it)
	return "note\x00" + it.Shelf + "\x00" + name
}

// inBrain says whether the new note an item proposes is in the brain already.
func (s *Strange) inBrain(it store.Item) bool {
	if it.Kind != store.ItemNote || it.Path != "" {
		return false
	}
	folder, err := memory.Folder(it.Shelf)
	name, _ := NoteHead(it)
	stem, err2 := memory.Stem(name)
	if err != nil || err2 != nil {
		return false
	}
	_, err = s.Store.BrainFile(folder + "/" + stem + ".md")
	return err == nil
}

// NoteHead is the name and the description of the note an item proposes, from its frontmatter, or from the line the
// item shows when that does not parse.
func NoteHead(it store.Item) (name, description string) {
	if n, err := note.Parse([]byte(it.Note)); err == nil && n.Name != "" {
		return n.Name, n.Description
	}
	name, description, _ = strings.Cut(it.Task, ": ")
	return strings.TrimSpace(name), strings.TrimSpace(description)
}

// learnedWhy finds the task in the reason of a proposal Learned made before proposals named their task.
var learnedWhy = regexp.MustCompile(`^(?:What task|Lo que aprendió el trabajo) ([0-9a-f]+) \(`)

// JoinPending leaves one proposal waiting for each task, as Learned does, for those proposed before it did: each
// proposal of a task's names it, and the newest of each task carries the notes of the others, which it supersedes.
// It returns how many it superseded; a second time, none.
func (s *Strange) JoinPending() (int, error) {
	ps, err := s.Store.Proposals("", true, 100000)
	if err != nil {
		return 0, err
	}
	for _, p := range ps {
		if p.Task != "" || p.Conversation != "" {
			continue
		}
		m := learnedWhy.FindStringSubmatch(p.Why)
		if m == nil {
			continue
		}
		if t, err := s.Store.Get(m[1]); err == nil && t.ID == m[1] {
			if err := s.Store.SetProposalTask(p.ID, t.ID); err != nil {
				return 0, err
			}
		}
	}
	if ps, err = s.Store.Proposals("", true, 100000); err != nil {
		return 0, err
	}
	n := 0
	seen := map[string]bool{}
	for _, p := range ps {
		if p.Task == "" || seen[p.Task] {
			continue
		}
		seen[p.Task] = true
		pending, err := s.Store.PendingOf(p.Task)
		if err != nil {
			return n, err
		}
		if len(pending) < 2 {
			continue
		}
		newest, older := pending[len(pending)-1], pending[:len(pending)-1]
		newest.Items = s.carry(newest.Items, older)
		if _, err := s.Store.ReplacePending(newest, ids(older)); err != nil {
			return n, err
		}
		n += len(older)
	}
	return n, nil
}

// speaksSpanish says whether kamar writes in Spanish for the user.
func (s *Strange) speaksSpanish() bool {
	l := strings.ToLower(strings.TrimSpace(s.Config.Get().Strange.Language))
	return strings.HasPrefix(l, "es") || strings.HasPrefix(l, "spanish") || strings.HasPrefix(l, "castellano")
}
