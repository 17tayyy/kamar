package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/disk"
	"github.com/17tayyy/kamar/internal/store"
)

// fakeRoom is a diskRoom over a disk of 147 GB with free left on it, a build cache of Go with one old piece and one of
// now, and a clock the test moves.
type fakeRoom struct {
	*diskRoom
	free     float64
	at       time.Time
	said     []string
	heard    int
	old, new string
}

func newFakeRoom(t *testing.T) *fakeRoom {
	t.Helper()
	cache := filepath.Join(t.TempDir(), "go-build")
	f := &fakeRoom{free: 60, at: time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC),
		old: filepath.Join(cache, "0a", "0a"+strings.Repeat("1", 62)+"-d"), new: filepath.Join(cache, "0a", "0a"+strings.Repeat("2", 62)+"-d")}
	if err := os.MkdirAll(filepath.Dir(f.old), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "README"), []byte("This directory holds cached build artifacts from the Go build system.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.fill(t)
	f.diskRoom = &diskRoom{data: t.TempDir(), say: func(l string) { f.said = append(f.said, l) }, changed: func() { f.heard++ },
		look: func(string) (disk.Space, error) {
			return disk.Space{Total: 147 << 30, Free: int64(f.free * (1 << 30))}, nil
		},
		cache: func() string { return cache }, clock: func() time.Time { return f.at }}
	return f
}

// fill puts the two pieces in the cache: one last used 25 hours ago, and one 23.
func (f *fakeRoom) fill(t *testing.T) {
	t.Helper()
	for name, used := range map[string]time.Time{f.old: f.at.Add(-25 * time.Hour), f.new: f.at.Add(-23 * time.Hour)} {
		if err := os.WriteFile(name, make([]byte, 3<<20), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(name, used, used); err != nil {
			t.Fatal(err)
		}
	}
}

func (f *fakeRoom) look() {
	f.check(context.Background())
	f.cleans.Wait()
}

func there(name string) bool {
	_, err := os.Stat(name)
	return err == nil
}

func TestWithLittleRoomTheGoCacheIsCleanedOnceAnHourAtMost(t *testing.T) {
	f := newFakeRoom(t)
	f.look()
	if !there(f.old) || len(f.said) != 0 {
		t.Fatalf("with room it cleaned, and said %q", f.said)
	}
	f.free = 12
	f.look()
	if there(f.old) || !there(f.new) {
		t.Errorf("with little room, the old piece stays (%v) or the new one went (%v)", there(f.old), !there(f.new))
	}
	if len(f.said) != 1 || !strings.Contains(f.said[0], "12.0 GB of 147.0 GB: freed 3.0 MB of Go's build cache, 1 piece") {
		t.Errorf("it said %q", f.said)
	}
	f.fill(t)
	f.at = f.at.Add(59 * time.Minute)
	f.look()
	if !there(f.old) || len(f.said) != 1 {
		t.Errorf("within the hour it cleaned again, and said %q", f.said)
	}
	// Neither does a kamar that starts again.
	again := newFakeRoom(t)
	again.data, again.free, again.at = f.data, 12, f.at
	again.look()
	if !there(again.old) {
		t.Error("started again within the hour, it cleaned")
	}
	f.at = f.at.Add(2 * time.Minute)
	f.look()
	if there(f.old) || len(f.said) != 2 {
		t.Errorf("after the hour it did not clean, and said %q", f.said)
	}
	// With a clock set back, the last time is no longer to be believed.
	f.fill(t)
	f.at = f.at.Add(-48 * time.Hour)
	f.fill(t)
	f.look()
	if there(f.old) {
		t.Error("with the clock set back it never cleans")
	}
}

func TestTheGoCacheStaysWhenThereIsNoneToCleanHere(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*fakeRoom)
		says   string
	}{
		"no Go":         {func(f *fakeRoom) { f.cache = func() string { return "" } }, "no build cache"},
		"turned off":    {func(f *fakeRoom) { f.cache = func() string { return "off" } }, "no build cache"},
		"not there yet": {func(f *fakeRoom) { f.cache = func() string { return filepath.Join(f.data, "none") } }, "no build cache"},
		"another disk":  {func(f *fakeRoom) { f.same = func(string, string) (bool, error) { return false, nil } }, "on another disk"},
		"no cache":      {func(f *fakeRoom) { os.Remove(filepath.Join(filepath.Dir(filepath.Dir(f.old)), "README")) }, "not a build cache of Go"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeRoom(t)
			f.free = 12
			c.change(f)
			f.look()
			if !there(f.old) || len(f.said) != 1 || !strings.Contains(f.said[0], c.says) {
				t.Errorf("the piece is there: %v; it said %q", there(f.old), f.said)
			}
		})
	}
}

