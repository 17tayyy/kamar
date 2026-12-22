package remote

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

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
