package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/17tayyy/wong/memory/hook"
	"github.com/17tayyy/wong/memory/link"
	"github.com/17tayyy/wong/memory/repos"

	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/memory"
)

// maxCursorContext is the most Cursor takes from a hook: it drops any longer context whole.
const maxCursorContext = 10000

// sharedRepos are the shelves the linked repositories of reg read besides their project's, as the also of the brain's
// remotes.yaml says: a registry for each, with the folders of the repositories that read it, for the hooks to answer
// with its notes as they do with a project's.
func sharedRepos(ctx context.Context, brain string, reg repos.Registry) []repos.Registry {
	content, err := os.ReadFile(filepath.Join(brain, memory.RemotesFile))
	if err != nil {
		return nil
	}
	projects := memory.Sharing(content)
	var out []repos.Registry
	for _, project := range projects {
		for _, dir := range reg[project] {
			origin := originOf(ctx, dir)
			name, ok := repos.GitHubRepo(origin)
			if gr, known := github.ParseRemote(origin); known {
				name, ok = gr.String(), true
			}
			if !ok {
				continue
			}
			rm, _ := memory.RemoteIn(content, name)
			for _, shelf := range rm.Shared() {
				if shelf == project {
					continue
				}
				i := slices.IndexFunc(out, func(r repos.Registry) bool { return r[shelf] != nil })
				if i < 0 {
					i, out = len(out), append(out, repos.Registry{})
				}
				out[i].Add(shelf, dir)
			}
		}
	}
	return out
}

// fileNotes is hook.FileNotes with the notes of the shelves the file's repository shares with others after those of
// its project.
func fileNotes(ctx context.Context, in hook.Input, env hook.Env) string {
	answers := []string{hook.FileNotes(in, env)}
	for _, reg := range sharedRepos(ctx, env.Brain, env.Repos) {
		env.Repos = reg
		answers = append(answers, hook.FileNotes(in, env))
	}
	return joinAnswers(env.Agent, answers)
}

// joinAnswers is one answer of the hook on files with the context of all of them, in the agent's format.
func joinAnswers(agent hook.Agent, answers []string) string {
	first := answers[0]
	answers = slices.DeleteFunc(answers, func(a string) bool { return a == "" || a == "{}" })
	if len(answers) == 0 {
		return first
	}
	if len(answers) == 1 {
		return answers[0]
	}
	if agent == hook.OpenCode {
		return strings.Join(answers, "\n")
	}
	type told struct {
		Event string `json:"hookEventName"`
		Text  string `json:"additionalContext"`
	}
	type answer struct {
		Cursor string `json:"additional_context,omitempty"`
		Rest   *told  `json:"hookSpecificOutput,omitempty"`
	}
	var whole answer
	for i, a := range answers {
		var next answer
		if json.Unmarshal([]byte(a), &next) != nil {
			return answers[0]
		}
		switch {
		case i == 0:
			whole = next
		case whole.Rest != nil && next.Rest != nil:
			whole.Rest.Text += "\n" + next.Rest.Text
		case len(whole.Cursor)+1+len(next.Cursor) <= maxCursorContext:
			whole.Cursor += "\n" + next.Cursor
		}
	}
	out, _ := json.Marshal(whole)
	return string(out)
}

// promptNotes is hook.PromptNotes with the notes of the shelves the session's repository shares with others after those
// of its project, as many as pick leaves room for.
func promptNotes(ctx context.Context, in hook.Input, env hook.Env, pick hook.Pick) string {
	if pick.Max <= 0 {
		return ""
	}
	var blocks []string
	for _, reg := range append([]repos.Registry{env.Repos}, sharedRepos(ctx, env.Brain, env.Repos)...) {
		env.Repos = reg
		if notes := hook.PromptNotes(in, env, pick); notes != "" {
			blocks = append(blocks, notes)
			pick.Max -= strings.Count(notes, "\n- ")
		}
	}
	return strings.Join(blocks, "\n")
}

// sharedShelves tells a session that starts which shelves its repository shares with others, whose notes reach it as it
// touches files or the user writes, and where they are; those the brain does not have are left out.
func sharedShelves(ctx context.Context, in hook.Input, env hook.Env) string {
	dir := in.Cwd
	if out, err := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--show-toplevel").Output(); err == nil {
		dir = strings.TrimSpace(string(out))
	}
	var b strings.Builder
	for _, reg := range sharedRepos(ctx, env.Brain, env.Repos) {
		if shelf := reg.ProjectOf(repos.InMain(dir)); shelf != "" && fileExists(filepath.Join(env.Brain, "projects", shelf, memory.Index)) {
			fmt.Fprintf(&b, "kamar: this repository also reads the notes of the brain's project %q, which it shares with others. Its index is %s: "+
				"read it when your task may bear on them. What you learn here goes in this repository's own project.\n",
				shelf, link.MemoryDir(env.Brain, env.Home, "projects/"+shelf+"/"+memory.Index))
		}
	}
	return b.String()
}
