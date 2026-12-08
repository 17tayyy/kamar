package watch

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
)

// push puts a new commit on #8, someone else's pull request, which GitHub says moved at the world's clock.
func (w *world) push(t *testing.T, at time.Time, file string) {
	t.Helper()
	git(t, w.src, "switch", "--quiet", "b8")
	w.head8 = commit(t, w.src, file)
	git(t, w.src, "update-ref", "refs/pull/8/head", w.head8)
	git(t, w.src, "switch", "--quiet", "main")
	w.updated = at
	if err := w.watcher.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// briefedAt lists the commits of #8 the briefer was run on, by the prompts the fake claude kept.
func (w *world) briefedAt(heads []string) []string {
	var out []string
	for _, h := range heads {
		if _, err := os.Stat(filepath.Join(w.prompts, h[:7])); err == nil {
			out = append(out, h)
		}
	}
	return out
}

// yesterday is that hour of the day before today, in UTC: before the pull requests the world says moved now, as
// GitHub would have them, and far enough from midnight for a test's hours to stay in one day.
func yesterday(hour int) time.Time {
	return time.Now().UTC().Truncate(24 * time.Hour).Add(-24*time.Hour + time.Duration(hour)*time.Hour)
}

func TestTenPushesInARowGetOneBrief(t *testing.T) {
	w := newWorld(t)
	clock := yesterday(10)
	w.watcher.now = func() time.Time { return clock }
	w.watcher.Config = config.Fixed(config.Config{Strange: config.Strange{Zone: "UTC"}, Repos: []config.Repo{{Source: w.src}}})
	ctx := context.Background()
	w.updated = clock.Add(-time.Minute)
	if err := w.watcher.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := w.watcher.BriefNext(ctx, 10); err != nil || n != 2 {
		t.Fatalf("with #8 just moved, only #7, a task's, and #6, merged, are briefed: %d, %v", n, err)
	}
	heads := []string{w.head8}
	for i := range 10 {
		clock = clock.Add(2 * time.Minute)
		w.push(t, clock, fmt.Sprintf("push%d.go", i))
		heads = append(heads, w.head8)
		if n, err := w.watcher.BriefNext(ctx, 10); err != nil || n != 0 {
			t.Fatalf("push %d was briefed while #8 kept moving: %d, %v", i+1, n, err)
		}
	}
	clock = clock.Add(config.DefaultBriefWait*time.Minute - time.Second)
	if n, _ := w.watcher.BriefNext(ctx, 10); n != 0 {
		t.Fatalf("#8 was briefed a second before its quiet time: %d", n)
	}
	clock = clock.Add(time.Second)
	if n, err := w.watcher.BriefNext(ctx, 10); err != nil || n != 1 {
		t.Fatalf("once #8 went quiet = %d, %v", n, err)
	}
	if got := w.briefedAt(heads); len(got) != 1 || got[0] != w.head8 {
		t.Errorf("the briefer ran on %d commits of #8 (%v), not once on its last, %s", len(got), got, w.head8)
	}
	if eight, _ := w.store.GetPull("acme/api", 8); eight.Stale() || eight.BriefSHA != w.head8 {
		t.Errorf("#8 = %+v", eight)
	}
	if n, _ := w.watcher.BriefNext(ctx, 10); n != 0 {
		t.Errorf("briefed again with nothing new: %d", n)
	}
}

func TestTheBriefsOfAPullRequestADayStopAtTheCap(t *testing.T) {
	w := newWorld(t)
	clock := yesterday(9)
	day, next := clock.Format(time.DateOnly), clock.Add(24*time.Hour).Format(time.DateOnly)
	w.watcher.now = func() time.Time { return clock }
	w.watcher.Config = config.Fixed(config.Config{BriefsPerDay: 2, Strange: config.Strange{Zone: "UTC"}, Repos: []config.Repo{{Source: w.src}}})
	ctx := context.Background()
	w.updated = clock.Add(-time.Hour)
	if err := w.watcher.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := w.watcher.BriefNext(ctx, 10); err != nil || n != 3 {
		t.Fatalf("first briefs = %d, %v", n, err)
	}
	// Each push waits out the quiet time: the cap is what stops the third.
	for i, want := range []int{1, 0, 0} {
		clock = clock.Add(time.Hour)
		w.push(t, clock, fmt.Sprintf("later%d.go", i))
		clock = clock.Add(config.DefaultBriefWait*time.Minute + time.Minute)
		if n, err := w.watcher.BriefNext(ctx, 10); err != nil || n != want {
			t.Fatalf("push %d after the quiet time: briefed %d, want %d (%v)", i+1, n, want, err)
		}
	}
	if v, _, _ := w.store.Flag(BriefsOnDay("acme/api", 8)); v != day+" 2" {
		t.Errorf("briefs of #8 counted as %q", v)
	}
	if eight, _ := w.store.GetPull("acme/api", 8); !eight.Stale() {
		t.Fatalf("#8 is not waiting for its brief past the cap: %+v", eight)
	}

	if err := w.store.AskBrief("acme/api", 8); err != nil {
		t.Fatal(err)
	}
	if n, err := w.watcher.BriefNext(ctx, 10); err != nil || n != 1 {
		t.Fatalf("a brief the user asked for past the cap = %d, %v", n, err)
	}
	if v, _, _ := w.store.Flag(BriefsOnDay("acme/api", 8)); v != day+" 2" {
		t.Errorf("the brief the user asked for counted against the cap: %q", v)
	}

	clock = clock.Add(time.Hour)
	w.push(t, clock, "evening.go")
	clock = clock.Add(time.Hour)
	if n, _ := w.watcher.BriefNext(ctx, 10); n != 0 {
		t.Fatalf("briefed past the cap the same day: %d", n)
	}
	clock = yesterday(24).Add(time.Second)
	if n, err := w.watcher.BriefNext(ctx, 10); err != nil || n != 1 {
		t.Fatalf("the next day = %d, %v", n, err)
	}
	if v, _, _ := w.store.Flag(BriefsOnDay("acme/api", 8)); v != next+" 1" {
		t.Errorf("the next day's briefs of #8 counted as %q", v)
	}
}

func TestTheBriefsOfATasksPullRequestDoNotWait(t *testing.T) {
	w := newWorld(t)
	clock := yesterday(9)
	w.watcher.now = func() time.Time { return clock }
	w.watcher.Config = config.Fixed(config.Config{BriefsPerDay: 1, Repos: []config.Repo{{Source: w.src}}})
	ctx := context.Background()
	for i := range 3 {
		git(t, w.src, "switch", "--quiet", "b7")
		w.head7 = commit(t, w.src, fmt.Sprintf("round%d.go", i))
		git(t, w.src, "update-ref", "refs/pull/7/head", w.head7)
		git(t, w.src, "switch", "--quiet", "main")
		if err := w.watcher.Sync(ctx); err != nil {
			t.Fatal(err)
		}
		w.watcher.BriefNext(ctx, 10)
		if seven, _ := w.store.GetPull("acme/api", 7); seven.BriefSHA != w.head7 {
			t.Fatalf("push %d of #7, a task's, was not briefed: %+v", i+1, seven)
		}
	}
}

func TestOnlyPushesMakeABriefWaitAndOnlyBriefsThatWorkedCount(t *testing.T) {
	w := newWorld(t)
	clock := yesterday(9)
	day := clock.Format(time.DateOnly)
	w.watcher.now = func() time.Time { return clock }
	w.watcher.Config = config.Fixed(config.Config{BriefsPerDay: 1, Strange: config.Strange{Zone: "UTC"}, Repos: []config.Repo{{Source: w.src}}})
	ctx := context.Background()
	w.updated = clock.Add(-time.Hour)
	if err := w.watcher.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(w.prompts, "fail"), nil, 0o644)
	if n, err := w.watcher.BriefNext(ctx, 10); err != nil || n != 3 {
		t.Fatalf("first briefs, all failing = %d, %v", n, err)
	}
	if v, _, _ := w.store.Flag(BriefsOnDay("acme/api", 8)); v != "" {
		t.Errorf("a brief that failed counted against the cap: %q", v)
	}
	os.Remove(filepath.Join(w.prompts, "fail"))

	w.push(t, clock, "pushed.go")
	clock = clock.Add(config.DefaultBriefWait*time.Minute + time.Minute)
	// A comment moves the pull request on GitHub, but pushes nothing.
	w.updated = clock
	if err := w.watcher.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := w.watcher.BriefNext(ctx, 10); err != nil || n != 1 {
		t.Fatalf("a comment after the quiet time held the brief: %d, %v", n, err)
	}
	if eight, _ := w.store.GetPull("acme/api", 8); eight.BriefSHA != w.head8 || strings.Contains(string(eight.Brief), `"error"`) {
		t.Errorf("#8 = %+v", eight)
	}
	if v, _, _ := w.store.Flag(BriefsOnDay("acme/api", 8)); v != day+" 1" {
		t.Errorf("the brief that worked counted as %q", v)
	}
}
