package mcp

import (
	"fmt"
	"slices"
	"testing"

	"github.com/17tayyy/kamar/internal/store"
)

func TestTheActiveTasksComeWholeHoweverManyEndedAfterThem(t *testing.T) {
	s, ids := world(t)
	old, err := s.Store.Add(store.Task{Source: src, Text: "Wait for a person"})
	if err != nil {
		t.Fatal(err)
	}
	s.Store.Start(old.ID)
	s.Store.Finish(old.ID, store.NeedsHuman, nil, "look at it")
	lost, err := s.Store.Add(store.Task{Source: src, Text: "Its pull request is unknown"})
	if err != nil {
		t.Fatal(err)
	}
	s.Store.Start(lost.ID)
	s.Store.Finish(lost.ID, store.Done, nil, "")
	s.Store.SetPR(lost.ID, 99, "https://github.com/acme/api/pull/99")
	for i := range 30 {
		x, err := s.Store.Add(store.Task{Source: src, Text: fmt.Sprintf("Task %d", i)})
		if err != nil {
			t.Fatal(err)
		}
		s.Store.Start(x.ID)
		s.Store.Finish(x.ID, store.Done, nil, "")
	}
	list := func(args string) []string {
		var got []taskLine
		callOK(t, s, "list_tasks", args, &got)
		var out []string
		for _, l := range got {
			out = append(out, l.ID)
		}
		return out
	}
	active := list(`{"state":"active","limit":1}`)
	want := []string{ids["done"], ids["running"], ids["queued"], old.ID}
	slices.Sort(active)
	slices.Sort(want)
	if !slices.Equal(active, want) {
		t.Errorf("active = %v, want %v", active, want)
	}
	ended := list(`{"state":"ended","limit":200}`)
	if len(ended) != 31 || !slices.Contains(ended, lost.ID) {
		t.Errorf("ended = %d tasks, with the one of an unknown pull request: %v", len(ended), slices.Contains(ended, lost.ID))
	}
}
