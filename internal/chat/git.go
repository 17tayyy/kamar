package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
)

// What a GitOrder asks for.
const (
	GitStatus = "status"
	GitCommit = "commit"
	GitPush   = "push"
)

// Why Host.Git did not do what it was asked, as the Code of its answer says it; it says too GitCommitFailed and
// GitPushFailed, as the events do.
const (
	// GitNoWorktree says the conversation has no worktree on this computer, or no longer.
	GitNoWorktree = "no_worktree"
	// GitInTurn says the agent is in a turn, and a commit would race with what it does.
	GitInTurn = "in_turn"
	// GitNothing says the worktree has nothing to commit.
	GitNothing = "nothing_to_commit"
	// GitNoCommits says the branch has no commits over its base to push.
	GitNoCommits = "no_commits"
	// GitDetached says the worktree is on no branch to push.
	GitDetached = "no_branch"
	// GitOtherBranch says the worktree is on a branch that is not the conversation's, which kamar does not push.
	GitOtherBranch = "other_branch"
	// GitRebaseFailed says the commits after a merged pull request do not apply on its base as it is now.
	GitRebaseFailed = "rebase_failed"
	// GitUnread says the worktree could not be read.
	GitUnread = "unread"
)

// GitOrder is what kamar asks of the worktree of a conversation, where it is: Op, one of GitStatus, GitCommit and
// GitPush, on the worktree of the conversation on the repository at Repo, compared with its branch Base, the default one
// when empty. A commit takes everything in it, with Message; a push sends its branch to URL with Token, which the server
// lends as it hands the order over and never keeps. Request names the order in its answer.
type GitOrder struct {
	Request string `json:"request,omitempty"`
	Op      string `json:"op"`
	Repo    string `json:"repo,omitempty"`
	Base    string `json:"base,omitempty"`
	Message string `json:"message,omitempty"`
	URL     string `json:"url,omitempty"`
	Token   string `json:"token,omitempty"`
	// Anew says the pull request of the branch ended, merged or closed, so a push takes the branch up again: over what
	// URL has of it now, or as a new branch there when its repository deleted it.
	Anew bool `json:"anew,omitempty"`
	// Merged is the head of the branch's pull request that was merged: before the push, the commits after it go onto
	// the tip of Base at URL, which has what was merged, squashed or not, so that the next one has only what came since.
	Merged string `json:"merged,omitempty"`
}

// GitState is where the worktree of a conversation stands: the Branch it is on, empty when on none, and the commit at
// Head; the Base it is compared with and the Commits it has over it, oldest first; what is changed in it and not
// committed, without diffs; and whether its branch was pushed, by kamar or to the origin of the folder it is of, and
// that push is its Head (UpToDate).
type GitState struct {
	Branch      string      `json:"branch"`
	Head        string      `json:"head,omitempty"`
	Base        string      `json:"base"`
	Commits     []repo.Made `json:"commits"`
	Uncommitted Changes     `json:"uncommitted"`
	Pushed      bool        `json:"pushed"`
	UpToDate    bool        `json:"up_to_date"`
	// Folder is where the worktree is on its computer, for an editor there to open its files.
	Folder string `json:"folder,omitempty"`
	// WSL is the WSL distribution the computer runs kamar in, through which an editor on Windows opens Folder.
	WSL string `json:"wsl,omitempty"`
	// Upstream is the repository on GitHub, as owner/name, that the conversation's repository is of, as its computer
	// sees it; empty when it is on none.
	Upstream string `json:"upstream,omitempty"`
}

// GitAnswer is what came of a GitOrder, by its Request and Op: the worktree as it stands after it and the commit it made,
// or, when it did not do it, why in Code and Error.
type GitAnswer struct {
	Request string     `json:"request,omitempty"`
	Op      string     `json:"op,omitempty"`
	State   *GitState  `json:"state,omitempty"`
	Commit  *repo.Made `json:"commit,omitempty"`
	Code    string     `json:"code,omitempty"`
	Error   string     `json:"error,omitempty"`
}

// gitLine is the type of the line of kamar's own that carries a GitAnswer from the computer of the worktree.
const gitLine = "kamar_git"

// GitLine is the line of kamar's own that carries a, for the server to read among the conversation's.
func GitLine(a GitAnswer) []byte {
	line, _ := json.Marshal(struct {
		Type string    `json:"type"`
		Git  GitAnswer `json:"git"`
	}{gitLine, a})
	return line
}

// GitTime is the most an order of op may take where the worktree is: a push reaches the network, and tries again while
// it fails.
func GitTime(op string) time.Duration {
	if op == GitPush {
		return 5 * time.Minute
	}
	return time.Minute
}

// errGone is how Git says the conversation has no worktree here.
var errGone = errors.New("this conversation's worktree is not here any more")

