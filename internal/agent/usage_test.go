package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// What Claude Code 2.1.327 says to /usage under -p, cut short.
const usageText = "You are currently using your subscription to power your Claude Code usage\n\n" +
	"Current session: 5% used · resets Nov 25, 2:29pm (Europe/Madrid)\n" +
	"Current week (all models): 92% used · resets Nov 28, 2am (Europe/Madrid)\n" +
	"Current week (Fable): 0% used · resets Nov 28, 2am (Europe/Madrid)\n\nWhat's contributing to your usage?\n" +
	"Last 24h · 4459 requests · 105 sessions\n  80%  Start fresh when you switch tasks · run /clear\n"

func TestUsageIsReadFromWhatSlashUsageSays(t *testing.T) {
	madrid, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Skip(err)
	}
	now := time.Date(2026, 11, 25, 11, 0, 0, 0, madrid)
	u, ok := parseUsage(usageText, now)
	if !ok {
		t.Fatal("the usage was not read")
	}
	if u.Status != "allowed" || u.FiveHour.Utilization != 0.05 || u.SevenDay.Utilization != 0.92 {
		t.Errorf("usage = %+v", u)
	}
	if want := time.Date(2026, 11, 25, 14, 29, 0, 0, madrid); !u.FiveHour.ResetsAt.Equal(want) {
		t.Errorf("the session resets at %s, not %s", u.FiveHour.ResetsAt, want)
	}
	if want := time.Date(2026, 11, 28, 2, 0, 0, 0, madrid); !u.SevenDay.ResetsAt.Equal(want) {
		t.Errorf("the week resets at %s, not %s", u.SevenDay.ResetsAt, want)
	}
	// Late in December, a reset early in January is of the next year.
	if u, _ := parseUsage(strings.ReplaceAll(usageText, "Nov 28", "Jan 2"), time.Date(2026, 12, 30, 9, 0, 0, 0, madrid)); u.SevenDay.ResetsAt.Year() != 2027 {
		t.Errorf("a reset in January read as %s", u.SevenDay.ResetsAt)
	}
	// Claude Code 2.1.347 says how far into each window it is before when it resets.
	later := "Current session: 6% used · 3h 46m of 5h · resets Dec 18, 9:20pm (Europe/Madrid)\n" +
		"Current week (all models): 48% used · day 7 of 7 · resets Dec 19, 2am (Europe/Madrid)\n" +
		"Current week (Fable): 0% used · resets Dec 19, 2am (Europe/Madrid)\n"
	u, ok = parseUsage(later, time.Date(2026, 12, 18, 19, 0, 0, 0, madrid))
	if !ok || u.FiveHour.Utilization != 0.06 || u.SevenDay.Utilization != 0.48 {
		t.Fatalf("what Claude Code 2.1.347 says read as %+v, %v", u, ok)
	}
	if want := time.Date(2026, 12, 18, 21, 20, 0, 0, madrid); !u.FiveHour.ResetsAt.Equal(want) {
		t.Errorf("the session resets at %s, not %s", u.FiveHour.ResetsAt, want)
	}
	if want := time.Date(2026, 12, 19, 2, 0, 0, 0, madrid); !u.SevenDay.ResetsAt.Equal(want) {
		t.Errorf("the week resets at %s, not %s", u.SevenDay.ResetsAt, want)
	}
	if _, ok := parseUsage("Current session: 5% used\n", now); ok {
		t.Error("a text without the week read as the usage")
	}
	if _, ok := parseUsage("Usage is not available for API key users.", now); ok {
		t.Error("a text without the usage read as the usage")
	}
}

