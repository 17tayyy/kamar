package factory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/repo"
)

// fileHook is how the agent of a task hears of the notes of its brain on each file it reads or changes: the Claude
// Code settings with the hook that tells it, and the folder with the notes, which its tools may read.
type fileHook struct {
	settings, dir string
}

// fileNotesMatcher are the tools the hook of a task's agent answers, those that read or change files.
const fileNotesMatcher = "Read|Edit|MultiEdit|Write|NotebookEdit|Bash"

// TaskBrainDir is where kamar keeps the notes of a task's brain for its agent's hook, and what the hook already showed.
func TaskBrainDir(data, id string) string { return filepath.Join(data, "task-brain", id) }

// fileHookFor writes the notes of the task's shelves in t.Brain and t.Decisions where its agent's hook reads them, keeping what the hook
// already showed in the task, and returns the hook; none when kamar has no binary to run it or the brain no notes.
func (f Factory) fileHookFor(t Task, id string, w repo.Worktree) fileHook {
	if f.Kamar == "" || len(t.Shelves) == 0 || w.Dir == "" {
		return fileHook{}
	}
	notes := map[string]string{}
	for _, from := range []map[string]string{t.Brain, t.Decisions} {
		for p, content := range from {
			if shelf, archived := memory.ShelfOf(p); memory.IsNote(p) && !archived && strings.HasPrefix(p, "projects/") &&
				slices.Contains(t.Shelves, shelf) && filepath.IsLocal(p) {
				notes[p] = content
			}
		}
	}
	if len(notes) == 0 {
		return fileHook{}
	}
	dir := TaskBrainDir(f.Data, id)
	if err := os.RemoveAll(filepath.Join(dir, "projects")); err != nil {
		return fileHook{}
	}
	for p, content := range notes {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if os.MkdirAll(filepath.Dir(full), 0o700) != nil || os.WriteFile(full, []byte(content), 0o600) != nil {
			return fileHook{}
		}
	}
	command := []string{f.Kamar, "hook", "task-notes", "--brain", dir, "--repo", w.Dir}
	for _, s := range t.Shelves {
		command = append(command, "--shelf", s)
	}
	quoted := make([]string, len(command))
	for i, c := range command {
		quoted[i] = shellQuote(c)
	}
	var settings map[string]any
	if json.Unmarshal([]byte(agentSettings), &settings) != nil {
		return fileHook{}
	}
	settings["hooks"] = map[string]any{"PreToolUse": []any{map[string]any{"matcher": fileNotesMatcher,
		"hooks": []any{map[string]any{"type": "command", "command": strings.Join(quoted, " "), "timeout": 30}}}}}
	raw, err := json.Marshal(settings)
	if err != nil {
		return fileHook{}
	}
	return fileHook{settings: string(raw), dir: dir}
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
