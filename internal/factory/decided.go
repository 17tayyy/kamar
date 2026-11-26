package factory

import (
	"context"
	"fmt"
	"os/exec"
	"slices"
	"sort"
	"strings"

	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/memory/note"
	"github.com/17tayyy/kamar/internal/repo"
)

// genericTags are tags too common to say a decision is about what a task does.
var genericTags = map[string]bool{"decision": true, "decisions": true, "decisiones": true}

// touchedDecisions are the decision notes of the task that its change touches: those that cite or apply to a file it
// changes, or that carry a tag its text names.
func touchedDecisions(ctx context.Context, t Task, w repo.Worktree) []memory.DecisionNote {
	if len(t.Decisions) == 0 {
		return nil
	}
	files := changedFiles(ctx, w)
	text := " " + strings.ToLower(strings.Join(strings.FieldsFunc(t.Text, func(r rune) bool {
		return !(r == '-' || r == '_' || r == '/' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r > 127)
	}), " ")) + " "
	name := repo.Name(t.Source)
	var out []memory.DecisionNote
	for p, content := range t.Decisions {
		d, ok := memory.DecisionOf(p, []byte(content))
		if !ok {
			continue
		}
		hit := slices.ContainsFunc(files, func(f string) bool { return note.Reach([]byte(content), f, name, w.Dir, "") > 0 })
		if !hit {
			hit = slices.ContainsFunc(d.Tags, func(tag string) bool {
				tag = strings.ToLower(tag)
				return !genericTags[tag] && strings.Contains(text, " "+tag+" ")
			})
		}
		if hit {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// changedFiles are the files a task's change touches over its base.
func changedFiles(ctx context.Context, w repo.Worktree) []string {
	out, err := exec.CommandContext(ctx, "git", "-C", w.Dir, "diff", "--name-only", w.Base+"...HEAD").Output()
	if err != nil {
		return nil
	}
	var files []string
	for _, p := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if p = strings.TrimSpace(p); p != "" {
			files = append(files, p)
		}
	}
	return files
}

// decisionsPrompt is the part of a reviewer's prompt with the user's decisions the change touches, for it to say when
// the change goes against one.
func decisionsPrompt(ds []memory.DecisionNote) string {
	if len(ds) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\nThe user made these decisions for the project, and this change touches what they are about:\n")
	for _, d := range ds {
		fmt.Fprintf(&b, "- %s: %s", d.Name, d.Description)
		if len(d.AppliesTo) > 0 {
			fmt.Fprintf(&b, " (for %s)", strings.Join(d.AppliesTo, ", "))
		}
		b.WriteString("\n")
		if n, err := note.Parse([]byte(d.Content)); err == nil {
			if body := strings.TrimSpace(n.Body); body != "" {
				b.WriteString("  " + strings.ReplaceAll(clipRunes(body, 800), "\n", "\n  ") + "\n")
			}
		}
	}
	b.WriteString("When the change goes against one of them and the task does not ask for that, say so as a major finding that " +
		"names the decision. When the task does ask for it, say so as a minor finding, so that the user updates the decision.\n")
	return b.String()
}
