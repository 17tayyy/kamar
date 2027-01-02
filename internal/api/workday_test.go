package api

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/store"
)

// inZone has kamar in a time zone, which it gives.
func (k *kit) inZone(name string) *time.Location {
	k.t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		k.t.Fatal(err)
	}
	if err := k.s.Config.Update(func(c *config.Config) error { c.Strange.Zone = name; return nil }); err != nil {
		k.t.Fatal(err)
	}
	return loc
}

// What ended at 6:59 is of the day before and what ended at 7:00 of its own, on every page, also as the clocks change: in
// Madrid they go forward on 2026-03-29 and back on 2026-10-25, both a Sunday.
func TestADayGoesFromSevenToSevenOnEveryPage(t *testing.T) {
	for _, day := range []string{"2026-12-22", "2026-03-29", "2026-03-30", "2026-10-25", "2026-10-26"} {
		t.Run(day, func(t *testing.T) {
			k := setupPerformance(t)
			loc := k.inZone("Europe/Madrid")
			date, _ := time.Parse(time.DateOnly, day)
			before := date.AddDate(0, 0, -1).Format(time.DateOnly)
			at := func(hour, minute int) time.Time {
				return time.Date(date.Year(), date.Month(), date.Day(), hour, minute, 0, 0, loc)
			}
			k.endedWork("00000001", store.Done, at(6, 59), goodRound(1), nil)
			k.endedWork("00000002", store.Done, at(7, 0), goodRound(1), nil)
			k.closed("acme/web", 3, "", "ann", "main", at(6, 59))
			k.closed("acme/web", 4, "", "ann", "main", at(7, 0))
			for id, when := range map[string]time.Time{"00000005": at(6, 59), "00000006": at(7, 0)} {
				k.addRaw(id, store.Running, "", at(5, 0), nil)
				k.exec(`INSERT INTO task_replies (task, after, by, at) VALUES (?, ?, ?, ?)`, id, store.Waiting, store.ByUser, when.UTC().Format(time.RFC3339))
			}
			k.at(at(12, 0))

			want := map[string]string{before: "pull:acme/web#3=production task:00000001=done", day: "pull:acme/web#4=production task:00000002=done"}
			got := map[string]string{}
			for _, d := range k.history("").Days {
				got[d.Day] = keysOf([]historyDay{d})
			}
			if !maps.Equal(got, want) {
				t.Errorf("the history has %v, not %v", got, want)
			}
			for d, keys := range want {
				if got := keysOf(k.history("?day=" + d).Days); got != keys {
					t.Errorf("%s alone has %s, not %s", d, got, keys)
				}
			}

			var month historyCalendar
			if code, body := k.do("GET", "/api/history/calendar?from="+before+"&to="+day, ""); code != http.StatusOK || json.Unmarshal([]byte(body), &month) != nil {
				t.Fatalf("the calendar = %d %s", code, body)
			}
			if len(month.Days) != 2 || month.First != before || month.Days[0].Day != before || month.Days[0].Works != 2 || month.Days[1].Day != day || month.Days[1].Works != 2 {
				t.Errorf("the calendar has %+v", month)
			}

			pulls := k.prs("")
			if pulls.Today != day || len(pulls.Days) != 2 || pulls.Days[0].Day != day || pulls.Days[0].Rows[0].Number != 4 || pulls.Days[1].Day != before || pulls.Days[1].Rows[0].Number != 3 {
				t.Errorf("on %s the pull requests go in %+v", pulls.Today, pulls.Days)
			}

			board := k.board("")
			if got := endedOf(board.Ended); got != "Do number 2:done, Pull 4:production" || board.EndedYesterday != 2 {
				t.Errorf("on the board today ended %s, and yesterday %d", got, board.EndedYesterday)
			}
			if got := titles(board.Resolved, func(r boardResolved) string { return r.Title }); got != "Do number 6, Pull 4" {
				t.Errorf("the inbox says that the user settled today %s", got)
			}

			weeks := map[string]int{}
			for _, w := range k.performance("").Weeks {
				if w.Untouched.Of > 0 {
					weeks[w.Week] = w.Untouched.Of
				}
			}
			wantWeeks := map[string]int{}
			for _, d := range []time.Time{date, date.AddDate(0, 0, -1)} {
				wantWeeks[mondayOf(d).Format(time.DateOnly)]++
			}
			if !maps.Equal(weeks, wantWeeks) {
				t.Errorf("the weeks count %v, not %v", weeks, wantWeeks)
			}
		})
	}
}

