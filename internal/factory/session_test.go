package factory

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
)

type sessionPublisher struct {
	pushed string
	pr     github.PR
}

func (p *sessionPublisher) Push(ctx context.Context, w repo.Worktree) error {
	p.pushed = w.Branch
	return nil
}
func (p *sessionPublisher) OpenPR(ctx context.Context, pr github.PR) (github.Opened, error) {
	p.pr = pr
	return github.Opened{Number: 3, URL: "https://github.com/acme/api/pull/3"}, nil
}

func TestASessionWorksInItsOwnWorktreeAndIsPublishedOrDiscarded(t *testing.T) {
	f := newFake(t)
	fac := f.factory(t, false)
	src := source(t)
	ctx := context.Background()
	res, err := fac.Session(ctx, SessionTurn{ID: "s1", Source: src, Text: "Change work.txt", Seq: 1})
	if err != nil {
		t.Fatal(err)
	}
	if res.Branch != "kamar/session-s1" || res.Base != "origin/main" || len(res.Changes) != 1 || res.Changes[0].Path != "work.txt" || len(res.Log) != 1 {
		t.Fatalf("the first turn = %+v", res)
	}
	args := f.get(t, "args-1")
	if !strings.Contains(args, "--tools\ndefault") || !strings.Contains(args, "--permission-mode\nbypassPermissions") {
		t.Errorf("the session's agent ran with:\n%s", args)
	}
	res2, err := fac.Session(ctx, SessionTurn{ID: "s1", Source: src, Base: res.Base, Text: "Again", Resume: res.Agent.SessionID, Seq: 3})
	if err != nil || res2.Dir != res.Dir || len(res2.Log) != 2 {
		t.Fatalf("the second turn = %+v, %v", res2, err)
	}
	if !strings.Contains(f.get(t, "args-2"), "--resume\nimpl-1") {
		t.Error("the second turn did not go on in the session")
	}
	os.WriteFile(filepath.Join(res.Dir, "left.txt"), []byte("left\n"), 0o644)
	p := &sessionPublisher{}
	opened, err := fac.PublishSession(ctx, SessionTurn{ID: "s1", Source: src, Base: res.Base}, "Fix work.txt", "Why.", p)
	if err != nil || opened.Number != 3 || p.pushed != "kamar/session-s1" || p.pr.Base != "main" || !p.pr.Draft || p.pr.Title != "Fix work.txt" {
		t.Fatalf("publishing = %+v, %v; %+v", opened, err, p)
	}
	if dirty, _ := (repo.Worktree{Dir: res.Dir}).Dirty(ctx); dirty {
		t.Error("what the session left was not committed")
	}
	if err := fac.DiscardSession(ctx, SessionTurn{ID: "s1", Source: src}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(res.Dir); !os.IsNotExist(err) {
		t.Error("the discarded session's worktree is still there")
	}
	if out, _ := exec.Command("git", "-C", repo.CloneDir(fac.Data, src), "branch", "--list", "kamar/session-s1").Output(); len(out) > 0 {
		t.Errorf("the discarded session's branch is still there: %s", out)
	}
}
