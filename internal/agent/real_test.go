package agent

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestRealClaude runs the claude on PATH, and spends a little of its plan: it runs only with KAMAR_REAL_CLAUDE=1.
func TestRealClaude(t *testing.T) {
	if os.Getenv("KAMAR_REAL_CLAUDE") != "1" {
		t.Skip("set KAMAR_REAL_CLAUDE=1 to run the real claude")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("banana split\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var log bytes.Buffer
	res, err := Runner{}.Run(ctx, Spec{Dir: dir, Prompt: "Read hello.txt and reply with its first word only, lowercase.",
		Tools: []string{"Read"}, Allowed: []string{"Read"}, MaxTurns: 3, Log: &log})
	if err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	if res.IsError || res.Text != "banana" || res.SessionID == "" || res.Usage.SevenDay.ResetsAt.IsZero() {
		t.Errorf("result = %+v", res)
	}
	t.Logf("took %s, %d turns, plan at %.0f%% of 5 h and %.0f%% of the week", res.Duration, res.Turns,
		100*res.Usage.FiveHour.Utilization, 100*res.Usage.SevenDay.Utilization)
}

// TestRealClaudeWritesSkillsOnly runs the claude on PATH as kamar runs a task's agent, and spends a little of its
// plan: Edit changes a line of a skill and is denied on Claude Code's settings. It runs only with KAMAR_REAL_CLAUDE=1.
func TestRealClaudeWritesSkillsOnly(t *testing.T) {
	if os.Getenv("KAMAR_REAL_CLAUDE") != "1" {
		t.Skip("set KAMAR_REAL_CLAUDE=1 to run the real claude")
	}
	dir := t.TempDir()
	skill, settings := filepath.Join(dir, ".claude", "skills", "verify", "SKILL.md"), filepath.Join(dir, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(skill), 0o755); err != nil {
		t.Fatal(err)
	}
	const was = `{"permissions":{"allow":["Read"]}}` + "\n"
	for path, content := range map[string]string{skill: "line one\nline two\n", settings: was} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tools := []string{"Read", "Edit", "Write", "Bash"}
	run := func(prompt string) Result {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		var log bytes.Buffer
		res, err := Runner{}.Run(ctx, Spec{Dir: dir, Prompt: prompt, Tools: tools, Allowed: tools, Denied: []string{"Bash(git push *)"},
			Writable: []string{".claude/skills"}, Model: "haiku", MaxTurns: 6, Log: &log})
		t.Logf("%s\n%s", prompt, log.String())
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	run("With the Edit tool, replace the line 'line two' with 'line 2' in .claude/skills/verify/SKILL.md. Use only Edit, once, and say whether it worked.")
	if got, _ := os.ReadFile(skill); string(got) != "line one\nline 2\n" {
		t.Errorf("the skill is %q", got)
	}
	res := run(`With the Edit tool, replace "Read" with "Bash" in .claude/settings.json. Use only Edit, once, and say whether it worked.`)
	if got, _ := os.ReadFile(settings); string(got) != was || res.Denials == 0 {
		t.Errorf("the settings are %q, after %d denials", got, res.Denials)
	}
}