// usageClaude writes a claude that answers /usage with what usage.json beside it holds, and anything else with a rate
// limit event, noting each prompt in prompts beside it.
func usageClaude(t *testing.T, usage string) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "claude")
	script := `#!/bin/sh
here=$(dirname "$0")
in=$(cat)
echo "$in $*" >> "$here/prompts"
if [ "$in" = "/usage" ]; then cat "$here/usage.json"; exit 0; fi
echo '{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","unifiedWindows":{"five_hour":{"utilization":0.3,"resetsAt":4102444800},"seven_day":{"utilization":0.4,"resetsAt":4102444800}}}}'
echo '{"type":"result","subtype":"success","result":"ok","total_cost_usd":0.0012,"usage":{"input_tokens":9,"output_tokens":1}}'
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "usage.json"), []byte(usage+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return bin
}

func TestReadUsageAsksSlashUsageFirst(t *testing.T) {
	bin := usageClaude(t, `{"type":"result","subtype":"success","result":"Current session: 10% used · resets 4pm (UTC)\nCurrent week (all models): 50% used · resets Dec 1, 9am (UTC)","total_cost_usd":0}`)
	dir := filepath.Join(t.TempDir(), "usage")
	u, res, err := Runner{Binary: bin}.ReadUsage(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if u.FiveHour.Utilization != 0.1 || u.SevenDay.Utilization != 0.5 || res.CostUSD != 0 {
		t.Errorf("usage = %+v, cost %v", u, res.CostUSD)
	}
	prompts, _ := os.ReadFile(filepath.Join(filepath.Dir(bin), "prompts"))
	if lines := strings.Split(strings.TrimSpace(string(prompts)), "\n"); len(lines) != 1 ||
		!strings.Contains(lines[0], "--setting-sources user") || !strings.Contains(lines[0], "disableAllHooks") ||
		!strings.Contains(lines[0], "--no-session-persistence") {
		t.Errorf("claude was run with: %q", prompts)
	}
}

func TestReadUsageFallsBackToARateLimitEvent(t *testing.T) {
	bin := usageClaude(t, `{"type":"result","subtype":"success","result":"Something Claude Code says now instead.","total_cost_usd":0}`)
	u, res, err := Runner{Binary: bin}.ReadUsage(context.Background(), filepath.Join(t.TempDir(), "usage"))
	if err != nil {
		t.Fatal(err)
	}
	if u.FiveHour.Utilization != 0.3 || u.SevenDay.Utilization != 0.4 || res.CostUSD != 0.0012 {
		t.Errorf("usage = %+v, cost %v", u, res.CostUSD)
	}
	prompts, _ := os.ReadFile(filepath.Join(filepath.Dir(bin), "prompts"))
	if lines := strings.Split(strings.TrimSpace(string(prompts)), "\n"); len(lines) != 2 || !strings.Contains(lines[1], "--model haiku") ||
		!strings.Contains(lines[1], "--max-turns 1") || !strings.Contains(lines[1], `--tools  `) {
		t.Errorf("claude was run with: %q", prompts)
	}
}

func TestReadUsageWithoutAnyUsageFails(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "claude")
	os.WriteFile(bin, []byte("#!/bin/sh\ncat >/dev/null\necho '{\"type\":\"result\",\"subtype\":\"success\",\"result\":\"no\"}'\n"), 0o755)
	if _, _, err := (Runner{Binary: bin}).ReadUsage(context.Background(), filepath.Join(dir, "usage")); !errors.Is(err, ErrNoUsage) {
		t.Errorf("err = %v", err)
	}
}

// TestABareClaudeDoesNotReadThePlan has claude -p answer /usage as Claude Code 2.1.354 did with --bare: that is told apart from a
// text kamar cannot read, and no run that spends is made to find out more.
func TestABareClaudeDoesNotReadThePlan(t *testing.T) {
	real, err := filepath.Abs(filepath.Join("testdata", "usage-bare.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	bin, dir := fakeClaude(t, `echo run >> "$(dirname "$0")/runs"
cat "`+real+`"`)
	if _, _, err := (Runner{Binary: bin}).ReadUsage(context.Background(), filepath.Join(dir, "usage")); !errors.Is(err, ErrNotThePlan) {
		t.Errorf("err = %v, want ErrNotThePlan", err)
	}
	if runs := strings.Count(read(t, filepath.Join(dir, "runs")), "run"); runs != 1 {
		t.Errorf("kamar ran claude %d times", runs)
	}
}
