package watch

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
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

func TestTenPushesInARowGetOneBrief(t *testing.T) {
	w := newWorld(t)
	clock := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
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
	clock := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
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
		w.push(t, clock.Add(-time.Hour+time.Minute), fmt.Sprintf("later%d.go", i))
		if n, err := w.watcher.BriefNext(ctx, 10); err != nil || n != want {
			t.Fatalf("push %d after the quiet time: briefed %d, want %d (%v)", i+1, n, want, err)
		}
	}
	if v, _, _ := w.store.Flag(BriefsOnDay("acme/api", 8)); v != "2026-12-08 2" {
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
	if v, _, _ := w.store.Flag(BriefsOnDay("acme/api", 8)); v != "2026-12-08 2" {
		t.Errorf("the brief the user asked for counted against the cap: %q", v)
	}

	clock = clock.Add(time.Hour)
	w.push(t, clock.Add(-time.Hour), "evening.go")
	if n, _ := w.watcher.BriefNext(ctx, 10); n != 0 {
		t.Fatalf("briefed past the cap the same day: %d", n)
	}
	clock = time.Date(2026, 12, 9, 0, 0, 1, 0, time.UTC)
	if n, err := w.watcher.BriefNext(ctx, 10); err != nil || n != 1 {
		t.Fatalf("the next day = %d, %v", n, err)
	}
	if v, _, _ := w.store.Flag(BriefsOnDay("acme/api", 8)); v != "2026-12-09 1" {
		t.Errorf("the next day's briefs of #8 counted as %q", v)
	}
}

func TestTheBriefsOfATasksPullRequestDoNotWait(t *testing.T) {
	w := newWorld(t)
	clock := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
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