func TestInTheNightTodayIsTheDayThatBeganInTheMorning(t *testing.T) {
	k := setupHistory(t)
	loc := k.inZone("Europe/Madrid")
	at := func(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 0, 0, 0, loc) }
	k.ended("00000001", store.Done, at(22, 9), nil)
	k.ended("00000002", store.Done, at(22, 23), nil)
	k.ended("00000003", store.Done, at(23, 1), nil)
	k.ended("00000004", store.Done, at(21, 20), nil)

	k.at(at(23, 2))
	v := k.history("")
	if today := v.Recent[historyRecent-1]; today.Day != "2026-12-22" || today.Works != 3 {
		t.Errorf("at two in the night today is %+v", today)
	}
	// They go in the order they came, those of the night the last.
	if got := keysOf(v.Days[:1]); got != "task:00000003=done task:00000002=done task:00000001=done" {
		t.Errorf("the day has %s", got)
	}
	if b := k.board(""); endedOf(b.Ended) != "Do number 3:done, Do number 2:done, Do number 1:done" || b.EndedYesterday != 1 {
		t.Errorf("the board has %s, and %d of yesterday", endedOf(b.Ended), b.EndedYesterday)
	}
	if day := k.prs("").Today; day != "2026-12-22" {
		t.Errorf("for the pull requests it is %s", day)
	}
	if w := k.frame().Workday; w.Starts != 7 || w.Zone != "Europe/Madrid" {
		t.Errorf("the app is told that a day starts at %+v", w)
	}
	// Today is not over, and what it was about cannot be asked for.
	k.dayWriter(func(factory.DayInput) (factory.DayText, error) { return factory.DayText{Summary: "It went well."}, nil })
	if code, _ := k.do("POST", "/api/history/text", `{"day":"2026-12-22"}`); code != http.StatusConflict {
		t.Errorf("asking for the text of today = %d", code)
	}

	k.at(at(23, 7))
	if b := k.board(""); len(b.Ended) != 0 || b.EndedYesterday != 3 {
		t.Errorf("at seven the board has %s, and %d of yesterday", endedOf(b.Ended), b.EndedYesterday)
	}

	// The 28th is a Monday, whose week has not begun.
	k.at(at(28, 2))
	if now := k.performance("").Now; now != "2026-12-21" {
		t.Errorf("in the night of Sunday the week is that of %s", now)
	}
	k.at(at(28, 7))
	if now := k.performance("").Now; now != "2026-12-28" {
		t.Errorf("on Monday at seven the week is that of %s", now)
	}
}

func TestTheAppsHearAtSevenThatItIsAnotherDay(t *testing.T) {
	k := setupHistory(t)
	loc := k.inZone("Europe/Madrid")
	at := func(hour, minute int) time.Time { return time.Date(2026, 12, 23, hour, minute, 0, 0, loc) }
	next := k.openStream("/api/events")
	next(func(e Event) bool { return e.Type == "hello" })
	k.at(at(0, 1))
	was := k.s.hearBoard("")
	next(func(e Event) bool { return e.Type == "board" })
	k.at(at(6, 59))
	if now := k.s.hearBoard(was); now != was {
		t.Errorf("before seven the board moved from %s to %s", was, now)
	}
	k.at(at(7, 0))
	k.s.hearBoard(was)
	next(func(e Event) bool { return e.Type == "changed" })
}

func TestTheTextOfADayIsWrittenAtHalfPastSeven(t *testing.T) {
	k := setupHistory(t)
	loc := k.inZone("Europe/Madrid")
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, loc) }
	k.ended("00000001", store.Done, at(21, 9, 0), nil)
	k.ended("00000002", store.Done, at(22, 3, 20), nil)
	k.ended("00000003", store.Done, at(22, 7, 10), nil)
	asked := k.dayWriter(func(factory.DayInput) (factory.DayText, error) { return factory.DayText{Summary: "It went well."}, nil })
	k.at(at(22, 7, 29))
	if k.due(); len(*asked) != 0 {
		t.Fatalf("at 7:29 it was written of %+v", *asked)
	}
	k.at(at(22, 7, 30))
	k.due()
	if len(*asked) != 1 || (*asked)[0].Day != "2026-12-21" {
		t.Fatalf("at 7:30 it was written of %+v", *asked)
	}
	var keys []string
	for _, w := range (*asked)[0].Works {
		keys = append(keys, w.Key)
	}
	if got := strings.Join(keys, " "); got != "task:00000002 task:00000001" {
		t.Errorf("its agent was told of %s", got)
	}
}

