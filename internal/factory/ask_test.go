package factory

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/repo"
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

func TestATaskThatGoesOnFindsItsBaseAsItIsNow(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	fk.set(t, "says-1", `Started on it.\nQUESTION FOR THE USER\nOne line or many?`)
	f := fk.factory(t, true)
	task := Task{Source: src, Text: "Add work.txt"}
	r, err := f.Run(context.Background(), task)
	if err != nil || r.Question == "" {
		t.Fatalf("report = %+v, %v", r, err)
	}
	// main moves on while the task waits, and the agent that goes on has no way of its own to fetch it.
	git(t, src, "commit", "--quiet", "--allow-empty", "-m", "main moves on")
	tip := git(t, src, "rev-parse", "HEAD")
	seen := filepath.Join(fk.state, "origin-main")
	fk.set(t, "implementer", "git rev-parse origin/main > "+seen+"; echo more >> work.txt && git add work.txt && git commit --quiet -m more")

	task.Prior, task.Reply = &r, "Many lines."
	if _, err := f.Run(context.Background(), task); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(fk.get(t, "origin-main")); got != tip {
		t.Errorf("the agent that went on found origin/main at %s, not at main's tip %s", got, tip)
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
	// Its implementer and reviewer twice, and the pull request's title and description, before it goes on.
	if !strings.Contains(fk.get(t, "prompt-6"), "tells you how to go on:\n\nThat problem is fine: leave it.") {
		t.Errorf("prompt = %q", fk.get(t, "prompt-6"))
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
	again, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt", Prior: &r, Reply: "A"})
	if err == nil || reason.CodeOf(err.Error()) != reason.WorktreeGone {
		t.Errorf("Run = %v", err)
	}
	if !strings.Contains(again.Lost, "is gone from the computer that ran it") {
		t.Errorf("the report does not say why it cannot go on: %q", again.Lost)
	}
}

// Wherever a task finds it has nothing to go on from, it ends with a reason that has a code.
func TestATaskWithNothingToGoOnFromSaysWhyWithACode(t *testing.T) {
	src := source(t)
	here, gone := repo.Worktree{Dir: t.TempDir()}, repo.Worktree{Dir: filepath.Join(t.TempDir(), "gone")}
	waits := &Plan{Issue: "Add work.txt", Verdict: PlanDecision, Waited: true, Questions: []string{"A or B?"}}
	worked := []Round{{Number: 1, Agent: agent.Result{SessionID: "s1"}}}
	signedOut := agent.ErrSignedOut.Error()
	for _, c := range []struct {
		name  string
		prior Report
		plan  bool
		want  reason.Code
	}{
		{"its planner waited and its worktree is gone", Report{Worktree: gone, Plan: waits, Question: "A or B?"}, true, reason.WorktreeGone},
		{"signed out before it had a worktree", Report{NeedsHuman: true, Why: signedOut}, false, reason.NoWorktree},
		{"signed out and its worktree is gone", Report{Worktree: gone, NeedsHuman: true, Why: signedOut}, false, reason.WorktreeGone},
		{"its agent left no session", Report{Worktree: here, Question: "A or B?", Rounds: []Round{{Number: 1}}}, false, reason.NoSession},
		{"its agent left a session and no worktree", Report{Question: "A or B?", Rounds: worked}, false, reason.NoWorktree},
		{"its agent left a session and its worktree is gone", Report{Worktree: gone, Question: "A or B?", Rounds: worked}, false, reason.WorktreeGone},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := newFake(t).factory(t, false).Run(context.Background(), Task{Source: src, Text: "Add work.txt", Plan: c.plan, Prior: &c.prior, Reply: "A"})
			if err == nil || reason.CodeOf(err.Error()) != c.want {
				t.Errorf("Run = %v, want the reason %s", err, c.want)
			}
		})
	}
}

