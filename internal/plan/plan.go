// Package plan says when kamar should wait for the Claude plan's usage windows to start over.
package plan

import (
	"fmt"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
)

// NextRead is the flag of kamar's store that says when kamar reads the plan's usage again while the queue waits for
// the plan; empty while it does not.
const NextRead = "usage_next_read"

// Limits is the share of each usage window at which kamar starts no new agent until the window starts over; 0 never
// waits.
type Limits struct {
	FiveHour float64
	SevenDay float64
}

// Wait says until when kamar should wait, and why, given the plan's latest usage; zero while it need not.
func (l Limits) Wait(u agent.Usage, now time.Time) (time.Time, string) {
	for _, c := range []struct {
		name  string
		limit float64
		win   agent.Window
	}{{"the five-hour window", l.FiveHour, u.FiveHour}, {"the week", l.SevenDay, u.SevenDay}} {
		if c.limit > 0 && c.win.Utilization >= c.limit && now.Before(c.win.ResetsAt) {
			return c.win.ResetsAt, fmt.Sprintf("the plan is at %.0f%% of %s", 100*c.win.Utilization, c.name)
		}
	}
	return time.Time{}, ""
}