func TestTheAppsHearOfTheServersDiskOnlyWhatTheyShow(t *testing.T) {
	f := newFakeRoom(t)
	f.free = 60.5
	f.look()
	was := f.heard
	for _, free := range []float64{60.2, 60.9, 59.9, 60.1} {
		f.free = free
		f.look()
	}
	if s := f.shown(); f.heard != was || s == nil || s.Free>>30 != 60 {
		t.Errorf("they heard %d times of what they do not show, and it is %+v", f.heard-was, s)
	}
	f.free = 58.7
	f.look()
	if s := f.shown(); f.heard != was+1 || s.Free>>30 != 58 {
		t.Errorf("they heard %d times of a change they show, and it is %+v", f.heard-was, s)
	}
	f.diskRoom.look = func(string) (disk.Space, error) { return disk.Space{}, os.ErrPermission }
	f.look()
	f.look()
	if s := f.shown(); f.heard != was+2 || s != nil || f.now() != nil {
		t.Errorf("with a disk it cannot read they heard %d times, and it is %+v", f.heard-was, s)
	}
}

// A cleaning that takes long holds up neither the next look nor what the worker says of the disk.
func TestACleaningHoldsUpNothing(t *testing.T) {
	f := newFakeRoom(t)
	f.free = 12
	cache, going := f.cache, make(chan struct{})
	f.cache = func() string { <-going; return cache() }
	f.check(context.Background())
	f.free = 9
	f.at = f.at.Add(2 * time.Hour)
	f.check(context.Background())
	if s := f.now(); s == nil || s.Free>>30 != 9 {
		t.Errorf("meanwhile the disk is %+v", s)
	}
	close(going)
	f.cleans.Wait()
	if len(f.said) != 1 {
		t.Errorf("two cleanings ran at once: %q", f.said)
	}
}

// The first measure with too little room says that kamar cleans, or is about to, until the cleaning ended.
func TestWhatIsMeasuredSaysWhetherKamarStillCleans(t *testing.T) {
	f := newFakeRoom(t)
	if f.now().Cleaning {
		t.Error("with room it cleans")
	}
	f.free = 5
	if !f.now().Cleaning {
		t.Error("before it looks, with little room, it is not about to clean")
	}
	cache, going := f.cache, make(chan struct{})
	f.cache = func() string { <-going; return cache() }
	f.check(context.Background())
	if !f.now().Cleaning {
		t.Error("as it cleans it does not say so")
	}
	close(going)
	f.cleans.Wait()
	if f.now().Cleaning {
		t.Error("once it cleaned it says it still does")
	}
}

func TestTheRoomIsJudgedByWhatIsMeasuredAsItIsAsked(t *testing.T) {
	f := newFakeRoom(t)
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	f.judge(st)
	f.stamp()
	for _, c := range []struct {
		free float64
		none bool
	}{{60, false}, {5, true}, {11, true}, {12.1, false}, {9, false}, {7.9, true}} {
		if f.free = c.free; f.none() != c.none {
			t.Errorf("with %v GB it has no room: %v", c.free, !c.none)
		}
	}
	if r, err := st.NoRoomOn(store.ServerMachine); err != nil || r == nil {
		t.Errorf("what is kept is %+v, %v", r, err)
	}
}
