package chat

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/agent/chattest"
	"github.com/17tayyy/kamar/internal/repo"
)

func TestAConversationsWorktreeIsCommittedAndPushedWhereItIs(t *testing.T) {
	t.Setenv("GIT_AUTHOR_NAME", "Ada")
	t.Setenv("GIT_AUTHOR_EMAIL", "ada@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Ada")
	t.Setenv("GIT_COMMITTER_EMAIL", "ada@example.com")
	h, _, _ := newHost(t)
	h.Identity = repo.Identity{Name: "Kamar", Email: "kamar@example.com"}
	folder := folderWithOrigin(t)
	origin := gitMust(t, folder, "remote", "get-url", "origin")
	dir, err := Dir(h.Data, "a", Spec{Repo: folder, Worktree: true})
	if err != nil {
		t.Fatal(err)
	}
	do := func(o GitOrder) GitAnswer {
		t.Helper()
		o.Repo = folder
		return h.Git("a", o)
	}

	a := do(GitOrder{Op: GitStatus})
	if a.Code != "" || a.State == nil || a.State.Branch != "kamar/chat-a" || a.State.Base != "main" || len(a.State.Commits) != 0 ||
		len(a.State.Uncommitted.Files) != 0 || a.State.Pushed {
		t.Fatalf("a worktree just made = %+v %+v", a, a.State)
	}
	if a.State.Folder != dir {
		t.Errorf("its folder = %q, not %q, where an editor would open it", a.State.Folder, dir)
	}
	if a = do(GitOrder{Op: GitCommit, Message: "Nothing"}); a.Code != GitNothing || a.Commit != nil {
		t.Errorf("committing nothing = %+v", a)
	}
	if a = do(GitOrder{Op: GitPush, URL: origin}); a.Code != GitNoCommits {
		t.Errorf("pushing a branch with no commits = %+v", a)
	}

	write(t, filepath.Join(dir, "notes.txt"), "one\n")
	a = do(GitOrder{Op: GitStatus})
	if a.State == nil || brief(&a.State.Uncommitted) != "notes.txt added +1-0 no diff" {
		t.Errorf("with a file written, it holds %+v", a.State)
	}
	a = do(GitOrder{Op: GitCommit, Message: "Add the notes"})
	if a.Code != "" || a.Commit == nil || a.Commit.Subject != "Add the notes" || a.Commit.Author != "Kamar" || a.State == nil ||
		len(a.State.Commits) != 1 || a.State.Commits[0].SHA != a.Commit.SHA || len(a.State.Uncommitted.Files) != 0 {
		t.Fatalf("the commit = %+v, after it %+v", a, a.State)
	}
	if got := gitMust(t, dir, "log", "-1", "--format=%s"); got != "Add the notes" {
		t.Errorf("the worktree is at %q", got)
	}

	a = do(GitOrder{Op: GitPush, URL: origin})
	if a.Code != "" || a.State == nil || !a.State.Pushed || !a.State.UpToDate {
		t.Fatalf("the push = %+v %+v", a, a.State)
	}
	if got := gitMust(t, origin, "rev-parse", "kamar/chat-a"); got != a.State.Head {
		t.Errorf("origin has the branch at %s, not at %s", got, a.State.Head)
	}
	write(t, filepath.Join(dir, "notes.txt"), "one\ntwo\n")
	do(GitOrder{Op: GitCommit, Message: "More notes"})
	if a = do(GitOrder{Op: GitStatus}); !a.State.Pushed || a.State.UpToDate || len(a.State.Commits) != 2 {
		t.Errorf("with a commit not pushed = %+v", a.State)
	}
	if a = do(GitOrder{Op: GitPush, URL: filepath.Join(t.TempDir(), "gone")}); a.Code != GitPushFailed || a.Error == "" || a.State == nil {
		t.Errorf("a push that fails = %+v", a)
	}

	if a = h.Git("b", GitOrder{Op: GitCommit, Repo: folder, Message: "x"}); a.Code != GitNoWorktree || a.State != nil {
		t.Errorf("a conversation with no worktree here = %+v", a)
	}
	if a = do(GitOrder{Op: "rebase"}); a.Code != GitUnread {
		t.Errorf("an order kamar does not know = %+v", a)
	}

	// Its answer comes back among the conversation's lines.
	line := GitLine(GitAnswer{Request: "r-1", Op: GitCommit, Code: GitInTurn})
	if r := ReadLine(line); r.Git == nil || r.Git.Request != "r-1" || r.Git.Code != GitInTurn || len(r.Events) != 0 {
		t.Errorf("its line %s reads %+v", line, r)
	}
	var raw map[string]any
	if json.Unmarshal(line, &raw) != nil || raw["type"] != gitLine {
		t.Errorf("its line = %s", line)
	}
}

func TestAWorktreeIsNotCommittedWhileItsAgentIsInATurn(t *testing.T) {
	h, hd, _ := newHost(t)
	folder := folderWithOrigin(t)
	if err := h.Start("a", Spec{Repo: folder, Worktree: true}); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(worktreeDir(h.Data, "a"), "notes.txt"), "one\n")
	if err := h.Write("a", agent.UserLine("SLOW")); err != nil {
		t.Fatal(err)
	}
	chattest.Eventually(t, "the turn", func() bool { return h.InTurn("a") })
	a := h.Git("a", GitOrder{Op: GitCommit, Repo: folder, Message: "Add the notes"})
	if a.Code != GitInTurn || a.Commit != nil || a.State == nil || len(a.State.Uncommitted.Files) != 1 {
		t.Errorf("a commit in a turn = %+v", a)
	}
	if err := h.Write("a", agent.InterruptLine("stop-1")); err != nil {
		t.Fatal(err)
	}
	chattest.Eventually(t, "the turn's end", func() bool { return hd.count("a", `"type":"result"`) == 1 && !h.InTurn("a") })
	if a = h.Git("a", GitOrder{Op: GitCommit, Repo: folder, Message: "Add the notes"}); a.Code != "" || a.Commit == nil {
		t.Errorf("a commit once the turn ended = %+v", a)
	}
}

func TestAWSLFolderIsKnownByItsDistribution(t *testing.T) {
	for path, want := range map[string]string{`\\wsl.localhost\Ubuntu-24.04\`: "Ubuntu-24.04", `\\wsl$\Debian\home` + "\n": "Debian", `C:\Users`: "", "": ""} {
		if got := distroOf(path); got != want {
			t.Errorf("distroOf(%q) = %q, want %q", path, got, want)
		}
	}
}
