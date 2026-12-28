package factory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/repo"
)

func answerOf(t *testing.T, raw string) agent.Result {
	t.Helper()
	return agent.Result{Subtype: "success", Structured: json.RawMessage(raw)}
}

func TestAPlannedTaskHasItsFiveSectionsAndItsPointsToProve(t *testing.T) {
	a, why := readPlan(answerOf(t, `{"verdict":"ready","why":"Users lose the last page.","what":["Round up in `+"`pager/pager.go`"+`."],`+
		`"done_when":[{"point":"21 items make 3 pages.","proof":"a test"},{"point":"The invoices show it","proof":"go test output"}],`+
		`"out":[],"decided":["Pages start at 1."],"questions":[],"done_in":""}`))
	if why != "" {
		t.Fatal(why)
	}
	for _, c := range []struct{ language, done, out string }{{"", "**Done when**", "**Out**\nNothing."}, {"español", "**Hecho cuando**", "**Fuera**\nNada."}} {
		text := planText("Fix the pager", a, c.language)
		if !strings.HasPrefix(text, "Fix the pager\n\n**") || !strings.Contains(text, c.done) || !strings.Contains(text, c.out) {
			t.Errorf("in %q:\n%s", c.language, text)
		}
		points := donePoints(text)
		if len(points) != 2 || !strings.HasPrefix(points[0], "21 items make 3 pages. ") || !strings.Contains(points[1], "go test output") {
			t.Errorf("in %q the points are %q", c.language, points)
		}
	}
}

func TestKamarRefusesAPlanItCannotUse(t *testing.T) {
	for raw, want := range map[string]string{
		`{"verdict":"ready","why":"x","what":["y"],"done_when":[{"point":"z","proof":" "}]}`: "has no proof",
		`{"verdict":"ready","why":"x","what":["y"],"done_when":[]}`:                          "lacks its why",
		`{"verdict":"decision","questions":[" "]}`:                                           "without asking anything",
		`{"verdict":"done","questions":["Close it?"]}`:                                       "without saying where",
		`{"verdict":"maybe"}`: "no verdict kamar knows",
	} {
		if _, why := readPlan(answerOf(t, raw)); !strings.Contains(why, want) {
			t.Errorf("%s: %q", raw, why)
		}
	}
	if _, why := readPlan(agent.Result{Subtype: "error_max_turns", IsError: true}); why != "it stopped: error_max_turns" {
		t.Errorf("a planner that stopped: %q", why)
	}
}

func TestThePathsAPlanCitesMustExist(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "internal", "pager"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "internal", "pager", "pager.go"), []byte("package pager\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := planAnswer{Verdict: PlanReady, Why: "See `internal/pager/pager.go:12`.", What: []string{"Add `internal/pager/round.go`.",
		"Change `internal/pagr/pager.go` and `internal/web/list.go`.", "Run `go test ./...`."}}
	a.DoneWhen = append(a.DoneWhen, struct {
		Point string `json:"point"`
		Proof string `json:"proof"`
	}{"It works", "`internal/pagr/pager.go` again"})
	if got := missingPaths(dir, a); !slices.Equal(got, []string{"internal/pagr/pager.go", "internal/web/list.go"}) {
		t.Errorf("missing = %q", got)
	}
	a.Verdict = PlanDecision
	if got := missingPaths(dir, a); got != nil {
		t.Errorf("a plan that waits had its paths checked: %q", got)
	}
}

func TestThePlannedTaskDoesNotLinkItsIssue(t *testing.T) {
	p := &Plan{Issue: "Fix it\n\nIt is broken.\n\nFixes ENG-1", Verdict: PlanReady, Text: "Fix it\n\n**Why**\nx"}
	if got := planned(p); got != p.Text {
		t.Errorf("planned = %q", got)
	}
}

func TestAPlannerKamarCannotReadLeavesTheTaskToAPerson(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	fk.set(t, "verdict-1", "none")
	r, err := fk.factory(t, false).Run(t.Context(), Task{Source: src, Text: "Fix it\n\nFixes ENG-1", Plan: true})
	if err != nil {
		t.Fatal(err)
	}
	if !r.NeedsHuman || reason.CodeOf(r.Why) != reason.PlannerAnswer || len(r.Rounds) != 0 || r.Plan == nil || r.Plan.Invalid == "" ||
		!strings.HasSuffix(r.Why, ": "+r.Plan.Invalid) {
		t.Fatalf("report = %+v", r)
	}
}

