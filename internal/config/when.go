package config

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// When is how often something kamar does on its own comes due: each week on some days at a time of day (WhenWeek),
// each month on a day at a time of day (WhenMonth), or every so many hours or days (WhenEvery), as 6h or 2d. Times of
// day are in the user's time zone, the one Strange.Zone names.
type When struct {
	Kind  string   `yaml:"kind" json:"kind"`
	Days  []string `yaml:"days,omitempty" json:"days,omitempty"`
	Day   int      `yaml:"day,omitempty" json:"day,omitempty"`
	At    string   `yaml:"at,omitempty" json:"at,omitempty"`
	Every string   `yaml:"every,omitempty" json:"every,omitempty"`
}

// The kinds of When.
const (
	WhenWeek  = "week"
	WhenMonth = "month"
	WhenEvery = "every"
)

// Check says what is wrong with a When, if anything.
func (w When) Check() error {
	switch w.Kind {
	case WhenWeek:
		if len(w.Days) == 0 {
			return fmt.Errorf("give it the days of the week, as %s", strings.Join(Weekdays, ", "))
		}
		if err := checkDays(w.Days); err != nil {
			return err
		}
		return checkAt(w.At)
	case WhenMonth:
		if w.Day < 1 || w.Day > 31 {
			return fmt.Errorf("day %d: give a day of the month from 1 to 31; one past a month's last day comes due on its last", w.Day)
		}
		return checkAt(w.At)
	case WhenEvery:
		_, err := w.interval()
		return err
	}
	return fmt.Errorf("when %q: say %s, %s or %s", w.Kind, WhenWeek, WhenMonth, WhenEvery)
}

func checkAt(at string) error {
	if _, err := time.Parse("15:04", at); err != nil {
		return fmt.Errorf("at %q: write a time of day as 09:00", at)
	}
	return nil
}

func checkDays(days []string) error {
	for _, day := range days {
		if !slices.Contains(Weekdays, strings.ToLower(day)) {
			return fmt.Errorf("day %q: write days as %s", day, strings.Join(Weekdays, ", "))
		}
	}
	return nil
}

// interval is how many hours or days apart Every says, with days true for days.
type interval struct {
	n    int
	days bool
}

func (w When) interval() (interval, error) {
	s := strings.ToLower(strings.TrimSpace(w.Every))
	bad := fmt.Errorf("every %q: write a number of hours or days, such as 6h or 2d", w.Every)
	if len(s) < 2 {
		return interval{}, bad
	}
	n, err := strconv.Atoi(s[:len(s)-1])
	if err != nil || n < 1 {
		return interval{}, bad
	}
	switch s[len(s)-1] {
	case 'h':
		return interval{n: n}, nil
	case 'd':
		return interval{n: n, days: true}, nil
	}
	return interval{}, bad
}

// Interval is how long apart a When that comes every so often comes, a day being 24 hours; the others say an error.
func (w When) Interval() (time.Duration, error) {
	if w.Kind != WhenEvery {
		return 0, fmt.Errorf("%s comes at a time of day", w)
	}
	iv, err := w.interval()
	if iv.days {
		iv.n *= 24
	}
	return time.Duration(iv.n) * time.Hour, err
}

// Next is the first time after now that w comes due, in loc. For one that comes every so often it counts from last,
// the time it was due before, keeping its pace; from now when last is zero. A day of the month past a month's last day
// comes due on its last, and a time of day the clock skips when it moves forward, on the time it reads then.
func (w When) Next(last, now time.Time, loc *time.Location) (time.Time, error) {
	if err := w.Check(); err != nil {
		return time.Time{}, err
	}
	if loc == nil {
		loc = time.Local
	}
	local := now.In(loc)
	at, _ := time.Parse("15:04", w.At)
	switch w.Kind {
	case WhenWeek:
		for d := range 8 {
			day := time.Date(local.Year(), local.Month(), local.Day()+d, at.Hour(), at.Minute(), 0, 0, loc)
			if day.After(now) && slices.ContainsFunc(w.Days, func(name string) bool { return strings.EqualFold(name, Weekdays[day.Weekday()]) }) {
				return day, nil
			}
		}
	case WhenMonth:
		for m := range 3 {
			first := time.Date(local.Year(), local.Month()+time.Month(m), 1, 0, 0, 0, 0, loc)
			last := first.AddDate(0, 1, -1).Day()
			day := time.Date(first.Year(), first.Month(), min(w.Day, last), at.Hour(), at.Minute(), 0, 0, loc)
			if day.After(now) {
				return day, nil
			}
		}
	case WhenEvery:
		iv, _ := w.interval()
		if last.IsZero() || last.After(now) {
			last = now
			if iv.days {
				return last.In(loc).AddDate(0, 0, iv.n), nil
			}
			return last.Add(time.Duration(iv.n) * time.Hour), nil
		}
		if !iv.days {
			step := time.Duration(iv.n) * time.Hour
			return last.Add((now.Sub(last)/step + 1) * step), nil
		}
		next := last.In(loc)
		if skip := int(now.Sub(next).Hours()/24) / iv.n; skip > 1 {
			next = next.AddDate(0, 0, (skip-1)*iv.n)
		}
		for !next.After(now) {
			next = next.AddDate(0, 0, iv.n)
		}
		return next, nil
	}
	return time.Time{}, errors.New("it never comes due")
}

// String says when w comes due, in English.
func (w When) String() string {
	switch w.Kind {
	case WhenWeek:
		return "every " + strings.Join(w.Days, ", ") + " at " + w.At
	case WhenMonth:
		return fmt.Sprintf("on day %d of each month at %s", w.Day, w.At)
	case WhenEvery:
		if iv, err := w.interval(); err == nil {
			unit := map[bool]string{true: "day", false: "hour"}[iv.days]
			if iv.n == 1 {
				return "every " + unit
			}
			return fmt.Sprintf("every %d %ss", iv.n, unit)
		}
	}
	return w.Kind
}

// Location is the user's time zone, as Strange.Zone names it, or the server's.
func (c Config) Location() *time.Location {
	if z := c.Strange.Zone; z != "" {
		if loc, err := time.LoadLocation(z); err == nil {
			return loc
		}
	}
	return time.Local
}
