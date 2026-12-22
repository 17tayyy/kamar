package chat

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/agent/chattest"
	"github.com/17tayyy/kamar/internal/repo"
)

func gitMust(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := gitIn(dir, append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
	if err != nil {
		t.Fatalf("git %v in %s: %v: %s", args, dir, err, out)
	}
	return strings.TrimSpace(out)
}

// folderWithOrigin is a checkout of the user's, whose origin is a commit ahead of what the checkout knows of main.
func folderWithOrigin(t *testing.T) string {
	origin, folder := t.TempDir(), filepath.Join(t.TempDir(), "api")
	gitMust(t, origin, "init", "-q", "-b", "main")
	gitMust(t, origin, "commit", "-q", "--allow-empty", "-m", "first")
	gitMust(t, origin, "branch", "next")
	gitMust(t, origin, "clone", "-q", origin, folder)
	gitMust(t, origin, "commit", "-q", "--allow-empty", "-m", "second")
	return folder
}

func TestAConversationInAFolderTakesAWorktreeOfItsOwnWhenAsked(t *testing.T) {
	folder, data := folderWithOrigin(t), t.TempDir()
	if dir, err := Dir(data, "plain", Spec{Repo: folder}); err != nil || dir != folder {
		t.Fatalf("with no worktree asked for it runs in %s, %v", dir, err)
	}
	dir, err := Dir(data, "a", Spec{Repo: folder, Worktree: true})
	if err != nil || dir != filepath.Join(data, "chats", "a") {
		t.Fatalf("its worktree = %s, %v", dir, err)
	}
	if on, at := gitMust(t, dir, "branch", "--show-current"), gitMust(t, dir, "log", "-1", "--format=%s"); on != "kamar/chat-a" || at != "second" {
		t.Errorf("its worktree is on %s at %q, not on its branch from origin's tip", on, at)
	}
	if on := gitMust(t, folder, "branch", "--show-current"); on != "main" {
		t.Errorf("the folder itself moved to %s", on)
	}
	if again, err := Dir(data, "a", Spec{Repo: folder, Worktree: true}); err != nil || again != dir {
		t.Errorf("going on it runs in %s, %v", again, err)
	}
	b, err := Dir(data, "b", Spec{Repo: folder, Worktree: true, Base: "next"})
	if err != nil || gitMust(t, b, "log", "-1", "--format=%s") != "first" {
		t.Errorf("from the branch next: %v", err)
	}
	if _, err := Dir(data, "c", Spec{Repo: folder, Worktree: true, Base: "nope"}); !errors.Is(err, ErrNoBranch) {
		t.Errorf("from no branch: %v", err)
	}
	// What the user committed and has not pushed comes too, with no origin within reach.
	gitMust(t, folder, "fetch", "-q", "origin")
	gitMust(t, folder, "merge", "-q", "--ff-only", "origin/main")
	gitMust(t, folder, "commit", "-q", "--allow-empty", "-m", "mine")
	gitMust(t, folder, "remote", "set-url", "origin", filepath.Join(data, "gone"))
	d, err := Dir(data, "d", Spec{Repo: folder, Worktree: true})
	if err != nil || gitMust(t, d, "log", "-1", "--format=%s") != "mine" {
		t.Errorf("with a commit not pushed: %v", err)
	}
}

func TestTheWorktreeOfAnArchivedConversationGoesOnlyWhenItHoldsNothing(t *testing.T) {
	h, hd, dir := newHost(t)
	folder := folderWithOrigin(t)
	last := func(id string) *Left {
		hd.mu.Lock()
		defer hd.mu.Unlock()
		for i := len(hd.lines[id]) - 1; i >= 0; i-- {
			if r := ReadLine([]byte(hd.lines[id][i])); r.Worktree != nil {
				return r.Worktree
			}
		}
		return nil
	}
	// Each commit says whose it is: two alike made in the same second would be one, and another branch would have it.
	mine := func(d string) { gitMust(t, d, "commit", "-q", "--allow-empty", "-m", "mine "+filepath.Base(d)) }
	for _, tc := range []struct {
		id   string
		work func(dir string)
		want Left
	}{
		{"clean", func(string) {}, Left{}},
		{"files", func(d string) {
			os.WriteFile(filepath.Join(d, "a.txt"), []byte("a"), 0o644)
			os.WriteFile(filepath.Join(d, "b.txt"), []byte("b"), 0o644)
		}, Left{Branch: Branch("files"), Files: 2}},
		{"commits", func(d string) { mine(d) }, Left{Branch: Branch("commits"), Commits: 1}},
		{"elsewhere", func(d string) {
			gitMust(t, d, "switch", "-q", "-c", "fix/login")
			mine(d)
		}, Left{Branch: "fix/login", Commits: 1}},
		{"detached", func(d string) {
			gitMust(t, d, "switch", "-q", "--detach")
			mine(d)
			mine(d)
		}, Left{Commits: 2}},
		{"renamed", func(d string) {
			gitMust(t, d, "branch", "-m", "fix/logout")
			mine(d)
		}, Left{Branch: "fix/logout", Commits: 1}},
		{"pushed", func(d string) {
			gitMust(t, d, "switch", "-q", "-c", "fix/pushed")
			mine(d)
			gitMust(t, d, "push", "-q", "origin", "fix/pushed")
		}, Left{}},
		{"looking", func(d string) { gitMust(t, d, "switch", "-q", "--detach", "origin/next") }, Left{}},
	} {
		spec := Spec{Repo: folder, Worktree: true}
		if err := h.Start(tc.id, spec); err != nil {
			t.Fatal(err)
		}
		_ = h.Write(tc.id, agent.UserLine("SLOW"))
		chattest.Eventually(t, "its turn", func() bool { return hd.count(tc.id, "Working") == 1 })
		at := worktreeDir(h.Data, tc.id)
		tc.work(at)
		h.Tidy(tc.id, folder)
		if !isWorktree(at) || last(tc.id) != nil {
			t.Fatalf("%s: its worktree went in the middle of a turn", tc.id)
		}
		_ = h.Write(tc.id, agent.UserLine("go on"))
		chattest.Eventually(t, "its turn's end", func() bool { return hd.count(tc.id, `"type":"result"`) == 1 })
		h.Tidy(tc.id, folder)
		got := last(tc.id)
		if got == nil || got.Files != tc.want.Files || got.Commits != tc.want.Commits || got.Error != "" {
			t.Fatalf("%s: its worktree is said to hold %+v, want %+v", tc.id, got, tc.want)
		}
		stays := tc.want.Any()
		branch := gitMust(t, folder, "branch", "--list", Branch(tc.id))
		if stays && got.Branch != tc.want.Branch {
			t.Errorf("%s: its worktree is said to be on %q, want %q", tc.id, got.Branch, tc.want.Branch)
		}
		if isWorktree(at) != stays || (branch != "") != (stays && tc.id != "renamed") || h.InTurn(tc.id) || (len(h.Running()) > 0) != stays {
			t.Errorf("%s: worktree there %v, branch %q, running %v", tc.id, isWorktree(at), branch, h.Running())
		}
		h.Close(tc.id)
		if stays {
			// Nothing of it goes when the conversation is closed either, unless a branch of the repository keeps it.
			if err := Remove(h.Data, tc.id, folder); err != nil {
				t.Errorf("%s: closing it: %v", tc.id, err)
			}
			if tc.want.Files == 0 && !strings.Contains(gitMust(t, folder, "log", "--branches", "--format=%s"), "mine "+tc.id) && !isWorktree(at) {
				t.Errorf("%s: closing it lost what it committed", tc.id)
			}
			if tc.id == "detached" && !isWorktree(at) {
				t.Error("closing it took away the only worktree with commits on no branch")
			}
			continue
		}
		if err := h.Start(tc.id, spec); err != nil || !isWorktree(at) {
			t.Errorf("going on after it went: %v", err)
		}
		h.Close(tc.id)
	}
	if !strings.Contains(chattest.Read(t, dir, "stdin"), "go on") {
		t.Error("claude read nothing")
	}
	// One that works in the folder itself has no worktree to take away.
	if err := h.Start("plain", Spec{Repo: folder}); err != nil {
		t.Fatal(err)
	}
	h.Tidy("plain", folder)
	if hd.count("plain", tidiedLine) != 1 {
		t.Error("with no worktree to look at, it does not say it is over")
	}
	if last("plain") != nil || len(h.Running()) != 1 {
		t.Errorf("with no worktree: %+v, running %v", last("plain"), h.Running())
	}
}

func TestAConversationsWorktreeStartsFromABaseRewrittenInOrigin(t *testing.T) {
	folder, data := folderWithOrigin(t), t.TempDir()
	origin := gitMust(t, folder, "remote", "get-url", "origin")
	gitMust(t, folder, "pull", "-q", "--ff-only")
	gitMust(t, origin, "commit", "-q", "--amend", "--allow-empty", "-m", "rewritten")
	start := func(id string) string {
		t.Helper()
		dir, err := Dir(data, id, Spec{Repo: folder, Worktree: true})
		if err != nil {
			t.Fatal(err)
		}
		return gitMust(t, dir, "log", "-1", "--format=%s")
	}
	if got := start("a"); got != "rewritten" {
		t.Errorf("with main rewritten in origin, its worktree starts at %q", got)
	}
	if got := start("b"); got != "rewritten" {
		t.Errorf("once the folder knows main was rewritten, its worktree starts at %q", got)
	}
	gitMust(t, folder, "commit", "-q", "--allow-empty", "-m", "mine")
	if got := start("c"); got != "mine" {
		t.Errorf("with a commit of the user's on main, its worktree starts at %q", got)
	}
}

// A turn that starts while Tidy looks at the worktree: git stops at rev-list, the last thing it looks at before it ends
// Claude Code, until the message is written.
func TestATurnThatStartsWhileItsWorktreeIsLookedAtIsNotCut(t *testing.T) {
	h, hd, _ := newHost(t)
	folder := folderWithOrigin(t)
	spec := Spec{Repo: folder, Worktree: true}
	if err := h.Start("a", spec); err != nil {
		t.Fatal(err)
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	gate := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\ncase \"$1\" in rev-list) : > %[1]s/looking; while [ ! -e %[1]s/go ]; do sleep 0.01; done ;; esac\nexec %[2]s \"$@\"\n", gate, real)
	if err := os.WriteFile(filepath.Join(gate, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", gate+string(os.PathListSeparator)+os.Getenv("PATH"))
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.Tidy("a", folder)
	}()
	chattest.Eventually(t, "git to look at the worktree", func() bool { _, err := os.Stat(filepath.Join(gate, "looking")); return err == nil })
	if err := h.Write("a", agent.UserLine("SLOW")); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(gate, "go"), nil, 0o644)
	<-done
	if !isWorktree(worktreeDir(h.Data, "a")) || !h.InTurn("a") || hd.count("a", worktreeLine) != 0 {
		t.Fatalf("the turn was cut: worktree %v, in a turn %v", isWorktree(worktreeDir(h.Data, "a")), h.InTurn("a"))
	}
	if hd.count("a", tidiedLine) != 1 {
		t.Error("leaving the turn as it is, it does not say it is over")
	}
	_ = h.Write("a", agent.UserLine("go on"))
	chattest.Eventually(t, "the turn's end", func() bool { return hd.count("a", `"type":"result"`) == 1 && !h.InTurn("a") })
	h.Tidy("a", folder)
	if isWorktree(worktreeDir(h.Data, "a")) || len(h.Running()) != 0 {
		t.Error("between turns, its worktree stays")
	}
}

// Git fails to read the branches of a repository when one goes meanwhile, as with the worktree of another conversation
// archived at once, which left this one's there: Tidy looks at it only once nobody else changes the repository.
func TestTidyLooksAtAWorktreeOnlyWhileNothingElseChangesItsRepository(t *testing.T) {
	h, hd, _ := newHost(t)
	folder := folderWithOrigin(t)
	at, err := Dir(h.Data, "a", Spec{Repo: folder, Worktree: true})
	if err != nil {
		t.Fatal(err)
	}
	tidied := make(chan struct{})
	repo.Locked(folder, func() {
		go func() {
			defer close(tidied)
			h.Tidy("a", folder)
		}()
		// Enough for it to look, if it did not wait.
		time.Sleep(200 * time.Millisecond)
		err = os.WriteFile(filepath.Join(at, "late.txt"), []byte("mine"), 0o644)
	})
	<-tidied
	if err != nil {
		t.Fatal(err)
	}
	if !isWorktree(at) || hd.count("a", `"files":1`) != 1 {
		t.Errorf("with a file written while its repository was held, its worktree is there: %v, and it says %v", isWorktree(at), hd.lines["a"])
	}
}

// What the user's git is set to show does not decide what a worktree holds.
func TestAWorktreeHoldsItsNewFilesAlsoWhenGitIsSetNotToShowThem(t *testing.T) {
	h, hd, _ := newHost(t)
	folder := folderWithOrigin(t)
	gitMust(t, folder, "config", "status.showUntrackedFiles", "no")
	at, err := Dir(h.Data, "a", Spec{Repo: folder, Worktree: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(at, "drafts"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"one.txt", "two.txt", "three.txt"} {
		if err := os.WriteFile(filepath.Join(at, "drafts", name), []byte("mine"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h.Tidy("a", folder)
	if !isWorktree(at) || hd.count("a", `"files":3`) != 1 {
		t.Errorf("archived with three new files in a new folder, its worktree is there: %v, and it says %v", isWorktree(at), hd.lines["a"])
	}
	if err := Remove(h.Data, "a", folder); err != nil || !isWorktree(at) {
		t.Errorf("closed with them, its worktree is there: %v, %v", isWorktree(at), err)
	}
}

func TestTidyTakesTheBranchOfAWorktreeThatWentWithoutIt(t *testing.T) {
	h, _, _ := newHost(t)
	folder := folderWithOrigin(t)
	for _, id := range []string{"a", "b"} {
		at, err := Dir(h.Data, id, Spec{Repo: folder, Worktree: true})
		if err != nil {
			t.Fatal(err)
		}
		if id == "b" {
			gitMust(t, at, "commit", "-q", "--allow-empty", "-m", "mine")
		}
		gitMust(t, folder, "worktree", "remove", "--force", at)
		h.Tidy(id, folder)
	}
	if got := gitMust(t, folder, "branch", "--list", "kamar/*", "--format=%(refname:short)"); got != "kamar/chat-b" {
		t.Errorf("the branches left are %q, want only the one with a commit of its own", got)
	}
}

// A turn Claude Code starts by itself, as when what it left in the background ends, is a turn as any other.
func TestATurnClaudeCodeStartsByItselfIsNotCut(t *testing.T) {
	h, hd, dir := newHost(t)
	folder := folderWithOrigin(t)
	if err := h.Start("a", Spec{Repo: folder, Worktree: true, Idle: 300 * time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	_ = h.Write("a", agent.UserLine("BACKGROUND"))
	chattest.Eventually(t, "its first turn", func() bool { return hd.count("a", `"type":"result"`) == 1 })
	if err := os.WriteFile(filepath.Join(dir, "wake"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	chattest.Eventually(t, "the turn it starts", func() bool { return hd.count("a", "Working") == 1 })
	if !h.InTurn("a") || h.Busy() != 1 {
		t.Errorf("in the turn it started, in a turn = %v, busy = %d", h.InTurn("a"), h.Busy())
	}
	h.Tidy("a", folder)
	time.Sleep(400 * time.Millisecond)
	if !isWorktree(worktreeDir(h.Data, "a")) || h.Len() != 1 {
		t.Fatal("archived in it, or idle for long, it was cut")
	}
	_ = h.Write("a", agent.UserLine("go on"))
	chattest.Eventually(t, "its end", func() bool { return hd.count("a", "Done slowly.") == 1 })
}
