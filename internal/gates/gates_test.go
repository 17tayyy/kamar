package gates

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestGatesReportEachOutcome(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "marker"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDECODE", "1")
	out := Run(context.Background(), dir, []Gate{
		{Name: "here", Command: "test -f marker && echo found"},
		{Name: "fails", Command: "echo broken >&2; exit 4"},
		{Name: "slow", Command: "sleep 30"},
		{Name: "env", Command: "env"},
	}, time.Second)
	if len(out) != 4 {
		t.Fatalf("outcomes = %+v", out)
	}
	if !out[0].OK || out[0].ExitCode != 0 || out[0].Output != "found" {
		t.Errorf("a passing gate: %+v", out[0])
	}
	if out[1].OK || out[1].ExitCode != 4 || out[1].Output != "broken" {
		t.Errorf("a failing gate: %+v", out[1])
	}
	if out[2].OK || !out[2].TimedOut || out[2].Duration > 5*time.Second {
		t.Errorf("a gate past its time: %+v", out[2])
	}
	if strings.Contains(out[3].Output, "CLAUDECODE") {
		t.Errorf("a gate sees the variables of the session that started kamar:\n%s", out[3].Output)
	}
	if Passed(out) || !Passed(out[:1]) {
		t.Error("Passed is wrong")
	}
}

func TestParseGates(t *testing.T) {
	gs := Parse([]string{"test=go test ./...", "go vet ./...", "a=b=c"})
	if gs[0].Name != "test" || gs[0].Command != "go test ./..." || gs[1].Name != "go" || gs[1].Command != "go vet ./..." || gs[2].Name != "a" || gs[2].Command != "b=c" {
		t.Errorf("parseGates = %+v", gs)
	}
}

func TestParseGatesWithPaths(t *testing.T) {
	gs := Parse([]string{"back[backend/**, integrations/**]=make test", "web[]=pnpm test", `[ -f x ] && echo "a=b"`})
	if gs[0].Name != "back" || gs[0].Command != "make test" || !slices.Equal(gs[0].Paths, []string{"backend/**", "integrations/**"}) {
		t.Errorf("a gate with paths = %+v", gs[0])
	}
	if gs[1].Name != "web" || gs[1].Paths != nil {
		t.Errorf("a gate with no paths in its brackets = %+v", gs[1])
	}
	if gs[2].Name != "[" || gs[2].Command != `[ -f x ] && echo "a=b"` || gs[2].Paths != nil {
		t.Errorf("a bare command with brackets = %+v", gs[2])
	}
}

func TestTheFilesAGateChecks(t *testing.T) {
	for _, c := range []struct {
		glob, file string
		want       bool
	}{
		{"backend/**", "backend/app/x.py", true},
		{"backend/**", "backend", false},
		{"backend/**", "frontend/src/a.ts", false},
		{"backend/**", "backend-old/a.py", false},
		{"backend", "backend/app/x.py", true},
		{"backend/", "backend/app/x.py", true},
		{"**/*.py", "backend/app/x.py", true},
		{"**/*.py", "x.py", true},
		{"*.py", "backend/x.py", false},
		{"web/*/a.ts", "web/src/a.ts", true},
		{"web/**/a.ts", "web/a.ts", true},
		{"pyproject.toml", "pyproject.toml", true},
	} {
		if got := Match(c.glob, c.file); got != c.want {
			t.Errorf("Match(%q, %q) = %v", c.glob, c.file, got)
		}
	}
	g := Gate{Name: "back", Paths: []string{"backend/**"}}
	if g.Touched([]string{"frontend/a.ts"}) || !g.Touched([]string{"frontend/a.ts", "backend/app/x.py"}) || !(Gate{}).Touched(nil) {
		t.Error("Touched is wrong")
	}
}

func TestTheKillsOfAGatesScopeLeaveItsOutput(t *testing.T) {
	for _, c := range []struct {
		in, out string
		kills   int
	}{
		{"ok\n\nkamar-oom-kills 0\n", "ok", 0},
		{"Killed\n\nkamar-oom-kills 2\n", "Killed", 2},
		{"\nkamar-oom-kills \n", "", 0},
		{"says kamar-oom-kills 3", "says kamar-oom-kills 3", 0},
	} {
		if out, kills := cutKills(c.in); out != c.out || kills != c.kills {
			t.Errorf("cutKills(%q) = %q, %d", c.in, out, kills)
		}
	}
}
