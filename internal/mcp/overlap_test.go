package mcp

import (
	"fmt"
	"slices"
	"testing"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
)

func TestStartingATaskWarnsOfTheOtherWorkOnItsFiles(t *testing.T) {
	s, _ := world(t)
	if err := s.Store.SavePull(store.Pull{Repo: "acme/api", Pull: github.Pull{Number: 9, Title: "Retry", State: "open"}, Files: []github.File{{Path: "internal/retry.go"}}}); err != nil {
		t.Fatal(err)
	}
	type answer struct {
		ID       string
		Overlaps []factory.Overlap
		Warning  string
	}
	var other, mine, apart answer
	callOK(t, s, "add_task", `{"repo":"api","task":"Log in internal/log.go","start":true}`, &other)
	if err := s.Store.Start(other.ID); err != nil {
		t.Fatal(err)
	}
	callOK(t, s, "add_task", `{"repo":"api","task":"Log the tries of internal/retry.go with internal/log.go"}`, &mine)
	if len(mine.Overlaps) != 0 {
		t.Errorf("in the backlog, nothing starts yet: %+v", mine)
	}
	callOK(t, s, "start_task", fmt.Sprintf(`{"id":%q}`, mine.ID), &mine)
	if len(mine.Overlaps) != 2 || mine.Warning == "" || mine.Overlaps[0].Task != other.ID || !slices.Equal(mine.Overlaps[0].Files, []string{"internal/log.go"}) ||
		mine.Overlaps[1].Pull != 9 || !slices.Equal(mine.Overlaps[1].Files, []string{"internal/retry.go"}) {
		t.Errorf("start_task = %+v", mine)
	}
	t.Logf("start_task warns %q of %+v", mine.Warning, mine.Overlaps)
	// One started before that still waits for an agent counts too.
	var after answer
	callOK(t, s, "add_task", `{"repo":"api","task":"Tidy internal/retry.go","start":true}`, &after)
	if len(after.Overlaps) != 2 || after.Overlaps[0].Task != mine.ID || !after.Overlaps[0].Queued || after.Overlaps[1].Pull != 9 {
		t.Errorf("add_task after one in the queue = %+v", after)
	}
	callOK(t, s, "add_task", `{"repo":"api","task":"Change internal/apart.go","start":true}`, &apart)
	if len(apart.Overlaps) != 0 || apart.Warning != "" {
		t.Errorf("a task apart = %+v", apart)
	}

	// One that starts on its own has nobody to answer then: adding it says it, and status while it runs.
	var alone answer
	callOK(t, s, "add_task", `{"repo":"api","task":"Rework internal/retry.go","start_mode":"auto"}`, &alone)
	if len(alone.Overlaps) == 0 || alone.Warning == "" {
		t.Errorf("add_task of one that starts on its own = %+v", alone)
	}
	// It goes after the others because they touch the same file: only the pull request it does not wait for is left.
	var chained, clear answer
	callOK(t, s, "add_task", fmt.Sprintf(`{"repo":"api","task":"Split internal/retry.go","start_mode":"auto","after":[%q,%q]}`, mine.ID, after.ID), &chained)
	if len(chained.Overlaps) != 1 || chained.Overlaps[0].Pull != 9 {
		t.Errorf("add_task of one that goes after the others = %+v", chained)
	}
	callOK(t, s, "add_task", fmt.Sprintf(`{"repo":"api","task":"Split internal/log.go","start_mode":"auto","after":[%q,%q]}`, mine.ID, other.ID), &clear)
	if len(clear.Overlaps) != 0 || clear.Warning != "" {
		t.Errorf("add_task of one with nothing else on its files = %+v", clear)
	}
	if err := s.Store.Start(mine.ID); err != nil {
		t.Fatal(err)
	}
	var v statusView
	callOK(t, s, "status", `{}`, &v)
	i := slices.IndexFunc(v.Running, func(l taskLine) bool { return l.ID == mine.ID })
	if i < 0 || len(v.Running[i].Overlaps) != 2 {
		t.Errorf("running = %+v", v.Running)
	}
}
