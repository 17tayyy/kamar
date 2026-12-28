package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/wong/memory/hook"
	"github.com/17tayyy/wong/memory/link"
	"github.com/17tayyy/wong/memory/repos"

	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/store"
)

// maxCursorContext is the most Cursor takes from a hook: it drops any longer context whole.
const maxCursorContext = 10000

// sharedShelf is a shelf the linked repositories of a project read besides the project's, with their folders on it, for
// the hooks to answer with its notes as they do with a project's.
type sharedShelf struct {
	project, shelf string
	repos          repos.Registry
}

// sharedRepos are the shelves the linked repositories of reg share with others, as the also of the brain's
// remotes.yaml says, by the project of those that read each.
func sharedRepos(ctx context.Context, brain string, reg repos.Registry) []sharedShelf {
	content, err := os.ReadFile(filepath.Join(brain, memory.RemotesFile))
	if err != nil {
		return nil
	}
	projects := memory.Sharing(content)
	var out []sharedShelf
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
				i := slices.IndexFunc(out, func(s sharedShelf) bool { return s.project == project && s.shelf == shelf })
				if i < 0 {
					i, out = len(out), append(out, sharedShelf{project: project, shelf: shelf, repos: repos.Registry{}})
				}
				out[i].repos.Add(shelf, dir)
			}
		}
	}
	return out
}

// heldRemotes keeps the also of each repository of a brain's remotes.yaml while wong writes the file, which keeps only
// their project and folder.
type heldRemotes struct {
	brain  string
	old    []byte
	unlock func()
	// commits says that wong commits the brain after writing, when it is a git repository.
	commits bool
}

// holdRemotes holds the brain, so that no other sync, session or link reads or sends its remotes.yaml without what
// wong drops, and keeps the file as it was, here and in this computer's state, where whoever holds the brain next
// finds it if this run is cut. It waits up to wait for the brain, and goes on without it: the copy in the state is
// enough for another run to put back what this one had. When wong commits, its commit leaves the file out, and restore
// commits it alone if it changed. Call restore once wong wrote, and release at the end.
// It lets go of the brain at once when no repository has an also, as there is nothing to put back.
func holdRemotes(ctx context.Context, brain string, wait time.Duration, commits bool) *heldRemotes {
	h := &heldRemotes{brain: brain}
	if _, err := os.Stat(brain); err != nil {
		return h
	}
	var err error
	if h.unlock, err = lockBrain(ctx, brain, wait); err != nil {
		h.unlock = nil
	}
	saved, err := savedRemotes(brain)
	if err != nil {
		h.release()
		return h
	}
	old, _ := os.ReadFile(filepath.Join(brain, memory.RemotesFile))
	if cut, err := os.ReadFile(saved); err == nil {
		if whole, err := memory.KeepAlso(old, cut); err == nil {
			old = whole
		}
	}
	if !memory.HasAlso(old) {
		h.release()
		return h
	}
	h.old, h.commits = old, commits && ownGit(brain)
	if err = os.MkdirAll(filepath.Dir(saved), 0o700); err == nil {
		err = os.WriteFile(saved, old, 0o600)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "kamar:", err)
	}
	if h.commits {
		// Git refuses for a file it does not follow yet: that commit takes it as wong left it, and restore's mends it.
		_, _ = gitOut(brain, "update-index", "--skip-worktree", "--", memory.RemotesFile)
	}
	return h
}

// held says whether this run holds the brain.
func (h *heldRemotes) held() bool { return h.unlock != nil }

// restore puts back the also wong dropped, once.
func (h *heldRemotes) restore() error {
	if h.old == nil {
		return nil
	}
	if err := putAlsoBack(h.brain, h.old); err != nil {
		return err
	}
	h.old = nil
	var err error
	if h.commits {
		err = commitRemotes(h.brain)
	}
	if h.held() {
		err = errors.Join(err, forgetRemotes(h.brain))
	}
	return err
}

func (h *heldRemotes) release() {
	if h.held() {
		h.unlock()
		h.unlock = nil
	}
}

// savedRemotes is where this computer keeps a brain's remotes.yaml while wong writes it.
func savedRemotes(brain string) (string, error) {
	p, err := statePath(brain)
	return p + ".remotes", err
}