// Git does what o asks of the worktree of the conversation id here, and says how the worktree stands after it. What reads
// or changes its folder goes one at a time with whatever else does, such as Start and Tidy; a push holds it only to read
// the branch and, after its pull request merged, to move it over its base, so that it does not hold them up while it
// reaches the network. It commits nothing while the conversation's
// agent is in a turn here, and pushes only a branch with commits over its base.
func (h *Host) Git(id string, o GitOrder) GitAnswer {
	ctx, cancel := context.WithTimeout(context.Background(), GitTime(o.Op))
	defer cancel()
	a := GitAnswer{Request: o.Request, Op: o.Op}
	dir := worktreeDir(h.Data, id)
	read := func() (GitState, error) {
		defer h.holdFolder(id)()
		if !isWorktree(dir) {
			return GitState{}, errGone
		}
		// A rebase of kamar's left halfway would show the branch as none.
		if err := (repo.Worktree{Dir: dir, Branch: Branch(id)}).EndReplay(); err != nil {
			return GitState{}, err
		}
		return readGit(ctx, sourceDir(h.Data, o.Repo), dir, o.Base)
	}
	switch o.Op {
	case GitStatus:
	case GitCommit:
		made, err := h.commit(ctx, id, dir, o.Message)
		switch {
		case errors.Is(err, errGone):
			a.Code = GitNoWorktree
		case errors.Is(err, errInTurn):
			a.Code = GitInTurn
		case errors.Is(err, errNothing):
			a.Code = GitNothing
		case err != nil:
			a.Code = GitCommitFailed
		default:
			a.Commit = &made
		}
		if err != nil {
			a.Error = err.Error()
		}
	case GitPush:
		st, err := read()
		switch {
		case errors.Is(err, errGone):
			a.Code, a.Error = GitNoWorktree, err.Error()
		// Another branch may share no history with the base, which reads as an error: that it is another says more.
		case err != nil && (st.Head == "" || st.Branch == Branch(id)):
			a.Code, a.Error = GitUnread, err.Error()
		case st.Branch == "":
			a.Code, a.Error = GitDetached, fmt.Sprintf("the worktree is on no branch: switch back to %s to push it", Branch(id))
		case st.Branch != Branch(id):
			a.Code, a.Error = GitOtherBranch, fmt.Sprintf("the worktree is on %s, not on the conversation's branch %s: kamar pushes only that one, so switch back to it",
				st.Branch, Branch(id))
		case len(st.Commits) == 0:
			a.Code, a.Error = GitNoCommits, fmt.Sprintf("%s has no commits over %s: commit first", st.Branch, st.Base)
		case o.Merged != "" && st.Head == o.Merged:
			a.Code, a.Error = GitNoCommits, fmt.Sprintf("%s has no commits after the pull request merged at %.7s: commit first", st.Branch, o.Merged)
		case o.Merged != "" && h.InTurn(id):
			a.Code, a.Error = GitInTurn, errReplayInTurn.Error()
		default:
			wt := repo.Worktree{Dir: dir, Branch: Branch(id)}
			if o.Merged != "" {
				err := wt.FetchBase(ctx, o.URL, o.Token, st.Base)
				if err == nil {
					err = h.replay(ctx, id, wt, st.Base, o.Merged)
				}
				switch {
				case errors.Is(err, errReplayInTurn):
					a.Code, a.Error = GitInTurn, err.Error()
				case err != nil:
					a.Code, a.Error = GitRebaseFailed, err.Error()
				}
				if err != nil {
					break
				}
			}
			if o.Anew {
				_ = wt.ForgetPushed(ctx)
			}
			if err := wt.Push(ctx, o.URL, o.Token); err != nil {
				a.Code, a.Error = GitPushFailed, err.Error()
			}
		}
	default:
		a.Code, a.Error = GitUnread, fmt.Sprintf("kamar does no %q with a worktree", o.Op)
		return a
	}
	st, err := read()
	switch {
	case a.Code == GitNoWorktree:
	case errors.Is(err, errGone):
		a.Code, a.Error = GitNoWorktree, err.Error()
	case err != nil && a.Code == "":
		a.Code, a.Error = GitUnread, err.Error()
	case err == nil:
		st.Folder, st.WSL = dir, wslDistro()
		if up, err := github.Upstream(ctx, o.Repo); o.Repo != "" && err == nil {
			st.Upstream = up.String()
		}
		a.State = &st
	}
	return a
}

// errReplayInTurn is how replay says the conversation's agent is in a turn.
var errReplayInTurn = errors.New("Claude is in a turn, and bringing the branch over its base would race with it")

// replay moves the commits of the conversation id's branch after the head that merged onto base, holding its folder and
// its turns meanwhile: no commit, Start or Tidy comes in the middle, and what the user says waits for it to end.
func (h *Host) replay(ctx context.Context, id string, wt repo.Worktree, base, merged string) error {
	defer h.holdFolder(id)()
	release, busy := h.holdTurns(id)
	defer release()
	if busy {
		return errReplayInTurn
	}
	return wt.Replay(ctx, base, merged, h.Identity)
}

