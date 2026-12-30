package factory

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestASetupThatFailsForWantOfRoomCountsForNothing(t *testing.T) {
	f, src := readyRepo(t)
	count := filepath.Join(t.TempDir(), "runs")
	runs := func() int {
		data, _ := os.ReadFile(count)
		return len(data)
	}
	says := func(what string) ReadyRepo {
		return ReadyRepo{Source: src, Setup: `printf x >> "` + count + `" && echo "` + what + `" && exit 1`}
	}
	var told []SetupReport
	keep := func(rr ReadyRepo) {
		t.Helper()
		f.KeepReady(context.Background(), []ReadyRepo{rr}, func(_ context.Context, r SetupReport) error {
			told = append(told, r)
			return nil
		}, func(line string) { t.Log(line) })
	}
	full := says("npm ERR! ENOSPC: no space left on device")
	for range 4 {
		keep(full)
	}
	if runs() != 4 || len(told) != 0 || f.setupFailedOf(full).Times != 0 {
		t.Errorf("it ran %d times, told %+v and counts %d", runs(), told, f.setupFailedOf(full).Times)
	}

	// Nor does whatever else it says when the disk filled up as it ran, and with no room none is tried.
	other := says("collect2: ld returned 1")
	looks := 0
	f.NoRoom = func() bool { looks++; return looks > 1 }
	keep(other)
	if runs() != 5 || f.setupFailedOf(other).Times != 0 {
		t.Errorf("on a disk that filled up it ran %d times and counts %d", runs()-4, f.setupFailedOf(other).Times)
	}
	keep(other)
	if runs() != 5 {
		t.Error("with no room it was tried")
	}
	f.NoRoom = func() bool { return false }
	keep(other)
	if runs() != 6 || f.setupFailedOf(other).Times != 1 {
		t.Errorf("with room it ran %d times and counts %d", runs()-5, f.setupFailedOf(other).Times)
	}
}

// What filled the disk is often the worktree itself, which goes as its setup fails, and the room comes back with it.
func TestTheRoomOfAFailedSetupIsMeasuredBeforeItsWorktreeGoes(t *testing.T) {
	f, src := readyRepo(t)
	f.NoRoom = func() bool {
		big, _ := filepath.Glob(filepath.Join(f.Data, "worktrees", "*", "big"))
		return len(big) > 0
	}
	rr := ReadyRepo{Source: src, Setup: `touch big && echo "No queda espacio en el dispositivo" && exit 1`}
	for range 4 {
		f.KeepReady(context.Background(), []ReadyRepo{rr}, func(_ context.Context, r SetupReport) error {
			t.Errorf("it told %+v", r)
			return nil
		}, func(line string) { t.Log(line) })
	}
	if f.NoRoom() {
		t.Error("the worktree whose setup failed is still there")
	}
	if n := f.setupFailedOf(rr).Times; n != 0 {
		t.Errorf("it counts %d failures of the setup", n)
	}
}
