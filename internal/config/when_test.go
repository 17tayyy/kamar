package config

import (
	"strings"
	"testing"
	"time"
	_ "time/tzdata"
)

func madrid(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestWhenNextKeepsTheTimeOfDayAcrossSummerTime(t *testing.T) {
	loc := madrid(t)
	monday := When{Kind: WhenWeek, Days: []string{"mon"}, At: "09:00"}
	for _, c := range []struct {
		name      string
		w         When
		last, now time.Time
		want      time.Time
	}{
		{"a week before summer time", monday, time.Time{}, time.Date(2030, 3, 23, 10, 0, 0, 0, loc), time.Date(2030, 3, 25, 8, 0, 0, 0, time.UTC)},
		{"a week across the change to summer time", monday, time.Time{}, time.Date(2030, 3, 30, 10, 0, 0, 0, loc), time.Date(2030, 4, 1, 7, 0, 0, 0, time.UTC)},
		{"a week across the change back", monday, time.Time{}, time.Date(2030, 10, 26, 10, 0, 0, 0, loc), time.Date(2030, 10, 28, 8, 0, 0, 0, time.UTC)},
		{"on its own day, before its time", monday, time.Time{}, time.Date(2030, 3, 25, 8, 59, 0, 0, loc), time.Date(2030, 3, 25, 8, 0, 0, 0, time.UTC)},
		{"on its own day, at its time", monday, time.Time{}, time.Date(2030, 3, 25, 9, 0, 0, 0, loc), time.Date(2030, 4, 1, 7, 0, 0, 0, time.UTC)},
		{"a time the clock skips", When{Kind: WhenWeek, Days: []string{"sun"}, At: "02:30"}, time.Time{}, time.Date(2030, 3, 30, 12, 0, 0, 0, loc), time.Date(2030, 3, 31, 1, 30, 0, 0, time.UTC)},
		{"every day across the change", When{Kind: WhenEvery, Every: "1d"}, time.Date(2030, 3, 30, 9, 0, 0, 0, loc), time.Date(2030, 3, 30, 12, 0, 0, 0, loc), time.Date(2030, 3, 31, 7, 0, 0, 0, time.UTC)},
		{"every 24 hours across the change", When{Kind: WhenEvery, Every: "24h"}, time.Date(2030, 3, 30, 9, 0, 0, 0, loc), time.Date(2030, 3, 30, 12, 0, 0, 0, loc), time.Date(2030, 3, 31, 8, 0, 0, 0, time.UTC)},
		{"every 6 hours keeps its pace after missing some", When{Kind: WhenEvery, Every: "6h"}, time.Date(2030, 3, 1, 0, 0, 0, 0, time.UTC), time.Date(2030, 3, 2, 13, 0, 0, 0, time.UTC), time.Date(2030, 3, 2, 18, 0, 0, 0, time.UTC)},
		{"every 2 days keeps its pace after missing some", When{Kind: WhenEvery, Every: "2d"}, time.Date(2030, 3, 1, 9, 0, 0, 0, loc), time.Date(2030, 3, 10, 12, 0, 0, 0, loc), time.Date(2030, 3, 11, 8, 0, 0, 0, time.UTC)},
		{"every so often, from now the first time", When{Kind: WhenEvery, Every: "3h"}, time.Time{}, time.Date(2030, 3, 1, 10, 0, 0, 0, time.UTC), time.Date(2030, 3, 1, 13, 0, 0, 0, time.UTC)},
		{"a day of the month", When{Kind: WhenMonth, Day: 1, At: "09:00"}, time.Time{}, time.Date(2030, 3, 15, 0, 0, 0, 0, loc), time.Date(2030, 4, 1, 7, 0, 0, 0, time.UTC)},
		{"a day past the month's last", When{Kind: WhenMonth, Day: 31, At: "09:00"}, time.Time{}, time.Date(2030, 2, 1, 0, 0, 0, 0, loc), time.Date(2030, 2, 28, 8, 0, 0, 0, time.UTC)},
	} {
		got, err := c.w.Next(c.last, c.now, loc)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !got.Equal(c.want) {
			t.Errorf("%s: next %v, want %v", c.name, got.UTC(), c.want)
		}
	}
}

func TestWhenCheck(t *testing.T) {
	for w, want := range map[*When]string{
		{Kind: "daily"}:               "say week",
		{Kind: WhenWeek, At: "09:00"}: "days of the week",
		{Kind: WhenWeek, Days: []string{"monday"}, At: "09:00"}: "mon, tue",
		{Kind: WhenWeek, Days: []string{"mon"}, At: "9am"}:      "09:00",
		{Kind: WhenMonth, Day: 32, At: "09:00"}:                 "1 to 31",
		{Kind: WhenEvery, Every: "90m"}:                         "6h or 2d",
		{Kind: WhenEvery, Every: "0d"}:                          "6h or 2d",
	} {
		if err := w.Check(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %v, want %q", *w, err, want)
		}
	}
	for _, w := range []When{{Kind: WhenWeek, Days: []string{"Mon", "fri"}, At: "18:00"}, {Kind: WhenMonth, Day: 1, At: "00:00"}, {Kind: WhenEvery, Every: "2d"}} {
		if err := w.Check(); err != nil {
			t.Errorf("%+v: %v", w, err)
		}
	}
}
