package hook

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/memory/link"
	"github.com/17tayyy/kamar/internal/memory/note"
	"github.com/17tayyy/kamar/internal/memory/repos"
)

// Pick is how many notes a message of the user brings at most, the score from which one has to do with it, and how
// close to the best note of the message, given before or not, another has to score, as a share of its score: a note
// that shares only one of the words the best ones share is noise, though it passes MinScore.
type Pick struct {
	Max       int
	MinScore  float64
	BestShare float64
}

// PromptNotes is what a message of the user in a session brings from the brain: the notes of the project of the
// session's repository that have to do with its text, as memory.RankNotes scores them, by name, description and
// path, those the session has not been shown yet and at most pick.Max of them, scoring pick.MinScore and pick.BestShare
// of the best. Empty when none does.
// The text is read and dropped: only the paths of the notes shown are kept, as FileNotes keeps them.
func PromptNotes(in Input, env Env, pick Pick) string {
	if pick.Max <= 0 || strings.TrimSpace(in.Prompt) == "" {
		return ""
	}
	dir, isRepo := toplevel(in.Cwd)
	if !isRepo {
		return ""
	}
	main := repos.InMain(dir)
	project := env.Repos.ProjectOf(main)
	if project == "" {
		return ""
	}
	shelf := filepath.Join(env.Brain, "projects", project)
	paths, _ := filepath.Glob(filepath.Join(shelf, "*.md"))
	var notes []*note.Note
	where := map[*note.Note]string{}
	superseded := map[string]bool{}
	for _, p := range paths {
		if filepath.Base(p) == "MEMORY.md" {
			continue
		}
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		n, err := note.Parse(data)
		if err != nil {
			continue
		}
		if n.Name == "" {
			n.Name = strings.TrimSuffix(filepath.Base(p), ".md")
		}
		for _, old := range n.Supersedes {
			superseded[old] = true
		}
		notes = append(notes, n)
		where[n] = p
	}
	shown := seen(env.Brain, in.SessionID)
	var b strings.Builder
	var given []string
	ranked := memory.RankNotes(in.Prompt, filepath.Base(main), notes)
	floor := pick.MinScore
	if len(ranked) > 0 {
		floor = max(floor, ranked[0].Score*pick.BestShare)
	}
	for _, r := range ranked {
		if len(given) == pick.Max || r.Score < floor {
			break
		}
		p := where[r.Note]
		if shown[p] || superseded[r.Note.Name] || superseded[strings.TrimSuffix(filepath.Base(p), ".md")] {
			continue
		}
		rel, _ := filepath.Rel(env.Brain, p)
		fmt.Fprintf(&b, "- %s (%s)", r.Note.Name, link.MemoryDir(env.Brain, env.Home, filepath.ToSlash(rel)))
		if r.Note.Kind == note.Pitfall {
			b.WriteString(", a pitfall")
		}
		if d := r.Note.Description; d != "" && d != r.Note.Name {
			b.WriteString(": " + d)
		}
		b.WriteString("\n")
		given = append(given, p)
	}
	if len(given) == 0 {
		return ""
	}
	remember(env.Brain, in.SessionID, given)
	keep(env.Brain, promptedDir, in.SessionID, given)
	return fmt.Sprintf("kamar: notes of the brain's project %q that may bear on this message; read the ones that do before you answer:\n", project) +
		strings.TrimRight(b.String(), "\n")
}
