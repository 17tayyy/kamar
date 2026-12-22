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

// DefaultPause is the percent of each window of the plan at which kamar serve starts no new task, unless told otherwise.
const DefaultPause = 90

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

// Even is how close the room of two accounts is for Roomiest to take them as equal.
const Even = 0.05

// Room is how much of the plan of u is left before kamar waits for it, the least of its two windows, and when that
// window starts over. A window whose reset is past is unused; a limit of 0 counts as the whole window.
func (l Limits) Room(u agent.Usage, now time.Time) (float64, time.Time) {
	room, resets := 2.0, time.Time{}
	for _, c := range []struct {
		limit float64
		win   agent.Window
	}{{l.FiveHour, u.FiveHour}, {l.SevenDay, u.SevenDay}} {
		limit, used := c.limit, c.win.Utilization
		if limit <= 0 {
			limit = 1
		}
		if !now.Before(c.win.ResetsAt) {
			used = 0
		}
		if left := limit - used; left < room {
			room, resets = left, c.win.ResetsAt
		}
	}
	return room, resets
}

// Roomiest is which of us has the most room before kamar waits for its plan, -1 when there are none. Those within Even
// of the most count as equal, and of them it is the one whose tightest window starts over first.
func (l Limits) Roomiest(us []agent.Usage, now time.Time) int {
	best := -1
	rooms := make([]float64, len(us))
	resets := make([]time.Time, len(us))
	most := -2.0
	for i, u := range us {
		rooms[i], resets[i] = l.Room(u, now)
		most = max(most, rooms[i])
	}
	for i := range us {
		if rooms[i] < most-Even {
			continue
		}
		if best < 0 || sooner(resets[i], resets[best]) {
			best = i
		}
	}
	return best
}

// sooner says a starts over before b; a time not known is never sooner.
func sooner(a, b time.Time) bool {
	switch {
	case a.IsZero():
		return false
	case b.IsZero():
		return true
	}
	return a.Before(b)
}