// errInTurn is how commit says the conversation's agent is in a turn.
var errInTurn = errors.New("the agent is in a turn: commit once it ends")

// commit commits everything in the worktree at dir of the conversation id with message, unless its agent is in a turn.
func (h *Host) commit(ctx context.Context, id, dir, message string) (repo.Made, error) {
	defer h.holdFolder(id)()
	switch {
	case !isWorktree(dir):
		return repo.Made{}, errGone
	case h.InTurn(id):
		return repo.Made{}, errInTurn
	}
	return commitAll(ctx, dir, message, h.Identity)
}

// readGit is where the worktree at dir, of the repository at from, stands over its branch base, the default one when
// empty.
func readGit(ctx context.Context, from, dir, base string) (GitState, error) {
	if base == "" {
		base = repo.DefaultBranchOf(ctx, from)
	}
	st := GitState{Base: base, Commits: []repo.Made{}, Uncommitted: changesOf(nil)}
	var err error
	if st.Branch, err = gitOut(ctx, dir, "branch", "--show-current"); err != nil {
		return st, err
	}
	if st.Head, err = gitOut(ctx, dir, "rev-parse", "HEAD"); err != nil {
		return st, err
	}
	w := repo.Worktree{Dir: dir, Branch: st.Branch}
	_, start, err := forkOf(ctx, dir, from, base)
	switch {
	case err == nil:
		w.Base = start
		made, err := w.Log(ctx)
		if err != nil {
			return st, err
		}
		if made != nil {
			st.Commits = made
		}
	case !errors.Is(err, ErrNoBranch):
		return st, err
	}
	snap, err := w.Snapshot(ctx)
	if err != nil {
		return st, err
	}
	files, more, err := w.ChangesUpTo(ctx, "HEAD", snap, filesSaid, 0)
	if err != nil {
		return st, err
	}
	st.Uncommitted = changesOf(files)
	st.Uncommitted.More = more
	if st.Branch != "" {
		for _, sha := range []string{w.LastPushed(ctx), revOf(ctx, dir, "refs/remotes/origin/"+st.Branch)} {
			if sha != "" {
				st.Pushed, st.UpToDate = true, st.UpToDate || sha == st.Head
			}
		}
	}
	return st, nil
}

// revOf is the commit ref points to in the repository at dir, or "" when it has no such ref.
func revOf(ctx context.Context, dir, ref string) string {
	sha, err := gitOut(ctx, dir, "rev-parse", "--verify", "--quiet", ref)
	if err != nil {
		return ""
	}
	return sha
}

// errNothing is how commitAll says the worktree holds nothing to commit.
var errNothing = errors.New("there is nothing to commit")

// commitAll commits everything in the worktree at dir with message, as this computer's git says who commits, and
// returns the commit.
func commitAll(ctx context.Context, dir, message string, id repo.Identity) (repo.Made, error) {
	w := repo.Worktree{Dir: dir}
	dirty, err := w.Dirty(ctx)
	if err != nil {
		return repo.Made{}, err
	}
	if !dirty {
		return repo.Made{}, errNothing
	}
	if strings.TrimSpace(message) == "" {
		return repo.Made{}, errors.New("a commit needs a message")
	}
	if err := w.CommitAll(ctx, id, message); err != nil {
		return repo.Made{}, err
	}
	out, err := gitOut(ctx, dir, "log", "-1", "--format=%H%x1f%s%x1f%an%x1f%aI")
	if err != nil {
		return repo.Made{}, err
	}
	f := strings.Split(out, "\x1f")
	if len(f) != 4 {
		return repo.Made{}, fmt.Errorf("git log: %q is no commit", out)
	}
	at, _ := time.Parse(time.RFC3339, f[3])
	return repo.Made{SHA: f[0], Subject: f[1], Author: f[2], Date: at}, nil
}

// wslDistro is the WSL distribution kamar runs in, or nothing outside WSL. A service may run without WSL_DISTRO_NAME,
// which wslpath then says.
var wslDistro = sync.OnceValue(func() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	if d := os.Getenv("WSL_DISTRO_NAME"); d != "" {
		return d
	}
	out, err := exec.Command("wslpath", "-w", "/").Output()
	if err != nil {
		return ""
	}
	return distroOf(string(out))
})

// distroOf is the distribution of the Windows path of a WSL folder, such as \\wsl.localhost\Ubuntu\.
func distroOf(path string) string {
	path = strings.TrimSpace(path)
	for _, root := range []string{`\\wsl.localhost\`, `\\wsl$\`} {
		if rest, ok := strings.CutPrefix(path, root); ok {
			d, _, _ := strings.Cut(rest, `\`)
			return d
		}
	}
	return ""
}
