package gates

import (
	"context"
	"os"
	"path/filepath"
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
