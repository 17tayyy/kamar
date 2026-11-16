package factory

import (
	"context"
	"strings"
	"testing"
)

func TestTheAgentsReadTheBrainAndSayWhatTheyLearned(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	fk.set(t, "learned", `{"notes":[{"name":"work-file","description":"work.txt only grows","kind":"pitfall","body":"Append, never rewrite.","sources":["file:x/work.txt"]}]}`)
	f := fk.factory(t, true)
	f.Learn = func() bool { return true }
	r, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt", Notes: "BRAIN-NOTES: commits in English."})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fk.get(t, "prompt-1"), "BRAIN-NOTES: commits in English.") {
		t.Error("the agent did not get the brain's notes")
	}
	if review := fk.get(t, "prompt-2"); !strings.Contains(review, "BRAIN-NOTES") || !strings.Contains(review, "conventions") {
		t.Errorf("the reviewer did not get the brain's notes:\n%s", review)
	}
	learn := fk.get(t, "args-3")
	if !strings.Contains(learn, "--resume\nimpl-1\n") || !strings.Contains(learn, "--tools\n\n") || !strings.Contains(fk.get(t, "prompt-3"), "file:"+strings.TrimSuffix(lastPart(src), ".git")+"/") {
		t.Errorf("the learn run: %s", learn)
	}
	if len(r.Learned) != 1 || r.Learned[0].Name != "work-file" || r.Learn == nil || !r.Done() {
		t.Errorf("report = %+v", r)
	}

	quiet := newFake(t)
	q := quiet.factory(t, false)
	if _, err := q.Run(context.Background(), Task{Source: src, Text: "Add work.txt"}); err != nil {
		t.Fatal(err)
	}
	if quiet.get(t, "count") != "1\n" {
		t.Error("an agent said what it learned without being asked")
	}

	idle := newFake(t)
	idle.set(t, "implementer", "true")
	i := idle.factory(t, false)
	i.Learn = func() bool { return true }
	if r, _ := i.Run(context.Background(), Task{Source: src, Text: "Do nothing"}); len(r.Learned) != 0 || idle.get(t, "count") != "1\n" {
		t.Errorf("a task that left nothing was asked what it learned: %+v", r)
	}
}

func lastPart(p string) string { return p[strings.LastIndex(p, "/")+1:] }
