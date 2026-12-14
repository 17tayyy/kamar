package factory

import (
	"fmt"
	"strconv"
	"time"
)

// budgetLine is the line that tells a run of a task how long it has: the time it is cut after and when that is, on
// this computer's clock, and its turns when they are bounded, with what to do about it. A run the line is for is one
// of implementing, fixing, minors, answers and going on, of the trial, the reviewer or the planner; any other gets
// nothing. The limit and the end are those of the context that cuts the run, so the line says what cuts it.
func budgetLine(phase string, limit time.Duration, until time.Time, turns int) string {
	var what string
	switch phase {
	case "implement", "verify":
		what = "Plan your work around it: commit each part as soon as it works, so that what works is committed before the run is cut, and leave out what you cannot finish in it rather than start it."
	case "review", "plan":
		what = "Plan your reading around it, and give your verdict before the run is cut."
	default:
		return ""
	}
	cut := fmt.Sprintf("%s, until %s on this computer's clock", spell(limit), clock(until))
	if turns > 0 {
		cut += " or " + strconv.Itoa(turns) + " turns, whichever comes first"
	}
	return "\nThis run is cut after " + cut + ". " + what + "\n"
}

// spell is a run's limit as a person says it, such as 30 minutes or 1 hour 30 minutes.
func spell(d time.Duration) string {
	if d <= 0 || d%time.Minute != 0 {
		return d.Round(time.Second).String()
	}
	h, m := int(d/time.Hour), int(d%time.Hour/time.Minute)
	plural := func(n int, unit string) string {
		if n == 1 {
			return "1 " + unit
		}
		return strconv.Itoa(n) + " " + unit + "s"
	}
	switch {
	case h == 0:
		return plural(m, "minute")
	case m == 0:
		return plural(h, "hour")
	}
	return plural(h, "hour") + " " + plural(m, "minute")
}

// clock is the time a run ends at, on this computer's clock and in its zone: the hour and its minutes, and the day
// when it is not today's.
func clock(t time.Time) string {
	t, now := t.Local(), time.Now()
	if t.YearDay() != now.YearDay() || t.Year() != now.Year() {
		return t.Format("15:04 MST on Mon 2 Jan")
	}
	return t.Format("15:04 MST")
}