func forgetRemotes(brain string) error {
	saved, err := savedRemotes(brain)
	if err != nil {
		return err
	}
	if err := os.Remove(saved); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// mendRemotes puts back what a run that was cut between wong's writing and its own restore left out of remotes.yaml.
// Only who holds the brain calls it.
func mendRemotes(brain string) error {
	saved, err := savedRemotes(brain)
	if err != nil {
		return err
	}
	old, err := os.ReadFile(saved)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err == nil && memory.HasAlso(old) {
		err = putAlsoBack(brain, old)
	}
	if err != nil {
		return err
	}
	if ownGit(brain) {
		if flag, _ := gitOut(brain, "ls-files", "-v", "--", memory.RemotesFile); strings.HasPrefix(flag, "S") {
			err = commitRemotes(brain)
		}
	}
	return errors.Join(err, forgetRemotes(brain))
}

// ownGit says whether a brain is a git repository of its own, which wong commits at the end of each session.
func ownGit(brain string) bool {
	top, err := gitOut(brain, "rev-parse", "--show-toplevel")
	return err == nil && top == filepath.Clean(brain)
}

// commitRemotes has git see the brain's remotes.yaml again, and commits it when it is not as in the last commit.
func commitRemotes(brain string) error {
	_, _ = gitOut(brain, "update-index", "--no-skip-worktree", "--", memory.RemotesFile)
	if status, err := gitOut(brain, "status", "--porcelain", "--", memory.RemotesFile); err != nil || status == "" {
		return err
	}
	if _, err := gitOut(brain, "add", "--", memory.RemotesFile); err != nil {
		return err
	}
	_, err := gitOut(brain, "commit", "-q", "-m", "the project of each repository", "--", memory.RemotesFile)
	return err
}

func putAlsoBack(brain string, old []byte) error {
	path := filepath.Join(brain, memory.RemotesFile)
	now, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	whole, err := memory.KeepAlso(now, old)
	if err != nil || bytes.Equal(whole, now) {
		return err
	}
	return os.WriteFile(path, whole, 0o644)
}

// fileNotes is hook.FileNotes with the notes of the shelves the file's repository shares with others after those of
// its project.
func fileNotes(ctx context.Context, in hook.Input, env hook.Env) string {
	answers := []string{hook.FileNotes(in, env)}
	for _, s := range sharedRepos(ctx, env.Brain, env.Repos) {
		env.Repos = s.repos
		answers = append(answers, s.mark(hook.FileNotes(in, env), env))
	}
	return joinAnswers(env.Agent, answers)
}

// taskNotes is hook.TaskNotes, whose first shelf is the project's own, with the decisions of the others that one of the
// project's takes the place of marked so.
func taskNotes(in hook.Input, brain, dir, name string, shelves []string) string {
	answer := hook.TaskNotes(in, brain, dir, name, shelves)
	home, _ := os.UserHomeDir()
	for i, shelf := range shelves {
		if i > 0 {
			answer = sharedShelf{project: shelves[0], shelf: shelf}.mark(answer, hook.Env{Brain: brain, Home: home})
		}
	}
	return answer
}

// mark says, in what a hook answers with the shelf's notes, which of its decisions one of the project's own takes the
// place of.
func (s sharedShelf) mark(answer string, env hook.Env) string {
	if answer == "" || answer == "{}" {
		return answer
	}
	var files []store.BrainFile
	for _, shelf := range []string{s.project, s.shelf} {
		notes, _ := filepath.Glob(filepath.Join(env.Brain, "projects", shelf, "*.md"))
		for _, p := range notes {
			if content, err := os.ReadFile(p); err == nil {
				files = append(files, store.BrainFile{Path: "projects/" + shelf + "/" + filepath.Base(p), Content: content})
			}
		}
	}
	for p, by := range memory.Overruled(files, []string{s.project, s.shelf}) {
		at := "(" + link.MemoryDir(env.Brain, env.Home, p) + ")"
		answer = strings.ReplaceAll(answer, at, at+", superseded in this project by "+by)
	}
	return answer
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
	for _, s := range append([]sharedShelf{{repos: env.Repos}}, sharedRepos(ctx, env.Brain, env.Repos)...) {
		env.Repos = s.repos
		if notes := hook.PromptNotes(in, env, pick); notes != "" {
			if s.shelf != "" {
				notes = s.mark(notes, env)
			}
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
	for _, s := range sharedRepos(ctx, env.Brain, env.Repos) {
		if shelf := s.repos.ProjectOf(repos.InMain(dir)); shelf != "" && fileExists(filepath.Join(env.Brain, "projects", shelf, memory.Index)) {
			fmt.Fprintf(&b, "kamar: this repository also reads the notes of the brain's project %q, which it shares with others. Its index is %s: "+
				"read it when your task may bear on them. What you learn here goes in this repository's own project.\n",
				shelf, link.MemoryDir(env.Brain, env.Home, "projects/"+shelf+"/"+memory.Index))
		}
	}
	return b.String()
}
