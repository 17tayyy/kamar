package strange

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
)

// late is how long after its time a digest is still worth writing, as when the machine slept through it.
const late = 12 * time.Hour

// Due reports whether a digest is due now, given when the last one of its name was made, zero for never, and when
// kamar started keeping its schedule, which stands in for the last one until there is one.
func Due(d config.Digest, last, started, now time.Time) bool {
	from := last
	if from.IsZero() {
		from = started
	}
	if d.Every != "" {
		every, err := time.ParseDuration(d.Every)
		return err == nil && !now.Before(from.Add(every))
	}
	slot := latestSlot(d, now)
	return !slot.IsZero() && slot.After(from) && now.Sub(slot) < late
}

// latestSlot is the latest time a digest written at a time of day was due, at or before now; zero when it has no
// day in the last week.
func latestSlot(d config.Digest, now time.Time) time.Time {
	at, err := time.Parse("15:04", d.At)
	if err != nil {
		return time.Time{}
	}
	for back := range 8 {
		day := now.AddDate(0, 0, -back)
		slot := time.Date(day.Year(), day.Month(), day.Day(), at.Hour(), at.Minute(), 0, 0, now.Location())
		if slot.After(now) {
			continue
		}
		if len(d.Days) == 0 || slices.ContainsFunc(d.Days, func(name string) bool {
			return strings.EqualFold(name, config.Weekdays[slot.Weekday()])
		}) {
			return slot
		}
	}
	return time.Time{}
}

// Window is where a digest starts telling from: the last one of its name, or, before any, a day back, or its
// interval back; never more than two weeks back.
func Window(d config.Digest, last, now time.Time) time.Time {
	from := last
	if from.IsZero() {
		from = now.Add(-24 * time.Hour)
		if every, err := time.ParseDuration(d.Every); err == nil && d.Every != "" {
			from = now.Add(-every)
		}
	}
	if earliest := now.AddDate(0, 0, -14); from.Before(earliest) {
		from = earliest
	}
	return from
}

// RunDigests writes the digests of kamar's settings as they come due, until ctx ends, checking every minute, so that
// one added or changed while it runs counts at once. A digest that fails is not tried again until its next time: its
// conversation says why.
func (s *Strange) RunDigests(ctx context.Context, every time.Duration, say func(string)) {
	if every <= 0 {
		every = time.Minute
	}
	started := s.clock()
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		for _, d := range s.Config.Get().Digests {
			if ctx.Err() != nil {
				return
			}
			last, err := s.Store.LastDigest(d.Name)
			if err != nil {
				say("digest " + d.Name + ": " + err.Error())
				continue
			}
			now := s.clock()
			if !Due(d, last, started, now) {
				continue
			}
			t, err := s.Digest(ctx, d.Name, d.Ask, Window(d, last, now), nil)
			switch {
			case err != nil && t.Conversation.ID != "":
				say(fmt.Sprintf("digest %s failed (kamar strange %s says why): %v", d.Name, t.Conversation.ID, err))
			case err != nil:
				say(fmt.Sprintf("digest %s failed: %v", d.Name, err))
			default:
				say(fmt.Sprintf("digest %s is ready: kamar strange %s", d.Name, t.Conversation.ID))
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
