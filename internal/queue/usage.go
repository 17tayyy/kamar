package queue

import (
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
)

// KeepUsageEvery is how often, at most, the plan's usage that running agents report as they go is kept, for the
// queue, status and the web not to judge by one read when a task last ended.
const KeepUsageEvery = time.Minute

// usageKeeper keeps the plan's usage the rate_limit_events of running agents report, at most once every
// KeepUsageEvery, whatever many tasks run.
type usageKeeper struct {
	now  func() time.Time
	mu   sync.Mutex
	kept time.Time
}

func newUsageKeeper(now func() time.Time) *usageKeeper {
	if now == nil {
		now = time.Now
	}
	return &usageKeeper{now: now}
}

// event keeps the usage e reports into rec, when it is one and the last kept is old enough.
func (k *usageKeeper) event(rec Record, e agent.Event) {
	u, ok := agent.UsageOf(e)
	if !ok {
		return
	}
	k.mu.Lock()
	now := k.now()
	if !k.kept.IsZero() && now.Sub(k.kept) < KeepUsageEvery {
		k.mu.Unlock()
		return
	}
	k.kept = now
	k.mu.Unlock()
	// The store stamps it with the keeper's clock; a computer that runs the task for kamar's server sends it, and the
	// server stamps it when it arrives.
	if at, ok := rec.(interface {
		SetUsageAt(agent.Usage, time.Time) error
	}); ok {
		_ = at.SetUsageAt(u, now)
		return
	}
	_ = rec.SetUsage(u)
}