func TestASecretReachesTheRunAndNeverItsReport(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	fk.set(t, "says-1", "Done, and I saw sk_live_abc123 on the way.")
	f := fk.factory(t, false)
	secrets := map[string]string{"STRIPE_KEY": "sk_live_abc123"}
	r, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt", Secrets: secrets,
		Gates: []gates.Gate{{Name: "key", Command: `test "$STRIPE_KEY" = sk_live_abc123 && echo "the key is $STRIPE_KEY"`}}})
	if err != nil || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if out := r.Rounds[0].Gates[0].Output; !strings.Contains(out, "[secret STRIPE_KEY]") || strings.Contains(out, "sk_live") {
		t.Errorf("the gate's output = %q", out)
	}
	if strings.Contains(r.Rounds[0].Agent.Text, "sk_live") {
		t.Errorf("the agent's summary keeps the secret: %q", r.Rounds[0].Agent.Text)
	}
	if prompt := fk.get(t, "prompt-1"); !strings.Contains(prompt, "These are in your environment, by name: STRIPE_KEY") || strings.Contains(prompt, "sk_live") {
		t.Errorf("the prompt = %q", prompt)
	}
	logs, _ := filepath.Glob(filepath.Join(f.Data, "runs", r.ID, "*.jsonl"))
	for _, l := range logs {
		if b, _ := os.ReadFile(l); strings.Contains(string(b), "sk_live") {
			t.Errorf("%s keeps the secret", l)
		}
	}

	// The first task's agent and the run that writes its pull request's title and description ran before.
	fk.set(t, "says-3", `I need to call Stripe.\nSECRET FOR THE USER\nSTRIPE_WEBHOOK_SECRET — to check the signature of Stripe's webhooks`)
	r, err = f.Run(context.Background(), Task{Source: src, Text: "Check Stripe's webhooks"})
	if err != nil || r.Secret != "STRIPE_WEBHOOK_SECRET" || r.Question != "to check the signature of Stripe's webhooks" || r.Done() {
		t.Fatalf("asking for a secret: %+v, %v", r, err)
	}
	if r.Rounds[0].Agent.Text != "I need to call Stripe." {
		t.Errorf("the agent's words = %q", r.Rounds[0].Agent.Text)
	}
}

// TestTheKeyOfTheAccountIsNeverKept has an agent that prints the key of the API key it runs with everywhere kamar keeps
// what a run does, and the value of a secret with hosts with it, and gates and a setup that look for the key in vain.
func TestTheKeyOfTheAccountIsNeverKept(t *testing.T) {
	src := source(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude-api"))
	t.Cleanup(func() { account.UsePaid(nil) })
	if err := account.UsePaid([]account.Paid{{Folder: "~/.claude-api", Kind: account.APIKey, Secrets: map[string]string{account.AnthropicKey: "sk-ant-abc123"}}}); err != nil {
		t.Fatal(err)
	}
	fk := newFake(t)
	fk.set(t, "implementer", `printf 'The key is %s.' "$ANTHROPIC_API_KEY" > "`+fk.state+`/says-1"
env > "$KAMAR_EVIDENCE/env.txt"
echo "It holds `+hostedValue+`" >> "$KAMAR_EVIDENCE/env.txt"
echo '{"type":"assistant","message":{"content":[{"type":"text","text":"It is '"$ANTHROPIC_API_KEY"', and `+hostedValue+`"}]}}'
echo x > work.txt && git add work.txt && git commit --quiet -m work`)
	f := fk.factory(t, false)
	var events strings.Builder
	none := `test -z "$ANTHROPIC_API_KEY" && ! env | grep sk-ant`
	r, err := f.Run(context.Background(), Task{ID: "t1", Source: src, Text: "Add work.txt", Setup: none,
		Gates: []gates.Gate{{Name: "none", Command: none}}, Hosted: hostedKey(),
		OnEvent:  func(e agent.Event) { events.Write(e.Raw) },
		Progress: func(r Report) { raw, _ := json.Marshal(r); events.Write(raw) }})
	if err != nil || !r.Done() || r.Setup == nil || !r.Setup.OK {
		t.Fatalf("report = %+v, %v", r, err)
	}
	const hidden = "[secret ANTHROPIC_API_KEY of the Claude account]"
	report, _ := json.Marshal(r)
	kept := map[string]string{"the report": string(report), "the events": events.String()}
	for _, pattern := range []string{filepath.Join(f.Data, "runs", r.ID, "*.jsonl"), filepath.Join(EvidenceDir(f.Data, r.ID, 1), "env.txt")} {
		files, _ := filepath.Glob(pattern)
		if len(files) == 0 {
			t.Errorf("no %s", pattern)
		}
		for _, file := range files {
			raw, _ := os.ReadFile(file)
			kept[filepath.Base(file)] = string(raw)
		}
	}
	said := 0
	for name, text := range kept {
		if strings.Contains(text, "sk-ant-abc123") || strings.Contains(text, hostedValue) {
			t.Errorf("%s keeps the key", name)
		}
		if strings.Contains(text, hidden) {
			said++
		}
	}
	if said < 4 || !strings.Contains(r.Rounds[0].Agent.Text, hidden) {
		t.Errorf("the agent did not have its key: %d of %d say it", said, len(kept))
	}
}
