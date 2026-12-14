package factory

import (
	"context"
	"fmt"
	"slices"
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
	// After the agent and the reviewer, the pull request's title and description, and then learning.
	learn := fk.get(t, "args-4")
	if !strings.Contains(learn, "--resume\nimpl-1\n") || !strings.Contains(fk.get(t, "prompt-4"), "file:"+strings.TrimSuffix(lastPart(src), ".git")+"/") {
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
	// The agent and the pull request's title and description.
	if quiet.get(t, "count") != "2\n" {
		t.Error("an agent said what it learned without being asked")
	}

}

func TestATaskThatFailsSaysWhatItLearnedToo(t *testing.T) {
	src := source(t)
	idle := newFake(t)
	idle.set(t, "implementer", "true")
	idle.set(t, "learned", `{"notes":[{"name":"nothing-to-commit","description":"The task needs a change","kind":"pitfall","body":"Commit it.","sources":["file:x/work.txt"]}]}`)
	i := idle.factory(t, false)
	i.Learn = func() bool { return true }
	r, err := i.Run(context.Background(), Task{Source: src, Text: "Do nothing"})
	if err != nil || r.Done() || r.Why != "the agent left no changes" {
		t.Fatalf("the task did not fail as it should: %v, %+v", err, r)
	}
	if len(r.Learned) != 1 || r.Learned[0].Name != "nothing-to-commit" || r.Learn == nil || idle.get(t, "count") != "2\n" {
		t.Errorf("a task that failed was not asked what it learned: %+v", r)
	}
	if learn := idle.get(t, "prompt-2"); !strings.Contains(learn, "whether it went well or not") || !strings.Contains(idle.get(t, "args-2"), "--resume\nimpl-1\n") {
		t.Errorf("the learn run of a failed task:\n%s", learn)
	}

	asking := newFake(t)
	asking.set(t, "says-1", `Started on it.\nQUESTION FOR THE USER\nShould work.txt keep one line or many?`)
	a := asking.factory(t, false)
	a.Learn = func() bool { return true }
	if r, _ := a.Run(context.Background(), Task{Source: src, Text: "Add work.txt"}); r.Question == "" || r.Learn != nil || asking.get(t, "count") != "1\n" {
		t.Errorf("a task that waits for an answer was asked what it learned: %+v", r)
	}
}

// requestArgs are a run's arguments without those that leave Claude Code's request to the model the same: the session
// it goes on in and the turns it may take.
func requestArgs(args string) []string {
	var kept []string
	skip := false
	for _, a := range strings.Split(strings.TrimSuffix(args, "\n"), "\n") {
		if skip {
			skip = false
			continue
		}
		if a == "--resume" || a == "--session-id" || a == "--max-turns" {
			skip = true
			continue
		}
		kept = append(kept, a)
	}
	return kept
}

func TestLearnGoesOnWithWhatTheSessionsLastRunHad(t *testing.T) {
	for _, c := range []struct {
		name   string
		verify string
		inbox  bool
		last   int
	}{{"after working", "", false, 1}, {"after working with the user's inbox", "", true, 1}, {"after trying the change", "make dev", true, 2}} {
		t.Run(c.name, func(t *testing.T) {
			fk := newFake(t)
			f := fk.factory(t, false)
			f.Learn = func() bool { return true }
			task := Task{Source: source(t), Text: "Add work.txt", Verify: c.verify}
			if c.inbox {
				task.Inbox = func() []string { return nil }
			}
			if _, err := f.Run(context.Background(), task); err != nil {
				t.Fatal(err)
			}
			// The pull request's title and description go between the session's last run and learning, and go on as it
			// did too.
			if !strings.Contains(fk.get(t, fmt.Sprintf("prompt-%d", c.last+1)), "write the pull request's description") {
				t.Fatalf("run %d is not the one of the pull request's title and description", c.last+1)
			}
			if !strings.Contains(fk.get(t, fmt.Sprintf("prompt-%d", c.last+2)), "The work is over") {
				t.Fatalf("run %d is not the learn run", c.last+2)
			}
			last, describe, learn := fk.get(t, fmt.Sprintf("args-%d", c.last)), fk.get(t, fmt.Sprintf("args-%d", c.last+1)), fk.get(t, fmt.Sprintf("args-%d", c.last+2))
			if !slices.Equal(requestArgs(last), requestArgs(learn)) || !slices.Equal(requestArgs(last), requestArgs(describe)) {
				t.Errorf("learn does not go on as the session's last run did, so its prompt cache is lost:\nlast run:\n%s\ndescribe:\n%s\nlearn:\n%s", last, describe, learn)
			}
			if !strings.Contains(learn, "--resume\nimpl-1\n") || !strings.Contains(learn, fmt.Sprintf("--max-turns\n%d\n", learnTurns)) {
				t.Errorf("the learn run: %s", learn)
			}
		})
	}
}

func TestLessonsAreReadFromTheReplysJSONBlock(t *testing.T) {
	note := func(name string) string {
		return `{"name":"` + name + `","description":"d","kind":"pitfall","body":"b","sources":["file:x/a.go"]}`
	}
	for _, c := range []struct {
		name  string
		text  string
		names []string
	}{
		{"a block", "Here they are.\n\n```json\n{\"notes\":[" + note("one") + "]}\n```\n", []string{"one"}},
		{"the last block", "```json\n{\"notes\":[" + note("draft") + "]}\n```\nBetter:\n```json\n{\"notes\":[" + note("final") + "]}\n```", []string{"final"}},
		{"a reply that is JSON", "{\"notes\":[" + note("bare") + "]}", []string{"bare"}},
		{"at most three", "```json\n{\"notes\":[" + note("a") + "," + note("b") + "," + note("c") + "," + note("d") + "]}\n```", []string{"a", "b", "c"}},
		{"none", "Nothing worth it.\n```json\n{\"notes\":[]}\n```", nil},
		{"invalid JSON", "```json\n{\"notes\":[" + note("cut") + "\n```", nil},
		{"no notes", "```json\n{\"lessons\":[" + note("other") + "]}\n```", nil},
		{"no block", "I learned nothing worth keeping.", nil},
		{"notes the schema refuses", "```json\n{\"notes\":[" + note("ok") + `,{"name":"x","description":"d","kind":"rumour","body":"b"},{"name":"y","kind":"pitfall","body":"b"}]}` + "\n```", []string{"ok"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var names []string
			for _, n := range lessonsIn(c.text, 3) {
				names = append(names, n.Name)
			}
			if !slices.Equal(names, c.names) {
				t.Errorf("lessonsIn = %v, want %v", names, c.names)
			}
		})
	}
	if got := lessonsIn("```json\n{\"notes\":["+note("a")+","+note("b")+"]}\n```", 1); len(got) != 1 || got[0].Name != "a" {
		t.Errorf("at most as many as kamar.yaml says: %v", got)
	}
}

func lastPart(p string) string { return p[strings.LastIndex(p, "/")+1:] }
