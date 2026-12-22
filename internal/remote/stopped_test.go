package remote

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

func TestASetupThatAlwaysFailsOnAComputerRaisesItsAlertAndStops(t *testing.T) {
	s, st, url, token := server(t)
	src := t.TempDir()
	git(t, src, "init", "--quiet", "--initial-branch=main")
	commit := func(text string) {
		os.WriteFile(filepath.Join(src, "README.md"), []byte(text), 0o644)
		git(t, src, "add", ".")
		git(t, src, "commit", "--quiet", "-m", "change")
	}
	commit("one\n")
	ran := filepath.Join(t.TempDir(), "ran")
	runs := func() int {
		data, _ := os.ReadFile(ran)
		return strings.Count(string(data), "ran")
	}
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: src, Setup: `echo ran >> "` + ran + `"; echo "terraform: not found"; exit 127`}}})
	data := t.TempDir()
	if _, err := repo.Sync(context.Background(), src, repo.CloneDir(data, src), ""); err != nil {
		t.Fatal(err)
	}
	w := &Worker{Client: Client{Server: url, Token: token}, Machine: "desk", Slots: 1, Wait: 100 * time.Millisecond,
		ReadyEvery: 20 * time.Millisecond, Say: func(line string) { t.Log(line) }, Exec: queue.Exec{Factory: factory.Factory{Data: data}}}
	run := func() (stop func()) {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- w.Run(ctx) }()
		return func() { cancel(); <-done }
	}
	stop := run()
	waitFor(t, "the first failure", func() bool {
		files, _ := filepath.Glob(filepath.Join(data, "ready", "*.failed"))
		return len(files) == 1
	})
	stop()
	// Two failures by now, the first of them hours ago.
	files, _ := filepath.Glob(filepath.Join(data, "ready", "*.failed"))
	raw, _ := os.ReadFile(files[0])
	var kept map[string]any
	if err := json.Unmarshal(raw, &kept); err != nil {
		t.Fatal(err)
	}
	kept["times"], kept["since"], kept["at"] = 2, time.Now().Add(-2*time.Hour), time.Now().Add(-time.Hour)
	raw, _ = json.Marshal(kept)
	os.WriteFile(files[0], raw, 0o600)

	stop = run()
	defer func() { stop() }()
	var a store.Alert
	waitFor(t, "the alert", func() bool {
		all, _ := st.Alerts()
		if len(all) == 1 {
			a = all[0]
		}
		return len(all) == 1
	})
	if a.Kind != store.AlertSetup || a.Machine != "desk" || a.Source != src || a.Fix != "setup" || a.Times != 3 || !strings.Contains(a.Why, "terraform: not found") {
		t.Errorf("the alert: %+v", a)
	}
	had := runs()
	commit("two\n")
	time.Sleep(500 * time.Millisecond)
	if runs() != had {
		t.Errorf("with its alert up the setup ran again on a new base: %d times, not %d", runs(), had)
	}
	if _, err := st.ClearAlert(a.Key); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the setup tried again once the user says", func() bool { return runs() == had+1 })
	if err := s.Config.Update(func(c *config.Config) error { c.Repos = nil; return nil }); err != nil {
		t.Fatal(err)
	}
	st.RaiseAlert(a)
	waitFor(t, "the alert of a repository kamar left gone", func() bool { all, _ := st.Alerts(); return len(all) == 0 })
}

func TestAComputerThatCannotReadItsPlanRaisesItsAlertAndStopsAsking(t *testing.T) {
	s, st, url, token := server(t)
	s.UsageStreak = &store.Streak{Times: 2}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	os.Mkdir(filepath.Join(home, ".claude"), 0o700)
	bin := filepath.Join(home, "claude")
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(home, name), []byte(text), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write("version", "2.1.400 (Claude Code)")
	write("says", "You have used a little of your plan.")
	write("claude", `#!/bin/sh
here=$(dirname "$0")
case "$1" in
auth) echo '{"loggedIn": true, "email": "ada@example.com", "subscriptionType": "max"}' ;;
--version) cat "$here/version" ;;
*) read -r _; echo asked >> "$here/asked"; printf '{"type":"result","subtype":"success","result":"%s"}\n' "$(cat "$here/says")" ;;
esac
`)
	asked := func() int {
		data, _ := os.ReadFile(filepath.Join(home, "asked"))
		return strings.Count(string(data), "asked")
	}
	client := Client{Server: url, Token: token}
	if _, err := client.Claim(t.Context(), Ask{Machine: "desk", Slots: 1}); err != nil {
		t.Fatal(err)
	}
	k := &account.Keeper{Bin: bin, Data: t.TempDir(), Every: 10 * time.Millisecond, Look: 5 * time.Millisecond, Say: func(line string) { t.Log(line) }}
	k.Tell = func(ctx context.Context, r account.Report) error {
		stopped, err := client.TellAccount(ctx, r)
		if err == nil {
			k.StopReading(stopped)
		}
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); k.Run(ctx) }()
	defer func() { cancel(); <-done }()

	up := func() (a store.Alert) {
		if all, _ := st.Alerts(); len(all) == 1 {
			a = all[0]
		}
		return a
	}
	waitFor(t, "the alert", func() bool { return up().Key != "" })
	if a := up(); a.Kind != store.AlertPlanUsage || a.Machine != "desk" || a.Name != "~/.claude" || a.Fix != "claude" || a.Times != 2 ||
		a.Why != "You have used a little of your plan." {
		t.Errorf("the alert: %+v", a)
	}
	if n := asked(); n != 2 {
		t.Errorf("asked %d times until its alert was up", n)
	}
	time.Sleep(300 * time.Millisecond)
	if n := asked(); n != 2 {
		t.Errorf("with its alert up it was asked %d times", n)
	}
	st.ClearAlert(up().Key)
	waitFor(t, "asking again once the user says", func() bool { return asked() >= 4 && up().Key != "" })
	// Another Claude Code may say it well: it is asked again, and its alert goes.
	write("says", `Current session: 5% used\nCurrent week (all models): 9% used`)
	time.Sleep(100 * time.Millisecond)
	if up().Key == "" {
		t.Errorf("the alert went with no reason to ask again")
	}
	write("version", "2.1.401 (Claude Code)")
	waitFor(t, "the alert gone with another Claude Code", func() bool { return up().Key == "" })
}
