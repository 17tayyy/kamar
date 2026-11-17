package api

import (
	"context"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/store"
)

type fakeWorktrees struct{ cleaned []string }

func (f *fakeWorktrees) Cleanup(_ context.Context, _, id string) error {
	f.cleaned = append(f.cleaned, id)
	return nil
}

func TestAMergedPullRequestCleansUpItsWorktree(t *testing.T) {
	k := setup(t)
	k.pair()
	fw := &fakeWorktrees{}
	k.s.Worktrees = fw
	here, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "on the server"})
	there, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "on the desk", Machine: "desk"})
	k.s.PullClosed(context.Background(), here.ID)
	k.s.PullClosed(context.Background(), there.ID)
	if got := fw.cleaned; len(got) != 1 || got[0] != here.ID {
		t.Errorf("the server cleaned %v", got)
	}
	_, body := k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":0}`)
	if !strings.Contains(body, `"clean":[{"id":"`+there.ID+`","source":"/code/api"}]`) {
		t.Errorf("the desk is not told to clean up: %s", body)
	}
	if _, body := k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":0}`); strings.Contains(body, `"clean"`) {
		t.Errorf("the desk is told twice: %s", body)
	}
}
