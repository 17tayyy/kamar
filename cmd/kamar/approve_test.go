package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestApproveIsTheUsersCall(t *testing.T) {
	run := func() error {
		cmd := newRootCmd()
		cmd.SetIn(&bytes.Buffer{})
		cmd.SetOut(&bytes.Buffer{})
		cmd.SetErr(&bytes.Buffer{})
		cmd.SetArgs([]string{"approve", "BCDF-GHJK"})
		return cmd.Execute()
	}
	t.Setenv("AI_AGENT", "")
	t.Setenv("CLAUDECODE", "1")
	if err := run(); err == nil || !strings.Contains(err.Error(), "the user's call") || !strings.Contains(err.Error(), "kamar approve BCDF-GHJK") {
		t.Errorf("under an agent: %v", err)
	}
	t.Setenv("CLAUDECODE", "")
	if err := run(); err == nil || !strings.Contains(err.Error(), "in a terminal") {
		t.Errorf("without a terminal: %v", err)
	}
}
