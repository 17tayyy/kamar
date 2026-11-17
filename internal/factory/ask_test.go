package factory

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/gates"
)

func TestAnAgentCanAskTheUser(t *testing.T) {
	for _, tc := range []struct{ reply, says, question string }{
		{"Did it.", "Did it.", ""},
		{"Half of it.\nQUESTION FOR THE USER\nA or B? I would pick B.", "Half of it.", "A or B? I would pick B."},
		{"Half of it.\n\n**QUESTION FOR THE USER**\n\nA or B?", "Half of it.", "A or B?"},
		{"Half of it.\nQuestion for the user: A or B?", "Half of it.", "A or B?"},
		{"Half of it.\nQUESTION FOR THE USER", "Half of it.\nQUESTION FOR THE USER", ""},
	} {
		says, q := asked(tc.reply)
		if says != tc.says || q != tc.question {
			t.Errorf("asked(%q) = %q, %q", tc.reply, says, q)
		}
	}
}

func TestATaskWaitsForTheUsersAnswerAndGoesOn(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	fk.set(t, "says-1", `Started on it.\nQUESTION FOR THE USER\nShould work.txt keep one line or many?`)
	f := fk.factory(t, true)
	task := Task{Source: src, Text: "Add work.txt", Gates: []gates.Gate{{Name: "file", Command: "test -f work.txt"}}}
	r, err := f.Run(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	if r.Question != "Should work.txt keep one line or many?" || r.Done() || r.NeedsHuman || len(r.Rounds) != 1 {
		t.Fatalf("report = %+v", r)
	}
	if rd := r.Rounds[0]; rd.Asked != r.Question || rd.Agent.Text != "Started on it." || rd.Gates != nil || rd.Review != nil {
		t.Errorf("the round that asks = %+v", rd)
	}
	if !strings.Contains(fk.get(t, "prompt-1"), "QUESTION FOR THE USER") {
		t.Error("the agent was not told how to ask")
	}

	task.Prior, task.Reply = &r, "Many lines."
	r2, err := f.Run(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	if !r2.Done() || r2.Question != "" || len(r2.Rounds) != 2 || r2.Worktree != r.Worktree || len(r2.Commits) != 2 {
		t.Fatalf("after the answer: %+v", r2)
	}
	if rd := r2.Rounds[1]; len(rd.Changes) == 0 || len(r2.Rounds[0].Changes) == 0 {
		t.Errorf("the rounds do not keep what each changed: %+v / %+v", r2.Rounds[0].Changes, rd.Changes)
	}
	if rd := r2.Rounds[1]; rd.Number != 2 || rd.Told != "Many lines." || rd.Review == nil || len(rd.Gates) != 1 {
		t.Errorf("the round after the answer = %+v", rd)
	}
	prompt, args := fk.get(t, "prompt-2"), fk.get(t, "args-2")
	if !strings.Contains(prompt, "The user answered your question:\n\nMany lines.") || !strings.Contains(args, "--resume\nimpl-1\n") {
		t.Errorf("the agent did not go on in its session with the answer: %q\n%s", prompt, args)
	}
	if review := fk.get(t, "prompt-3"); !strings.Contains(review, "the user also said this to the agent") || !strings.Contains(review, "- Many lines.") {
		t.Errorf("the reviewer does not know what the user said after the task:\n%s", review)
	}
	if _, err := os.Stat(filepath.Join(f.Data, "runs", r.ID, "implement-2.jsonl")); err != nil {
		t.Errorf("the round after the answer has no log of its own: %v", err)
	}
	if r.Rounds[0].Asked == "" || len(r.Rounds) != 1 {
		t.Error("going on changed the report it went on from")
	}
}

func TestTheUserTellsATaskThatNeedsAPersonHowToGoOn(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	fk.set(t, "verdict-1", "major")
	fk.set(t, "verdict-2", "major")
	f := fk.factory(t, true)
	task := Task{Source: src, Text: "Add work.txt"}
	r, err := f.Run(context.Background(), task)
	if err != nil || !r.NeedsHuman {
		t.Fatalf("report = %+v, %v", r, err)
	}
	task.Prior, task.Reply = &r, "That problem is fine: leave it."
	r2, err := f.Run(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	if !r2.Done() || r2.NeedsHuman || r2.Why != "" || len(r2.Rounds) != 3 {
		t.Fatalf("after going on: %+v", r2)
	}
	if !strings.Contains(fk.get(t, "prompt-5"), "tells you how to go on:\n\nThat problem is fine: leave it.") {
		t.Errorf("prompt = %q", fk.get(t, "prompt-5"))
	}
}

func TestATaskWhoseWorktreeIsGoneCannotGoOn(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	fk.set(t, "says-1", `QUESTION FOR THE USER\nA or B?`)
	f := fk.factory(t, false)
	r, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt"})
	if err != nil || r.Question == "" {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if err := os.RemoveAll(r.Worktree.Dir); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt", Prior: &r, Reply: "A"}); err == nil ||
		!strings.Contains(err.Error(), "worktree is gone") {
		t.Errorf("Run = %v", err)
	}
}
