package chat

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/agent/chattest"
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
	for _, tc := range []struct {
		id   string
		work func(dir string)
		want Left
	}{
		{"clean", func(string) {}, Left{}},
		{"files", func(d string) {
			os.WriteFile(filepath.Join(d, "a.txt"), []byte("a"), 0o644)
			os.WriteFile(filepath.Join(d, "b.txt"), []byte("b"), 0o644)
		}, Left{Files: 2}},
		{"commits", func(d string) { gitMust(t, d, "commit", "-q", "--allow-empty", "-m", "mine") }, Left{Commits: 1}},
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
		if isWorktree(at) != stays || (branch != "") != stays || h.InTurn(tc.id) || (len(h.Running()) > 0) != stays {
			t.Errorf("%s: worktree there %v, branch %q, running %v", tc.id, isWorktree(at), branch, h.Running())
		}
		h.Close(tc.id)
		if stays {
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
	if last("plain") != nil || len(h.Running()) != 1 {
		t.Errorf("with no worktree: %+v, running %v", last("plain"), h.Running())
	}
}
