package factory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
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
	if _, why := readPlan(agent.Result{Subtype: "error_max_turns", IsError: true}); why != "the planner stopped: error_max_turns" {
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

func TestThePlannedTaskKeepsTheLineThatLinksItsIssue(t *testing.T) {
	p := &Plan{Issue: "Fix it\n\nIt is broken.\n\nFixes ENG-1", Verdict: PlanReady, Text: "Fix it\n\n**Why**\nx"}
	if got := planned(p); got != "Fix it\n\n**Why**\nx\n\nFixes ENG-1" {
		t.Errorf("planned = %q", got)
	}
	p.Issue = "Fix it"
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
	if !r.NeedsHuman || !strings.HasPrefix(r.Why, "the planner") || len(r.Rounds) != 0 || r.Plan == nil || r.Plan.Invalid == "" {
		t.Fatalf("report = %+v", r)
	}
}
