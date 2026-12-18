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

func TestRoomiestTakesTheAccountWithTheMostRoom(t *testing.T) {
	now := time.Now()
	l := Limits{FiveHour: 0.9, SevenDay: 0.9}
	week := func(used float64, resets time.Duration) agent.Usage {
		return agent.Usage{FiveHour: agent.Window{Utilization: 0.1, ResetsAt: now.Add(time.Hour)},
			SevenDay: agent.Window{Utilization: used, ResetsAt: now.Add(resets)}}
	}
	if got := l.Roomiest([]agent.Usage{week(0.76, 48*time.Hour), week(0.43, 20*time.Hour)}, now); got != 1 {
		t.Errorf("Roomiest = %d, want the one at 43%%", got)
	}
	if got := l.Roomiest([]agent.Usage{week(0.40, 48*time.Hour), week(0.43, 20*time.Hour)}, now); got != 1 {
		t.Errorf("Roomiest = %d, want the one that starts over first of two nearly equal", got)
	}
	if got := l.Roomiest([]agent.Usage{week(0.95, -time.Minute), week(0.50, 20*time.Hour)}, now); got != 0 {
		t.Errorf("Roomiest = %d, want the one whose week started over", got)
	}
	if got := l.Roomiest(nil, now); got != -1 {
		t.Errorf("Roomiest of none = %d", got)
	}
}