// fromBefore has kamar go on with the database of one whose days went from midnight to midnight, which an agent wrote of
// each at 0:40 of the next: internal/api/testdata/days-from-midnight.db.gz, as that kamar left it.
func (k *kit) fromBefore() {
	k.t.Helper()
	f, err := os.Open(filepath.Join("testdata", "days-from-midnight.db.gz"))
	if err != nil {
		k.t.Fatal(err)
	}
	defer f.Close()
	in, err := gzip.NewReader(f)
	if err != nil {
		k.t.Fatal(err)
	}
	data, err := io.ReadAll(in)
	if err != nil {
		k.t.Fatal(err)
	}
	path := filepath.Join(k.t.TempDir(), "kamar.db")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		k.t.Fatal(err)
	}
	st, err := store.Open(path)
	if err != nil {
		k.t.Fatal(err)
	}
	k.t.Cleanup(func() { st.Close() })
	k.s.Store, k.s.Tools.Store, k.s.Strange.Store = st, st, st
	k.pair()
}

func TestWhatWasWrittenOfAWorkGoesWithItToItsDay(t *testing.T) {
	k := setupHistory(t)
	loc := k.inZone("Europe/Madrid")
	k.fromBefore()
	k.at(time.Date(2026, 12, 22, 12, 0, 0, 0, loc))
	asked := k.dayWriter(func(factory.DayInput) (factory.DayText, error) { return factory.DayText{Summary: "Anew."}, nil })
	k.due()
	k.due()
	if len(*asked) != 0 {
		t.Errorf("an agent was asked again for %+v", *asked)
	}

	type told struct{ Day, Title, Says, Topic string }
	got := map[string]told{}
	about := map[string]string{}
	for _, d := range k.history("").Days {
		if d.Text == nil {
			t.Errorf("nothing is written of %s", d.Day)
			continue
		}
		about[d.Day] = d.About + ": " + d.Text.Summary
		for _, r := range d.Rows {
			of := told{Day: d.Day, Title: r.titled(), Says: r.Gist}
			for _, topic := range d.Text.Topics {
				if slices.Contains(topic.Rows, r.Key) {
					of.Topic += topic.Name
				}
			}
			got[r.Key] = of
		}
		names := map[string]bool{}
		for _, topic := range d.Text.Topics {
			if names[topic.Name] {
				t.Errorf("%s has the topic %s twice", d.Day, topic.Name)
			}
			names[topic.Name] = true
		}
	}
	want := map[string]told{
		"task:00000003": {"2026-12-20", "Title of Plurals", "Sentence of Plurals.", "Search"},
		"task:00000001": {"2026-12-21", "Title of Accents", "Sentence of Accents.", "Search"},
		// These ended on the 21st before seven.
		"task:00000002":   {"2026-12-20", "Title of Invoices", "Sentence of Invoices.", "Billing"},
		"pull:acme/web#5": {"2026-12-20", "Title of Pull 5", "Sentence of Pull 5.", "Prices"},
		"task:00000006":   {"2026-12-20", "Title of Typos", "Sentence of Typos.", "Search"},
		// And this one on the 22nd, which nobody had written of: its day was, and does not name it.
		"task:00000004": {"2026-12-21", "Of the last night", "", ""},
	}
	if !maps.Equal(got, want) {
		t.Errorf("the works are\n%+v\nnot\n%+v", got, want)
	}
	if want := map[string]string{"2026-12-20": "About 2026-12-20: What was done on 2026-12-20.", "2026-12-21": "About 2026-12-21: What was done on 2026-12-21."}; !maps.Equal(about, want) {
		t.Errorf("the days say %v, not %v", about, want)
	}
	for _, d := range k.prs("").Days {
		if r := d.Rows[0]; d.Day != "2026-12-20" || r.Short != "Title of Pull 5" || r.Summary != "Sentence of Pull 5." {
			t.Errorf("among the pull requests, on %s it goes by %q and %q", d.Day, r.Short, r.Summary)
		}
	}
}
