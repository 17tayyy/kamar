package disk

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLittleRoomIs20GBOr15PercentWhicheverIsLess(t *testing.T) {
	for _, c := range []struct {
		name        string
		total, free float64
		low         bool
	}{
		{"a small disk with 15%", 40, 6.1, false},
		{"a small disk under 15%", 40, 5.9, true},
		{"a usual disk over 20 GB", 147, 20.1, false},
		{"a usual disk under 20 GB", 147, 19.9, true},
		{"a disk where 15% is just less", 130, 19.6, false},
		{"a huge disk over 20 GB, though it is 1%", 2000, 20.1, false},
		{"a huge disk under 20 GB", 2000, 19.9, true},
		{"a full disk", 147, 0, true},
	} {
		if s := (Space{Total: int64(c.total * gb), Free: int64(c.free * gb)}); s.Low() != c.low {
			t.Errorf("%s: low is %v", c.name, s.Low())
		}
	}
}

func TestOnlyAChangeTheAppsShowCounts(t *testing.T) {
	for _, c := range []struct {
		name            string
		total, was, now float64
		differs         bool
	}{
		{"the same", 147, 50.5, 50.5, false},
		{"less than a GB", 147, 50.9, 50.1, false},
		{"less than a GB, over a whole one", 147, 50.1, 49.9, false},
		{"a GB less", 147, 50.5, 49.5, true},
		{"a GB more", 147, 50.5, 51.5, true},
		{"it came to have little room", 147, 20.01, 19.99, true},
		{"it has little room and barely moved", 147, 19.99, 20.01, false},
		{"it had little room and has a GB more", 147, 19.5, 20.6, true},
		{"a small disk that moved within a whole GB", 4, 3.9, 3.1, false},
		{"a small disk with another whole GB", 4, 3.1, 2.8, true},
	} {
		was, now := Space{Total: int64(c.total * gb), Free: int64(c.was * gb)}, Space{Total: int64(c.total * gb), Free: int64(c.now * gb)}
		if Differs(was, now) != c.differs {
			t.Errorf("%s: it differs is %v", c.name, !c.differs)
		}
	}
	if !Differs(Space{Total: 100 * gb, Free: 50 * gb}, Space{Total: 200 * gb, Free: 50 * gb}) {
		t.Error("another size of the disk does not count")
	}
}

func TestTheDiskOfAFolderIsRead(t *testing.T) {
	t.Setenv(FileEnv, "")
	dir := t.TempDir()
	s, err := Of(dir)
	if err != nil || !s.Valid() {
		t.Errorf("%+v, %v", s, err)
	}
	if _, err := Of(filepath.Join(dir, "none")); err == nil {
		t.Error("a folder that is not there has a disk")
	}
	if same, err := Same(dir, filepath.Dir(dir)); err != nil || !same {
		t.Errorf("a folder and the one it is in are on the same disk: %v, %v", same, err)
	}
	file := filepath.Join(dir, "disk")
	t.Setenv(FileEnv, file)
	if err := os.WriteFile(file, []byte("147G 12G\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if s, err := Of(dir); err != nil || s != (Space{Total: 147 * gb, Free: 12 * gb, ID: s.ID}) {
		t.Errorf("the disk %s stands for is %+v, %v", FileEnv, s, err)
	}
}
