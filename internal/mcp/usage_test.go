package mcp

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/store"
)

// TestTheStatusTellsNoPlanWhileTheTasksPayByUse has a subscription at its limit, which holds no task that goes with an
// API key.
func TestTheStatusTellsNoPlanWhileTheTasksPayByUse(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Now()
	if err := st.SetUsageAt(agent.Usage{Status: "allowed", FiveHour: agent.Window{Utilization: 0.95, ResetsAt: now.Add(time.Hour)}}, now); err != nil {
		t.Fatal(err)
	}
	s := &Server{Store: st, Config: config.Fixed(config.Config{}), Pause: func() plan.Limits { return plan.Limits{FiveHour: 0.9, SevenDay: 0.9} }}
	held := func() *planView {
		var v struct{ Plan *planView }
		callOK(t, s, "status", `{}`, &v)
		return v.Plan
	}
	if p := held(); p == nil || p.HeldUntil == nil {
		t.Errorf("with the subscription: %+v", p)
	}
	s.Usage = func() (agent.Usage, time.Time, error) { return agent.Usage{}, now, nil }
	if p := held(); p != nil {
		t.Errorf("with an API key: %+v", p)
	}
}
