package factory

import (
	"encoding/json"
	"maps"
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

// fileHookFor writes the notes of the task's shelves in t.ShelfNotes, t.Brain and t.Decisions, and the user's preferences in
// t.ShelfNotes, where its agent's hook reads them and the agent searches them, keeping what the hook already showed in
// the task, and returns the hook; none when kamar has no binary to run it or the brain no notes.
func (f Factory) fileHookFor(t Task, id string, w repo.Worktree) fileHook {
	if f.Kamar == "" || len(t.Shelves) == 0 || w.Dir == "" {
		return fileHook{}
	}
	notes := map[string]memory.NoteCopy{}
	for _, from := range []map[string]string{t.Brain, t.Decisions} {
		for p, content := range from {
			notes[p] = memory.NoteCopy{Content: content}
		}
	}
	for p, n := range t.ShelfNotes {
		notes[p] = n
	}
	for p := range notes {
		shelf, archived := memory.ShelfOf(p)
		if !memory.IsNote(p) || archived || !filepath.IsLocal(p) ||
			!(strings.HasPrefix(p, "projects/") && slices.Contains(t.Shelves, shelf) || shelf == "me" && strings.HasPrefix(p, "me/")) {
			delete(notes, p)
		}
	}
	if !slices.ContainsFunc(slices.Collect(maps.Keys(notes)), func(p string) bool { return strings.HasPrefix(p, "projects/") }) {
		return fileHook{}
	}
	dir := TaskBrainDir(f.Data, id)
	for _, shelf := range []string{"projects", "me"} {
		if err := os.RemoveAll(filepath.Join(dir, shelf)); err != nil {
			return fileHook{}
		}
	}
	for p, n := range notes {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if os.MkdirAll(filepath.Dir(full), 0o700) != nil || os.WriteFile(full, []byte(n.Content), 0o600) != nil {
			return fileHook{}
		}
		if !n.Written.IsZero() {
			_ = os.Chtimes(full, n.Written, n.Written)
		}
	}
	command := []string{f.Kamar, "hook", "task-notes", "--brain", dir, "--repo", w.Dir}
	if t.RepoName != "" {
		command = append(command, "--repo-name", t.RepoName)
	}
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
	hooks, _ := settings["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
	}
	hooks["PreToolUse"] = []any{map[string]any{"matcher": fileNotesMatcher,
		"hooks": []any{map[string]any{"type": "command", "command": strings.Join(quoted, " "), "timeout": 30}}}}
	settings["hooks"] = hooks
	raw, err := json.Marshal(settings)
	if err != nil {
		return fileHook{}
	}
	return fileHook{settings: string(raw), dir: dir}
}

// searchNote tells the task's agent how to search the notes of its brain, when it has them.
func (f Factory) searchNote(h fileHook) string {
	if h.dir == "" {
		return ""
	}
	kamar, dir := shellQuote(f.Kamar), shellQuote(h.dir)
	return "\nThe brain's notes for this task, those of the project and the user's preferences, are in " + h.dir + ". Search them when " +
		"your work needs what earlier work learned, beyond the notes above and those kamar shows you on each file: `" + kamar +
		" note search --brain " + dir + " <words>` lists the notes that have to do with the words, the best first, and `" + kamar +
		" note show --brain " + dir + " <note>` prints one. Only read them: kamar writes that folder anew for each task.\n"
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
