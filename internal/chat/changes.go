package chat

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/repo"
)

// Changes are the files something changed, each with its diff but for those that did not fit: a turn of a conversation
// in its worktree, or the whole conversation over its base, which Base names.
type Changes struct {
	Files     []repo.Change `json:"files"`
	Additions int           `json:"additions"`
	Deletions int           `json:"deletions"`
	Base      string        `json:"base,omitempty"`
	// More is how many files changed besides Files, which holds up to filesSaid; Additions and Deletions are of those.
	More int `json:"more,omitempty"`
	// Unread says the worktree could not be read, or not in time, so that what changed is not known.
	Unread bool `json:"unread,omitempty"`
}

func changesOf(files []repo.Change) Changes {
	c := Changes{Files: files}
	if files == nil {
		c.Files = []repo.Change{}
	}
	for _, f := range files {
		c.Additions += f.Additions
		c.Deletions += f.Deletions
	}
	return c
}

// WithoutDiffs are the same changes with only each file's path, status and lines.
func (c Changes) WithoutDiffs() Changes {
	files := make([]repo.Change, len(c.Files))
	for i, f := range c.Files {
		f.Patch = ""
		files[i] = f
	}
	c.Files = files
	return c
}

// TurnChanges are what a turn changed and what the conversation changes over its base once it ended.
type TurnChanges struct {
	Turn *Changes `json:"turn,omitempty"`
	Chat *Changes `json:"chat,omitempty"`
}

// changesLine is the type of the line of kamar's own that says what a turn changed, right before the turn's end.
const changesLine = "kamar_changes"

// filesSaid is how many files are said of what a turn, or the whole conversation, changed.
const filesSaid = 300

// diffBytes is about the most of the diffs of a turn, and of the whole conversation, that is kept.
const diffBytes = 512 << 10

// lookTime is the most each look at a worktree may hold a turn's start or its end.
const lookTime = 20 * time.Second

// turnWatch tells what each turn of a conversation changes in its worktree, from what the worktree holds as the turn
// starts and as it ends. A turn Claude Code starts by itself counts from the end of the one before: what a subagent or a
// command left in the background changed in between is what it answers to. So does one the user starts with a subagent in
// the background, as no other turn would say what that one changed in between.
type turnWatch struct {
	w    repo.Worktree
	base string
	// repo is the folder of the repository the worktree is of, which says its default branch.
	repo string

	mu sync.Mutex
	// from is the worktree as the turn started, and last as the latest turn ended.
	from, last string
}

// starts takes that a turn starts, which counts from the end of the one before when goesOn.
func (t *turnWatch) starts(goesOn bool) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.from = t.last; goesOn && t.from != "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), lookTime)
	defer cancel()
	t.from, _ = t.w.Snapshot(ctx)
}

// ends is the line that says what the turn changed, or that it could not be read.
func (t *turnWatch) ends() []byte {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), lookTime)
	defer cancel()
	from := t.from
	// What fails to be read is empty, and so unread.
	now, _ := t.w.Snapshot(ctx)
	t.from, t.last = "", now
	base, start, _ := t.fork(ctx)
	c := TurnChanges{Turn: t.between(ctx, from, now), Chat: t.between(ctx, start, now)}
	c.Chat.Base = base
	line, err := json.Marshal(struct {
		Type string `json:"type"`
		TurnChanges
	}{changesLine, c})
	if err != nil {
		return nil
	}
	return line
}

func (t *turnWatch) between(ctx context.Context, from, to string) *Changes {
	var files []repo.Change
	more, read := 0, false
	if from != "" && to != "" {
		var err error
		files, more, err = t.w.ChangesUpTo(ctx, from, to, filesSaid, diffBytes)
		read = err == nil
	}
	c := changesOf(files)
	c.More, c.Unread = more, !read
	return &c
}

// fork is the branch the conversation's worktree starts from and the latest commit it has in common with it, here or in
// origin.
func (t *turnWatch) fork(ctx context.Context) (base, start string, err error) {
	return forkOf(ctx, t.w.Dir, t.repo, t.base)
}

// forkOf is the branch the worktree at dir starts from, base or else the default branch of the repository at from, and
// the latest commit it has in common with it, here or in origin.
func forkOf(ctx context.Context, dir, from, base string) (string, string, error) {
	if base == "" {
		base = repo.DefaultBranchOf(ctx, from)
	}
	args := []string{"merge-base", "HEAD"}
	for _, ref := range []string{"refs/remotes/origin/" + base, "refs/heads/" + base} {
		if (repo.Clone{Dir: dir}).Has(ctx, ref) {
			args = append(args, ref)
		}
	}
	if len(args) == 2 {
		return "", "", ErrNoBranch
	}
	start, err := gitOut(ctx, dir, args...)
	return base, start, err
}
