package api

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/store"
)

// The server spends a small run on the plan's usage when it cannot read /usage, until that raises its alert.
func TestTheServerThatCannotReadItsPlanRaisesItsAlertAndSpendsNoMore(t *testing.T) {
	k := setup(t)
	k.s.UsageStreak = &store.Streak{Times: 3}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	bin := filepath.Join(home, "claude")
	if err := os.WriteFile(bin, []byte(`#!/bin/sh
read -r prompt
echo "$prompt" >> "$(dirname "$0")/asked"
[ "$prompt" = /usage ] || echo '{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","rateLimitType":"five_hour","utilization":0.5}}'
echo '{"type":"result","subtype":"success","result":"You have used a little of your plan.","total_cost_usd":0.01}'
`), 0o700); err != nil {
		t.Fatal(err)
	}
	spent := func() int {
		data, _ := os.ReadFile(filepath.Join(home, "asked"))
		return strings.Count(string(data), "ok\n")
	}
	read := func() error {
		_, _, err := k.s.ReadUsage(t.Context(), agent.Runner{Binary: bin}, filepath.Join(home, "usage"))
		return err
	}
	for range 2 {
		if err := read(); err != nil || k.s.UsageBlind() {
			t.Fatalf("a reading that fell back: %v, its alert up: %v", err, k.s.UsageBlind())
		}
	}
	if err := read(); !errors.Is(err, agent.ErrNoUsage) || !k.s.UsageBlind() || spent() != 2 {
		t.Fatalf("the third reading: %v, its alert up: %v, %d runs spent", err, k.s.UsageBlind(), spent())
	}
	all, _ := k.s.Store.Alerts()
	if len(all) != 1 || all[0].Kind != store.AlertPlanUsage || all[0].Machine != "" || all[0].Name != "~/.claude" || all[0].Times != 3 ||
		all[0].Why != "You have used a little of your plan." {
		t.Errorf("the alert: %+v", all)
	}

	// A reading that goes well clears it, as an account signed out does.
	known := signedIn("~/.claude", "ada@example.com", used(0.1, time.Hour))
	if err := k.s.KeepAccount("", account.Report{Accounts: &account.Accounts{Tasks: "~/.claude", Known: []account.Known{known}}}); err != nil {
		t.Fatal(err)
	}
	if k.s.UsageBlind() {
		t.Error("its usage was read, and its alert is still up")
	}
}

// Claude Code may not say whose an account is for once, as on a busy computer: that is no reason to take its alert away.
func TestAnAccountKamarCouldNotIdentifyForOnceKeepsItsAlert(t *testing.T) {
	k := setup(t)
	k.s.UsageStreak = &store.Streak{Times: 1}
	const folder = "~/.claude-work"
	tell := func(known ...account.Known) {
		t.Helper()
		if err := k.s.KeepAccount("desk", account.Report{Accounts: &account.Accounts{Tasks: "~/.claude", Known: known}}); err != nil {
			t.Fatal(err)
		}
	}
	up := func() bool {
		t.Helper()
		stopped, err := k.s.UsageStopped("desk")
		if err != nil {
			t.Fatal(err)
		}
		return slices.Contains(stopped, folder)
	}
	raise := func() {
		t.Helper()
		if stopped, err := k.s.UsageUnread("desk", folder, "Your plan is fine."); err != nil || !stopped {
			t.Fatalf("its alert: %v, %v", stopped, err)
		}
	}
	raise()
	tell(signedIn(folder, "work@example.com", nil))
	tell(account.Known{Folder: folder, Problem: "asking Claude Code whose account it is: signal: killed"})
	if !up() {
		t.Error("its alert went as Claude Code did not say whose it is")
	}
	for name, known := range map[string][]account.Known{
		"signed out":      {{Folder: folder}},
		"gone from there": {},
		"read":            {signedIn(folder, "work@example.com", used(0.1, time.Hour))},
	} {
		raise()
		if tell(known...); up() {
			t.Errorf("its account is %s, and its alert is still up", name)
		}
	}
}