// TestThePlannedTaskStartsWithTheHookOfItsNotes runs the planner and the brain's notes on each file together: the
// planner, which only reads, goes without hooks, and the agent that implements the task it made gets the hook.
func TestThePlannedTaskStartsWithTheHookOfItsNotes(t *testing.T) {
	src := source(t)
	state := t.TempDir()
	bin := filepath.Join(t.TempDir(), "claude")
	script := `#!/bin/sh
S="` + state + `"
n=$(( $(cat "$S/count" 2>/dev/null || echo 0) + 1 )); echo $n > "$S/count"
for a in "$@"; do if [ "$kamar_prev" = --settings ] && [ -f "$a" ]; then cat "$a"; echo; else printf '%s\n' "$a"; fi; kamar_prev=$a; done > "$S/args-$n"
` + takePrompt(`"$S/prompt-$n"`) + `
if grep -q "you turn the issue into its task" "$S/prompt-$n"; then
	printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"result":"planned","session_id":"plan-1","structured_output":{"verdict":"ready","why":"The README says hello only.","what":["Add a line to ` + "`README.md`" + `."],"done_when":[{"point":"README.md has the line","proof":"git show"}],"out":[],"decided":[],"questions":[],"done_in":""}}'
	exit 0
fi
echo "change $n" >> work.txt && git add work.txt && git commit --quiet -m "work $n"
printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"result":"Did it.","session_id":"impl-1","num_turns":1}'
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	f := Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: bin}, Kamar: "/opt/kamar/kamar",
		Identity: repo.Identity{Name: "Ada", Email: "ada@example.com"}}
	var heard string
	r, err := f.Run(t.Context(), Task{Source: src, Text: "Greet better\n\nThe README is too short.\n\nFixes ENG-1", Plan: true,
		Planned: func(text string) { heard = text }, Shelves: []string{"kamar"},
		Brain: map[string]string{"projects/kamar/readme-es-corto.md": "---\nname: readme-es-corto\ndescription: El README es corto a propósito\nkind: decision\n---\nNo lo alargues.\n"}})
	if err != nil || !r.Done() || !r.Plan.Ready() || len(r.Rounds) != 1 {
		t.Fatalf("report = %+v, %v", r, err)
	}
	read := func(name string) string {
		data, _ := os.ReadFile(filepath.Join(state, name))
		return promptText(data)
	}
	if p := read("prompt-1"); !strings.Contains(p, filepath.Join(f.Data, "plan-brain", r.ID)+": read what bears on the issue.") {
		t.Errorf("the planner was not told where the brain of its shelf is:\n%s", p)
	}
	if planner := read("args-1"); strings.Contains(planner, "task-notes") || !strings.Contains(planner, `"disableAllHooks":true`) {
		t.Errorf("the planner ran with the hook of the notes:\n%s", planner)
	}
	if planner := read("args-1"); !strings.Contains(planner, "--permission-mode\ndontAsk\n") || strings.Contains(planner, "--permission-prompt-tool") {
		t.Errorf("the planner may be asked for permissions:\n%s", planner)
	}
	impl := read("args-2")
	if !strings.Contains(impl, "'hook' 'task-notes'") || !strings.Contains(impl, "--include-hook-events") {
		t.Errorf("the agent of the planned task has no hook of the notes:\n%s", impl)
	}
	if !strings.Contains(read("prompt-2"), "**Done when**\n- README.md has the line. Proof: git show") || !strings.Contains(heard, "**Done when**") {
		t.Errorf("the agent did not start on the planned task:\n%s", read("prompt-2"))
	}
	if _, err := os.Stat(filepath.Join(TaskBrainDir(f.Data, r.ID), "projects", "kamar", "readme-es-corto.md")); err != nil {
		t.Errorf("the notes of the hook are not where it reads them: %v", err)
	}
}
