package plan

import (
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
)

func TestWait(t *testing.T) {
	now := time.Now()
	reset := now.Add(time.Hour)
	l := Limits{FiveHour: 0.9, SevenDay: 0.9}
	if until, why := l.Wait(agent.Usage{FiveHour: agent.Window{Utilization: 0.95, ResetsAt: reset}}, now); !until.Equal(reset) || !strings.Contains(why, "95% of the five-hour window") {
		t.Errorf("Wait = %v, %q", until, why)
	}
	if until, _ := l.Wait(agent.Usage{SevenDay: agent.Window{Utilization: 0.95, ResetsAt: now.Add(-time.Minute)}}, now); !until.IsZero() {
		t.Error("kamar waits for a window that started over")
	}
	if until, _ := (Limits{}).Wait(agent.Usage{FiveHour: agent.Window{Utilization: 1, ResetsAt: reset}}, now); !until.IsZero() {
		t.Error("limits of 0 wait")
	}
}
