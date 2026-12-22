package factory

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/repo"
)

func TestABriefFromBeforeKeepsItsDecisionsAsText(t *testing.T) {
	var b Brief
	if err := json.Unmarshal([]byte(`{"summary":"Retries webhooks.","decisions":["three tries","no backoff"],"sha":"h1"}`), &b); err != nil {
		t.Fatal(err)
	}
	if len(b.Decisions) != 2 || b.Decisions[0].What != "three tries" || b.Decisions[1].What != "no backoff" || b.Decisions[0].Kind != "" {
		t.Fatalf("decisions = %+v", b.Decisions)
	}
	if b.Decisions[0].Askable([]string{DecisionProduct, DecisionDesign, DecisionTechnical}) {
		t.Error("a decision of an old brief, with no kind and no alternative, is asked about")
	}
	raw, _ := json.Marshal(b)
	var again Brief
	if err := json.Unmarshal(raw, &again); err != nil || len(again.Decisions) != 2 || again.Decisions[0].What != "three tries" {
		t.Errorf("a brief read again = %+v %v\n%s", again.Decisions, err, raw)
	}
	if b.Decisions[0].ID() != (BriefDecision{What: "  Three   tries "}).ID() {
		t.Error("the id of a decision changes with its spacing or case")
	}
}

func TestABriefComparesItsDecisionsWithTheBrains(t *testing.T) {
	src, head, base := pullSource(t)
	state := t.TempDir()
	bin := writeScript(t, `cat > "`+state+`/prompt"; for a in "$@"; do if [ "$kamar_prev" = --settings ] && [ -f "$a" ]; then cat "$a"; echo; else printf '%s\n' "$a"; fi; kamar_prev=$a; done > "`+state+`/args"
echo '{"type":"result","subtype":"success","is_error":false,"result":"x","session_id":"b","num_turns":3,"structured_output":{"summary":"Retries webhooks.","why":"w","changes":[],"decisions":[`+
		`{"what":"It retries three times.","instead":"retry until it works","kind":"product","files":["retry.go"],"against":"Webhooks-Retry-Once","follows":"made-up"},`+
		`{"what":"It logs each try.","instead":"log only the last","kind":"design","files":[],"against":"","follows":"made-up"},`+
		`{"what":"A loop.","instead":"a ticker","kind":"bogus","files":[],"against":"","follows":""}`+
		`],"risks":[],"check":[],"beyond":"","mixed":"","since":"","gone":[]}}'`)
	f := Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: bin}}
	b, err := f.Brief(context.Background(), PullRequest{Source: src, FetchURL: src, Number: 7, Title: "Retry webhooks", Author: "bob",
		Head: "retry", HeadSHA: head, Base: "main", BaseSHA: base,
		Decisions: []memory.DecisionNote{{Name: "webhooks-retry-once", Description: "A webhook is tried once and then left to the user", AppliesTo: []string{"retry.go"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Decisions) != 3 {
		t.Fatalf("decisions = %+v", b.Decisions)
	}
	d := b.Decisions[0]
	if d.Against != "webhooks-retry-once" || d.Follows != "" || d.Kind != DecisionProduct || d.Instead != "retry until it works" || len(d.Files) != 1 {
		t.Errorf("a decision against the brain's = %+v", d)
	}
	if b.Decisions[1].Follows != "" || b.Decisions[2].Kind != "" {
		t.Errorf("decisions naming no note of the brain, or no kind there is = %+v", b.Decisions[1:])
	}
	prompt, _ := os.ReadFile(filepath.Join(state, "prompt"))
	for _, want := range []string{"- webhooks-retry-once: A webhook is tried once and then left to the user (for retry.go)", "against, the name of the one it goes against"} {
		if !strings.Contains(string(prompt), want) {
			t.Errorf("the prompt lacks %q:\n%s", want, prompt)
		}
	}
	if args, _ := os.ReadFile(filepath.Join(state, "args")); !strings.Contains(string(args), `"instead":{"type":"string"}`) {
		t.Errorf("the schema does not ask for each decision's alternative:\n%s", args)
	}
}

const workDecision = `---
name: work-file-says-done
description: work.txt says done when the work is over, never anything else
kind: decision
scope: project:demo
applies_to: [work.txt]
---

Decided on reviewing an earlier change.
`

const otherDecision = `---
name: readme-in-english
description: The README is in English
kind: decision
scope: project:demo
applies_to: [README.md]
---

Body.
`

func TestTheReviewerJudgesTheChangeAgainstTheDecisionsItTouches(t *testing.T) {
	fk := newFake(t)
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt",
		Gates:     []gates.Gate{{Name: "file", Command: "test -f work.txt"}},
		Decisions: map[string]string{"projects/demo/work-file-says-done.md": workDecision, "projects/demo/readme-in-english.md": otherDecision}})
	if err != nil {
		t.Fatal(err)
	}
	rev := fk.get(t, "prompt-2")
	if !strings.Contains(rev, "- work-file-says-done: work.txt says done when the work is over, never anything else (for work.txt)") ||
		!strings.Contains(rev, "goes against one of them") || strings.Contains(rev, "readme-in-english") {
		t.Errorf("the reviewer was told:\n%s", rev)
	}
	if rv := r.Rounds[0].Review; rv == nil || strings.Join(rv.Decisions, ",") != "work-file-says-done" {
		t.Errorf("the review = %+v", rv)
	}
	if impl := fk.get(t, "prompt-1"); strings.Contains(impl, "goes against one of them") {
		t.Errorf("the implementer was told what is the reviewer's:\n%s", impl)
	}
}

func TestADecisionReachesTheReviewerByItsTopic(t *testing.T) {
	tagged := strings.Replace(otherDecision, "applies_to: [README.md]", "tags: [greetings]", 1)
	fk := newFake(t)
	if _, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt with the greetings",
		Gates: []gates.Gate{{Name: "file", Command: "test -f work.txt"}}, Decisions: map[string]string{"projects/demo/readme-in-english.md": tagged}}); err != nil {
		t.Fatal(err)
	}
	if rev := fk.get(t, "prompt-2"); !strings.Contains(rev, "- readme-in-english: The README is in English") {
		t.Errorf("a decision whose tag the task names did not reach the reviewer:\n%s", rev)
	}
}

func TestTheAgentHearsOfADecisionOnTheFileItTouches(t *testing.T) {
	f := Factory{Data: t.TempDir(), Kamar: "/bin/kamar"}
	w := t.TempDir()
	h := f.fileHookFor(Task{Shelves: []string{"demo"}, Decisions: map[string]string{"projects/demo/work-file-says-done.md": workDecision}}, "t1",
		repo.Worktree{Dir: w})
	if h.settings == "" {
		t.Fatal("no hook for a task with a decision and learning off")
	}
	if both, err := withSubtrees(h.settings, w); err != nil || !strings.Contains(both, "task-notes") || worktreeHook(t, both) == "" {
		t.Errorf("the hook of the notes and that of the subagents' worktrees do not go together: %v\n%s", err, both)
	}
	if data, err := os.ReadFile(filepath.Join(h.dir, "projects", "demo", "work-file-says-done.md")); err != nil || string(data) != workDecision {
		t.Errorf("the hook's brain lacks the decision: %v", err)
	}
}
