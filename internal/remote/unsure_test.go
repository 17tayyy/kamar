package remote

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/store"
)

// TestAComputerTakesNoTaskWhileKamarReadsItsAccount has the worker ask for no task until it knows whether its Claude
// account can run any, though the server hears of it meanwhile.
func TestAComputerTakesNoTaskWhileKamarReadsItsAccount(t *testing.T) {
	_, st, url, token := server(t)
	task, _ := st.Add(store.Task{Source: t.TempDir(), Text: "x", Machine: "desk"})
	var unsure atomic.Bool
	unsure.Store(true)
	w := &Worker{Client: Client{Server: url, Token: token}, Machine: "desk", Slots: 1, Wait: 100 * time.Millisecond,
		DrainEvery: 20 * time.Millisecond, Unsure: unsure.Load, Exec: queue.Exec{Factory: factory.Factory{Data: t.TempDir()}}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	defer func() {
		cancel()
		<-done
	}()
	waitFor(t, "the computer known", func() bool { ms, _ := st.Machines(); return len(ms) == 1 && ms[0].Slots == 1 })
	time.Sleep(200 * time.Millisecond)
	if got, _ := st.Get(task.ID); got.State != store.Queued {
		t.Fatalf("the computer took a task it may not run: %s", got.State)
	}
	unsure.Store(false)
	waitFor(t, "the task taken", func() bool { got, _ := st.Get(task.ID); return got.State != store.Queued })
}

// TestATaskRunsWithTheAccountChosenJustBefore has the user choose another account for a computer from another process,
// which does not wake it: a task that starts before the computer asks for its accounts again goes with the new one, and
// brings its key when it is paid by use.
func TestATaskRunsWithTheAccountChosenJustBefore(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Cleanup(func() { account.UsePaid(nil) })
	s, st, url, token := server(t)
	src := t.TempDir()
	git(t, src, "init", "--quiet", "--initial-branch=main")
	git(t, src, "commit", "--quiet", "--allow-empty", "-m", "init")
	work := "~/.claude-work"
	s.Config = config.Fixed(config.Config{ClaudeAccounts: []account.Paid{
		{Folder: work, Kind: account.APIKey, Secrets: map[string]string{account.AnthropicKey: "sk-desk-1"}}}})
	if err := st.SetTasksFolder("desk", &work); err != nil {
		t.Fatal(err)
	}
	task, _ := st.Add(store.Task{Source: src, Text: "x", Machine: "desk"})
	dir := t.TempDir()
	settled := filepath.Join(dir, "settled")
	bin := filepath.Join(dir, "claude")
	os.WriteFile(bin, []byte("#!/bin/sh\ncase \" $* \" in *\" --input-format stream-json \"*) IFS= read -r line ;; *) cat > /dev/null ;; esac\ncp '"+settled+"' '"+dir+"/ran-with'\n"+
		`echo '{"type":"result","subtype":"success","is_error":false,"result":"Done.","session_id":"s1","num_turns":1}'`+"\n"), 0o755)
	w := &Worker{Client: Client{Server: url, Token: token}, Machine: "desk", Slots: 1, Wait: 100 * time.Millisecond,
		SettleTasks: func(folder *string) {
			if folder != nil {
				os.WriteFile(settled, []byte(*folder), 0o600)
			}
		},
		Exec: queue.Exec{Factory: factory.Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: bin}}}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	defer func() {
		cancel()
		<-done
	}()
	waitFor(t, "the task over", func() bool {
		got, _ := st.Get(task.ID)
		return got.State != store.Queued && got.State != store.Running
	})
	if got, _ := os.ReadFile(filepath.Join(dir, "ran-with")); string(got) != work {
		t.Errorf("the task ran with %q", got)
	}
	if hides := account.Hide(nil); !slices.Contains(slices.Collect(maps.Values(hides)), "sk-desk-1") {
		t.Error("the computer did not get the key of the account the task runs with")
	}
}
