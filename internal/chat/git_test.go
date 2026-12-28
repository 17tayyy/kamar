package chat

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/agent/chattest"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/repo/repotest"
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
	// As kamar runs it: the commits made from a conversation are kamar's, as a task's are, whatever git says here.
	h.Identity = repo.Identity{Name: "Kamar", Email: "kamar@example.com"}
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
	if a = h.Git("a", GitOrder{Op: GitCommit, Repo: folder, Message: "Add the notes"}); a.Code != "" || a.Commit == nil || a.Commit.Author != "Kamar" {
		t.Errorf("a commit once the turn ended = %+v %+v", a, a.Commit)
	}
}

func TestAWSLFolderIsKnownByItsDistribution(t *testing.T) {
	for path, want := range map[string]string{`\\wsl.localhost\Ubuntu-24.04\`: "Ubuntu-24.04", `\\wsl$\Debian\home` + "\n": "Debian", `C:\Users`: "", "": ""} {
		if got := distroOf(path); got != want {
			t.Errorf("distroOf(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestOnlyTheConversationsOwnBranchIsPushed(t *testing.T) {
	for _, v := range []string{"GIT_AUTHOR", "GIT_COMMITTER"} {
		t.Setenv(v+"_NAME", "Ada")
		t.Setenv(v+"_EMAIL", "ada@example.com")
	}
	// main's first commit, rewritten on main and then on no branch, is the same one whatever second each is made in.
	t.Setenv("GIT_COMMITTER_DATE", "2026-01-02T03:04:05Z")
	h, _, _ := newHost(t)
	folder := folderWithOrigin(t)
	origin := gitMust(t, folder, "remote", "get-url", "origin")
	gitMust(t, folder, "remote", "set-url", "origin", "https://github.com/acme/shop.git")
	dir, err := Dir(h.Data, "a", Spec{Repo: folder, Worktree: true})
	if err != nil {
		t.Fatal(err)
	}
	do := func(o GitOrder) GitAnswer {
		t.Helper()
		o.Repo = folder
		return h.Git("a", o)
	}
	if a := do(GitOrder{Op: GitStatus}); a.State == nil || a.State.Upstream != "acme/shop" {
		t.Fatalf("where its repository goes on GitHub = %+v", a.State)
	}
	os.WriteFile(filepath.Join(dir, "plan.txt"), []byte("one\n"), 0o644)
	if a := do(GitOrder{Op: GitCommit, Message: "Add the plan"}); a.Code != "" {
		t.Fatalf("the commit = %+v", a)
	}
	branches := func() string { return gitMust(t, origin, "branch", "--format=%(refname:short)") }
	tip := gitMust(t, origin, "rev-parse", "main")
	// Detached from the conversation's branch, not from main just rewritten: main is one commit, and rewriting it again in
	// another second would leave nothing in common with it.
	for _, away := range [][]string{{"checkout", "-q", "-b", "release"}, {"checkout", "-q", "--ignore-other-worktrees", "main"}, {"checkout", "-q", "--detach", "kamar/chat-a"}} {
		gitMust(t, dir, away...)
		gitMust(t, dir, "commit", "-q", "--allow-empty", "--amend", "-m", "Rewritten")
		want := GitOtherBranch
		if away[2] == "--detach" {
			want = GitDetached
		}
		if a := do(GitOrder{Op: GitPush, URL: origin}); a.Code != want || !strings.Contains(a.Error, "kamar/chat-a") {
			t.Errorf("a push after git %v = %s %q", away, a.Code, a.Error)
		}
		if got := branches(); got != "main\nnext" || gitMust(t, origin, "rev-parse", "main") != tip {
			t.Fatalf("after git %v the origin has %q, main at %s", away, got, gitMust(t, origin, "rev-parse", "main"))
		}
	}
	gitMust(t, dir, "checkout", "-q", "kamar/chat-a")
	if a := do(GitOrder{Op: GitPush, URL: origin}); a.Code != "" || !strings.Contains(branches(), "kamar/chat-a") {
		t.Errorf("the push of its own branch = %+v, the origin has %q", a, branches())
	}
}

func TestAPushFromAHistoryOfItsOwnSaysItIsNotTheConversationsBranch(t *testing.T) {
	h, _, _ := newHost(t)
	folder := folderWithOrigin(t)
	dir, err := Dir(h.Data, "a", Spec{Repo: folder, Worktree: true})
	if err != nil {
		t.Fatal(err)
	}
	push := func(want string) {
		t.Helper()
		if a := h.Git("a", GitOrder{Op: GitPush, Repo: folder, URL: gitMust(t, folder, "remote", "get-url", "origin")}); a.Code != want {
			t.Errorf("the push = %s %q, want %s", a.Code, a.Error, want)
		}
	}
	gitMust(t, dir, "checkout", "-q", "--orphan", "apart")
	gitMust(t, dir, "commit", "-q", "--allow-empty", "-m", "Nothing in common")
	push(GitOtherBranch)
	gitMust(t, dir, "checkout", "-q", "--detach")
	push(GitDetached)
	gitMust(t, dir, "checkout", "-q", "-B", "kamar/chat-a")
	push(GitUnread)
}

func TestAfterAMergeOnlyWhatCameSinceGoesUpOverTheBase(t *testing.T) {
	for _, v := range []string{"GIT_AUTHOR", "GIT_COMMITTER"} {
		t.Setenv(v+"_NAME", "Ada")
		t.Setenv(v+"_EMAIL", "ada@example.com")
	}
	h, _, _ := newHost(t)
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
	commit := func(file, text, message string) {
		t.Helper()
		os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644)
		if a := do(GitOrder{Op: GitCommit, Message: message}); a.Code != "" {
			t.Fatalf("the commit %q = %+v", message, a)
		}
	}
	commit("plan.txt", "one\n", "Add the plan")
	if a := do(GitOrder{Op: GitPush, URL: origin}); a.Code != "" {
		t.Fatalf("the push = %+v", a)
	}
	merged := gitMust(t, dir, "rev-parse", "HEAD")
	// The origin squashes it into main, and then main changes the plan.
	squashed := gitMust(t, origin, "commit-tree", merged+"^{tree}", "-p", "main", "-m", "Add the plan (#7)")
	gitMust(t, origin, "update-ref", "refs/heads/main", squashed)
	other := filepath.Join(t.TempDir(), "other")
	gitMust(t, origin, "clone", "-q", "--branch", "main", origin, other)
	os.WriteFile(filepath.Join(other, "plan.txt"), []byte("two\n"), 0o644)
	gitMust(t, other, "commit", "-q", "-am", "Change the plan on main")
	gitMust(t, other, "push", "-q", "origin", "main:refs/heads/side")
	gitMust(t, origin, "update-ref", "refs/heads/main", "refs/heads/side")

	// What came since clashes with it: the branch stays as it was, and nothing goes up.
	commit("plan.txt", "three\n", "Change the plan again")
	head := gitMust(t, dir, "rev-parse", "HEAD")
	a := do(GitOrder{Op: GitPush, URL: origin, Anew: true, Merged: merged})
	if a.Code != GitRebaseFailed || !strings.Contains(a.Error, "do not apply on main") {
		t.Errorf("a push whose commits clash with main = %s %q", a.Code, a.Error)
	}
	rebasing := gitMust(t, dir, "rev-parse", "--git-path", "rebase-merge")
	if !filepath.IsAbs(rebasing) {
		rebasing = filepath.Join(dir, rebasing)
	}
	if _, err := os.Stat(rebasing); err == nil || gitMust(t, dir, "rev-parse", "HEAD") != head || gitMust(t, dir, "status", "--porcelain") != "" {
		t.Errorf("after it the worktree is at %s, not %s, or rebasing, or changed", gitMust(t, dir, "rev-parse", "HEAD"), head)
	}
	if got := gitMust(t, origin, "rev-parse", "kamar/chat-a"); got != merged {
		t.Errorf("the origin has the branch at %s, not at what was merged", got)
	}

	// kamar stopped halfway through a rebase of its own: the worktree shows on the conversation's branch again, as it was.
	gitMust(t, dir, "update-ref", "refs/kamar/replaying/kamar/chat-a", head)
	if out, err := exec.Command("git", "-C", dir, "rebase", "--exec", "false", merged).CombinedOutput(); err == nil {
		t.Fatalf("the rebase left halfway: %s", out)
	}
	if a := do(GitOrder{Op: GitStatus}); a.State == nil || a.State.Branch != "kamar/chat-a" || a.State.Head != head {
		t.Errorf("the worktree after a rebase left halfway = %+v %+v", a, a.State)
	}

	// What came since does not clash: only it goes up, over main as it is now.
	gitMust(t, dir, "reset", "-q", "--hard", merged)
	commit("notes.txt", "notes\n", "Add notes")
	a = do(GitOrder{Op: GitPush, URL: origin, Anew: true, Merged: merged})
	if a.Code != "" || a.State == nil || len(a.State.Commits) != 1 || a.State.Commits[0].Subject != "Add notes" {
		t.Fatalf("the push after the merge = %+v %+v", a, a.State)
	}
	if got := gitMust(t, origin, "log", "--format=%s", "main..kamar/chat-a"); got != "Add notes" {
		t.Errorf("over main the origin's branch has %q", got)
	}
	if a := do(GitOrder{Op: GitPush, URL: origin, Anew: true, Merged: gitMust(t, dir, "rev-parse", "HEAD")}); a.Code != GitNoCommits {
		t.Errorf("a push with nothing after what was merged = %+v", a)
	}
}

func TestAConversationsPushesAreOutOfReachOfItsWorktreesHooksAndConfiguration(t *testing.T) {
	for _, v := range []string{"GIT_AUTHOR", "GIT_COMMITTER"} {
		t.Setenv(v+"_NAME", "Ada")
		t.Setenv(v+"_EMAIL", "ada@example.com")
	}
	const token = "s3cret-of-the-push"
	h, _, _ := newHost(t)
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
	commit := func(file string) {
		t.Helper()
		os.WriteFile(filepath.Join(dir, file), []byte(file+"\n"), 0o644)
		if a := do(GitOrder{Op: GitCommit, Message: "Add " + file}); a.Code != "" {
			t.Fatalf("the commit = %+v", a)
		}
	}
	commit("plan.txt")
	trap := repotest.Set(t, dir, origin)
	a := do(GitOrder{Op: GitPush, URL: origin, Token: token})
	merged := gitMust(t, dir, "rev-parse", "HEAD")
	if got := gitMust(t, origin, "for-each-ref", "--format=%(objectname)", "refs/heads/kamar"); a.Code != "" || got != merged {
		t.Errorf("the push = %+v, and the origin has the branch at %q, not at %s", a, got, merged)
	}
	trap.Check(t, token, a.Error, folder, dir)

	// The origin squashes it into main, and the branch goes over main with what came since.
	squashed := gitMust(t, origin, "commit-tree", merged+"^{tree}", "-p", "main", "-m", "Add the plan (#7)")
	gitMust(t, origin, "update-ref", "refs/heads/main", squashed)
	commit("notes.txt")
	a = do(GitOrder{Op: GitPush, URL: origin, Token: token, Anew: true, Merged: merged})
	if got := gitMust(t, origin, "for-each-ref", "--format=%(subject)", "refs/heads/kamar"); a.Code != "" || got != "Add notes.txt" {
		t.Errorf("the push after the merge = %+v, and the origin's branch is at %q", a, got)
	} else if got := gitMust(t, origin, "log", "--format=%s", "main..kamar/chat-a"); got != "Add notes.txt" {
		t.Errorf("over main the origin's branch has %q", got)
	}
	if got := gitMust(t, origin, "tag", "--list"); got != "" {
		t.Errorf("the pushes took a tag too: %s", got)
	}
	trap.Check(t, token, a.Error, folder, dir)
}
