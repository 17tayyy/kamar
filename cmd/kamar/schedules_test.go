package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScheduledTasksFromTheCommandLine(t *testing.T) {
	t.Setenv("KAMAR_DATA", t.TempDir())
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	os.MkdirAll(filepath.Join(cfg, "kamar"), 0o700)
	yaml := "repos:\n  - source: https://github.com/acme/api\nstrange:\n  zone: UTC\n"
	if err := os.WriteFile(filepath.Join(cfg, "kamar", "kamar.yaml"), []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := execute(t, "schedules", "--local"); err != nil || !strings.Contains(out, "no scheduled tasks yet") {
		t.Fatalf("schedules with none = %q, %v", out, err)
	}
	if _, err := execute(t, "schedule", "add", "--local", "--name", "Review", "--repo", "api", "--task", "Review production"); err == nil || !strings.Contains(err.Error(), "--weekly") {
		t.Fatalf("add without when: %v", err)
	}
	out, err := execute(t, "schedule", "add", "--local", "--name", "Review", "--repo", "api", "--task", "Review production", "--weekly", "mon,thu", "--at", "09:00", "--ask")
	if err != nil || !strings.Contains(out, "Review  [on] acme/api, every mon, thu at 09:00, in UTC; asks for your OK") || !strings.Contains(out, "next: ") {
		t.Fatalf("add = %q, %v", out, err)
	}
	if out, err = execute(t, "schedule", "edit", "--local", "review", "--every", "6h", "--auto"); err != nil || !strings.Contains(out, "every 6 hours") || !strings.Contains(out, "starts on its own") {
		t.Fatalf("edit = %q, %v", out, err)
	}
	if out, err = execute(t, "schedule", "off", "--local", "Review"); err != nil || !strings.Contains(out, "[off]") {
		t.Fatalf("off = %q, %v", out, err)
	}
	if out, err = execute(t, "schedule", "run", "--local", "Review"); err != nil || !strings.Contains(out, "(run by hand): task ") || !strings.Contains(out, "backlog") {
		t.Fatalf("run = %q, %v", out, err)
	}
	if out, err = execute(t, "schedule", "run", "--local", "Review"); err != nil || !strings.Contains(out, "no task: its task before") {
		t.Fatalf("run again = %q, %v", out, err)
	}
	if out, err = execute(t, "schedule", "show", "--local", "Review"); err != nil || strings.Count(out, "(run by hand)") != 2 {
		t.Fatalf("show = %q, %v", out, err)
	}
	if out, err = execute(t, "schedules", "--local"); err != nil || !strings.Contains(out, "last: ") {
		t.Fatalf("schedules = %q, %v", out, err)
	}
	if out, err = execute(t, "schedule", "rm", "--local", "Review"); err != nil || out != "removed\n" {
		t.Fatalf("rm = %q, %v", out, err)
	}
}

func TestAScheduledTaskOfReportFromTheCommandLine(t *testing.T) {
	t.Setenv("KAMAR_DATA", t.TempDir())
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	os.MkdirAll(filepath.Join(cfg, "kamar"), 0o700)
	yaml := "repos:\n  - source: https://github.com/acme/api\nstrange:\n  zone: UTC\n"
	if err := os.WriteFile(filepath.Join(cfg, "kamar", "kamar.yaml"), []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := execute(t, "schedule", "add", "--local", "--name", "Review", "--repo", "api", "--task", "Review production", "--every", "1d", "--report")
	if err != nil || !strings.Contains(out, "ends with a report") {
		t.Fatalf("add = %q, %v", out, err)
	}
	if out, err = execute(t, "schedule", "edit", "--local", "Review", "--report=false"); err != nil || strings.Contains(out, "ends with a report") {
		t.Fatalf("edit = %q, %v", out, err)
	}
}
