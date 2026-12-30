package disk

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func space(total, free float64) Space {
	return Space{Total: int64(total * gb), Free: int64(free * gb)}
}

func TestNoRoomIsUnder8GBOr6PercentAndEnough12GBOr9Percent(t *testing.T) {
	for _, c := range []struct {
		name         string
		total        float64
		none, enough float64
	}{
		{"a usual disk goes by GB", 147, 8, 12},
		{"a small disk by its share", 50, 3, 4.5},
		{"a huge one by GB", 4000, 8, 12},
		{"where one limit is of each kind", 133.2, 7.992, 11.988},
	} {
		const bit = 0.001
		if s := space(c.total, c.none-bit); !s.None() {
			t.Errorf("%s: with %.3f GB it has room", c.name, c.none-bit)
		}
		if s := space(c.total, c.none+bit); s.None() {
			t.Errorf("%s: with %.3f GB it has no room", c.name, c.none+bit)
		}
		if s := space(c.total, 0); s.Enough() <= int64((c.enough-bit)*gb) || s.Enough() > int64((c.enough+bit)*gb) {
			t.Errorf("%s: %d bytes are enough, not %.3f GB", c.name, s.Enough(), c.enough)
		}
	}
}

func TestTheSameDiskHasOneID(t *testing.T) {
	t.Setenv(FileEnv, "")
	dir := t.TempDir()
	in := filepath.Join(dir, "in")
	if err := os.Mkdir(in, 0o755); err != nil {
		t.Fatal(err)
	}
	a, err := Of(dir)
	b, berr := Of(in)
	if err != nil || berr != nil || a.ID == "" || a.ID != b.ID {
		t.Errorf("two folders of one disk are %q and %q: %v, %v", a.ID, b.ID, err, berr)
	}
	// So is a made-up disk two kamars read, one through a link.
	for name, size := range map[string]string{"one": "147G 60G", "other": "147G 60G"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(size), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("one", filepath.Join(dir, "linked")); err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, name := range []string{"one", "other", "linked"} {
		t.Setenv(FileEnv, filepath.Join(dir, name))
		s, err := Of(dir)
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = s.ID
	}
	if ids["one"] == "" || ids["one"] != ids["linked"] || ids["one"] == ids["other"] {
		t.Errorf("the made-up disks are %v", ids)
	}
}

func TestAFullDiskIsToldFromAnyOtherFailure(t *testing.T) {
	for text, full := range map[string]bool{
		"npm ERR! code ENOSPC":                           true,
		"cp: error writing 'x': No space left on device": true,
		"There is not enough space on the disk.":         true,
		"terraform: not found":                           false,
		"Error: ENOSPC: System limit for number of file watchers reached, watch '/src'\n  errno: -28,\n  code: 'ENOSPC',": false,
		"ENOSPC: System limit for number of file watchers reached\nENOSPC: no space left on device, write":                true,
		"FAIL: TestSpaceLeft": false,
	} {
		if SaysFull(text) != full {
			t.Errorf("%q says the disk is full: %v", text, !full)
		}
	}
	if !IsFull(fmt.Errorf("writing: %w", &os.PathError{Op: "write", Err: syscall.ENOSPC})) || IsFull(errors.New("no such file")) || IsFull(nil) {
		t.Error("an error is taken for another")
	}
}
