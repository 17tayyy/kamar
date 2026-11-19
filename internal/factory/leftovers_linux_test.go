//go:build linux

package factory

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestWhatATrialLeftRunningStopsButTheUsersClaude(t *testing.T) {
	dir := t.TempDir()
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("no sleep")
	}
	// A script, not a link to sleep: where sleep is a multicall coreutils, as in Ubuntu 26.04, a link named claude
	// refuses to run.
	claude := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(claude, []byte("#!/bin/sh\nwhile true; do sleep 0.05; done\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	start := func(bin string) (*exec.Cmd, chan struct{}) {
		cmd := exec.Command(bin, "30")
		cmd.Dir = filepath.Join(dir)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() { cmd.Wait(); close(done) }()
		return cmd, done
	}
	server, serverDone := start(sleep)
	user, userDone := start(claude)
	defer server.Process.Kill()
	defer user.Process.Kill()
	time.Sleep(200 * time.Millisecond)
	stopProcessesIn(dir, false)
	select {
	case <-serverDone:
	case <-time.After(5 * time.Second):
		t.Error("what the agent left running still runs")
	}
	select {
	case <-userDone:
		t.Errorf("the user's Claude Code was stopped: %v (pid %d)", user.ProcessState, user.Process.Pid)
	default:
	}
}

func TestWhatACutRoundLeftStopsWithItsAgentButTheUsersClaude(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nwhile true; do sleep 0.05; done\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	start := func(args ...string) (*exec.Cmd, chan struct{}) {
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() { cmd.Wait(); close(done) }()
		return cmd, done
	}
	agent, agentDone := start("-p", "--output-format", "stream-json")
	user, userDone := start("--resume", "s1")
	defer agent.Process.Kill()
	defer user.Process.Kill()
	time.Sleep(200 * time.Millisecond)
	if stopProcessesIn(dir, false); func() bool {
		select {
		case <-agentDone:
			return true
		default:
			return false
		}
	}() {
		t.Fatal("after a round that ended, its agent's Claude Code was stopped")
	}
	if err := stopCutRound(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	select {
	case <-agentDone:
	case <-time.After(5 * time.Second):
		t.Error("the agent of the cut round still runs")
	}
	select {
	case <-userDone:
		t.Error("the user's Claude Code was stopped")
	default:
	}
}

func TestWhatTheUsersClaudeRunsGoesOnWhenACutRoundStops(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nsleep 30\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	start := func(args ...string) (*exec.Cmd, chan struct{}) {
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() { cmd.Wait(); close(done) }()
		return cmd, done
	}
	agent, agentDone := start("-p")
	user, userDone := start("--resume", "s1")
	defer agent.Process.Kill()
	defer user.Process.Kill()
	time.Sleep(200 * time.Millisecond)
	if err := stopCutRound(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	select {
	case <-agentDone:
	case <-time.After(5 * time.Second):
		t.Error("the agent of the cut round still runs")
	}
	select {
	case <-userDone:
		t.Error("what the user's Claude Code ran was stopped, and so it ended")
	default:
	}
}
