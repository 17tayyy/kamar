package factory

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/17tayyy/kamar/internal/repo"
)

// subtreesDir is where the subagents of the agent that works in the worktree at dir have their own, those they ask to
// be isolated in. Claude Code would make them in kamar's clone, which every task of the repository shares and none may
// read or write. It is beside the worktree, not in it, so the task's change and its gates know nothing of them.
func subtreesDir(dir string) string { return dir + ".agents" }

// subtreePrefix starts the names of the worktrees in subtreesDir, and what follows it ends those of their branches.
const subtreePrefix = "agent-"

// subtreeBranches starts the names of the local branches of the worktrees in subtreesDir. Git writes the name of a
// branch in the message of the commit that merges it, which is published with the task's, so it names neither kamar nor
// the task, as PublicBranchOf does. Those of the reviews of a task are the same for all its rounds, apart from its own.
func subtreeBranches(dir string) string {
	base := filepath.Base(dir)
	if m := reviewCopyName.FindStringSubmatch(base); m != nil {
		return "part/" + branchToken(m[1]) + "-review/"
	}
	return "part/" + branchToken(base) + "/"
}

// withSubtrees is the settings of a run in the worktree at dir with the hook Claude Code makes the worktree of an
// isolated subagent with: one of kamar's clone in subtreesDir, on a branch of its own from what the agent committed.
func withSubtrees(settings, dir string) (string, error) {
	var s map[string]any
	if err := json.Unmarshal([]byte(settings), &s); err != nil {
		return "", fmt.Errorf("the run's settings: %w", err)
	}
	hooks, _ := s["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
	}
	command := "cat >/dev/null; d=$(mktemp -d " + shellQuote(filepath.Join(subtreesDir(dir), subtreePrefix+"XXXXXX")) + ") && " +
		"git -C " + shellQuote(dir) + " worktree add --quiet -b " + shellQuote(subtreeBranches(dir)) + `"${d##*-}" "$d" HEAD >&2 && printf '%s\n' "$d"`
	hooks["WorktreeCreate"] = []any{map[string]any{"hooks": []any{map[string]any{"type": "command", "command": command}}}}
	s["hooks"] = hooks
	raw, err := json.Marshal(s)
	return string(raw), err
}

// tidySubtrees removes the worktrees of w's subagents that leave nothing behind, with no change and no commit that w
// lacks, as Claude Code does with those it makes itself. The others stay for the agent until the task is done with.
func (f Factory) tidySubtrees(ctx context.Context, source string, w repo.Worktree) {
	at := subtreesDir(w.Dir)
	clone := repo.Clone{Dir: repo.CloneDir(f.Data, source)}
	entries, _ := os.ReadDir(at)
	if head, err := w.Head(ctx); err == nil && len(entries) > 0 {
		repo.Locked(clone.Dir, func() {
			for _, e := range entries {
				sub, branch := repo.Worktree{Dir: filepath.Join(at, e.Name())}, subtreeBranches(w.Dir)+strings.TrimPrefix(e.Name(), subtreePrefix)
				made, herr := sub.Head(ctx)
				if dirty, derr := sub.Dirty(ctx); herr != nil || derr != nil || dirty || !clone.Contains(ctx, head, made) {
					continue
				}
				if clone.RemoveWorktree(ctx, sub) == nil && clone.Contains(ctx, head, "refs/heads/"+branch) {
					_ = clone.DeleteBranch(ctx, branch)
				}
			}
		})
	}
	// It goes only once it is empty.
	_ = os.Remove(at)
}
