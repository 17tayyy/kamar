package factory

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/repo"
)

// alwaysFails is a setup that fails each time, saying secret, and how many times it ran.
func alwaysFails(t *testing.T) (setup string, runs func() int) {
	t.Helper()
	count := filepath.Join(t.TempDir(), "runs")
	return `echo run >> "` + count + `" && echo "terraform: not found, with $API_KEY" && exit 127`, func() int {
		data, _ := os.ReadFile(count)
		return strings.Count(string(data), "run")
	}
}

// age has the failures of rr's setup be d older.
func age(t *testing.T, f Factory, rr ReadyRepo, d time.Duration) {
	t.Helper()
	sf := f.setupFailedOf(rr)
	sf.Since, sf.At = sf.Since.Add(-d), sf.At.Add(-d)
	if err := sf.save(failedFile(f.Data, rr)); err != nil {
		t.Fatal(err)
	}
}

func TestASetupThatAlwaysFailsIsToldOnceAndNotTriedWithEachNewBase(t *testing.T) {
	f, src := readyRepo(t)
	setup, runs := alwaysFails(t)
	rr := ReadyRepo{Source: src, Setup: setup, Secrets: map[string]string{"API_KEY": "sk-secret-value"}}
	var told []SetupReport
	keep := func() {
		t.Helper()
		f.KeepReady(context.Background(), []ReadyRepo{rr}, func(_ context.Context, r SetupReport) error {
			told = append(told, r)
			return nil
		}, func(line string) { t.Log(line) })
	}
	keep()
	keep()
	if runs() != 1 || len(told) != 0 {
		t.Fatalf("on the same commit it ran %d times and told %+v", runs(), told)
	}
	age(t, f, rr, 40*time.Minute)
	keep()
	if runs() != 2 {
		t.Fatalf("40 minutes later it ran %d times in all", runs())
	}
	age(t, f, rr, 40*time.Minute)
	commitTo(t, src, "README.md", "a new base\n")
	keep()
	if runs() != 3 || len(told) != 1 || told[0].OK || told[0].Times != 3 || told[0].Source != src || !strings.Contains(told[0].Why, "terraform: not found") {
		t.Fatalf("after %d failures over an hour it told %+v", runs(), told)
	}
	if strings.Contains(told[0].Why, "sk-secret-value") {
		t.Errorf("it told a secret: %s", told[0].Why)
	}

	// With the alert up, no new base has it run, nor a kamar that starts again, which only has what is on disk.
	rr.Stopped = true
	for _, text := range []string{"one more\n", "and another\n"} {
		commitTo(t, src, "README.md", text)
		age(t, f, rr, 2*time.Hour)
		keep()
	}
	if runs() != 3 || len(told) != 1 {
		t.Fatalf("with its alert up it ran %d times and told %+v", runs(), told)
	}

	// The user tries it again: it runs at once, and counts from the start.
	rr.Stopped = false
	keep()
	if runs() != 4 || len(told) != 1 || f.setupFailedOf(rr).Times != 1 {
		t.Errorf("tried again it ran %d times, told %+v and counts %d", runs(), told, f.setupFailedOf(rr).Times)
	}
}

func TestChangingASetupThatStoppedTriesItAndClearsItsAlertWhenItGoesWell(t *testing.T) {
	f, src := readyRepo(t)
	broken, _ := alwaysFails(t)
	rr := ReadyRepo{Source: src, Setup: broken, Stopped: true}
	var told []SetupReport
	keep := func() {
		t.Helper()
		f.KeepReady(context.Background(), []ReadyRepo{rr}, func(_ context.Context, r SetupReport) error {
			told = append(told, r)
			return nil
		}, func(line string) { t.Log(line) })
	}
	keep()
	if len(told) != 1 || told[0].OK || told[0].Times != 1 {
		t.Fatalf("a changed setup that fails with its alert up told %+v", told)
	}
	fixed, runs := readySetup(t)
	rr.Setup = fixed
	ends := taskStarts()
	keep()
	ends()
	if len(told) != 1 {
		t.Fatalf("before it ran it told %+v", told)
	}
	keep()
	if runs() != 1 || len(told) != 2 || !told[1].OK || len(readyNow(t, f)) != 1 {
		t.Errorf("the setup fixed ran %d times and told %+v", runs(), told)
	}
	f.PruneReady(context.Background(), nil)
	if left, _ := filepath.Glob(filepath.Join(f.Data, "ready", repo.Name(src)+"-*")); len(left) != 0 {
		t.Errorf("a repository kamar left keeps %v", left)
	}
}
