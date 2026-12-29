package disk

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

var (
	at   = time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)
	old  = at.Add(-25 * time.Hour)
	late = at.Add(-23 * time.Hour)
)

func piece(folder, fill, kind string) string {
	return filepath.Join(folder, folder+strings.Repeat(fill, 62)+"-"+kind)
}

// goCache is a build cache of Go with the files given, of ten bytes each and by their path, last used when each says.
func goCache(t *testing.T, files map[string]time.Time) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "go-build")
	for name, used := range files {
		full := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("0123456789"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(full, used, used); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "README"), []byte(goCacheReadme+"\nRun \"go clean -cache\" if the directory is getting too large.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func used(t *testing.T, name string, when time.Time) {
	t.Helper()
	if err := os.Chtimes(name, when, when); err != nil {
		t.Fatal(err)
	}
}

func filesIn(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	if err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

func TestTheOldPiecesOfTheCacheGoAndTheRestStays(t *testing.T) {
	oldAction, oldOutput, newAction, newOutput := piece("0a", "1", "a"), piece("ff", "2", "d"), piece("0a", "3", "a"), piece("ff", "4", "d")
	oldProgram, newProgram := piece("7b", "5", "d"), piece("7b", "6", "d")
	stay := []string{newAction, newOutput, filepath.Join(newProgram, "tool"), "trim.txt", "fuzz/example.com/FuzzIt/" + strings.Repeat("a", 64),
		"0a/notes.txt", "0a/" + strings.Repeat("g", 64) + "-a", "0a/" + strings.Repeat("b", 64) + "-a", "0a/0a" + strings.Repeat("1", 62) + "-x", "mine/" + filepath.Base(oldAction)}
	files := map[string]time.Time{oldAction: old, oldOutput: old, filepath.Join(oldProgram, "tool"): late, newAction: late, newOutput: late}
	for _, name := range stay {
		if _, there := files[name]; !there {
			files[name] = old
		}
	}
	dir := goCache(t, files)
	// The date of a program is that of its piece, and not of the file inside.
	used(t, filepath.Join(dir, oldProgram), old)
	used(t, filepath.Join(dir, newProgram), late)

	did, err := CleanGoCache(context.Background(), dir, at.Add(-24*time.Hour))
	if err != nil || did.Pieces != 3 || did.Bytes != 30 || did.Failed != 0 {
		t.Errorf("it did %+v, %v", did, err)
	}
	want := []string{"README"}
	for _, name := range stay {
		want = append(want, filepath.ToSlash(name))
	}
	slices.Sort(want)
	if got := filesIn(t, dir); !slices.Equal(got, want) {
		t.Errorf("there are\n%s\nand not\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if _, err := os.Stat(filepath.Join(dir, oldProgram)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the folder of the old program stays: %v", err)
	}
}

func TestAFolderThatIsNotAGoCacheIsNotTouched(t *testing.T) {
	name := piece("0a", "1", "a")
	none, other := goCache(t, map[string]time.Time{name: old}), goCache(t, map[string]time.Time{name: old})
	if err := os.Remove(filepath.Join(none, "README")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "README"), []byte("My files\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{none, other} {
		if did, err := CleanGoCache(context.Background(), dir, at); !errors.Is(err, ErrNotGoCache) || did.Pieces != 0 {
			t.Errorf("it did %+v, %v", did, err)
		}
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Error(err)
		}
	}
	for _, dir := range []string{"", "off", "go-build"} {
		if _, err := CleanGoCache(context.Background(), dir, at); !errors.Is(err, ErrNotGoCache) {
			t.Errorf("%q: %v", dir, err)
		}
	}
}

func TestALinkIsNotFollowed(t *testing.T) {
	name := piece("0a", "1", "a")
	dir := goCache(t, map[string]time.Time{name: old})
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Skip("this computer makes no links: ", err)
	}
	for _, to := range []string{link, link + string(filepath.Separator)} {
		if _, err := CleanGoCache(context.Background(), to, at); !errors.Is(err, ErrNotGoCache) {
			t.Errorf("a cache that is a link: %v", err)
		}
	}
	// Neither in a cache: a folder of pieces, or a piece, that is a link to elsewhere.
	away := t.TempDir()
	kept := filepath.Join(away, filepath.Base(piece("0b", "1", "a")))
	if err := os.WriteFile(kept, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	used(t, kept, old)
	linked := filepath.Join(dir, piece("0a", "2", "d"))
	if err := errors.Join(os.Symlink(away, filepath.Join(dir, "0b")), os.Symlink(away, linked)); err != nil {
		t.Fatal(err)
	}
	if did, err := CleanGoCache(context.Background(), dir, time.Now().Add(time.Hour)); err != nil || did.Pieces != 1 {
		t.Errorf("it did %+v, %v", did, err)
	}
	if _, err := os.Stat(kept); err != nil {
		t.Error(err)
	}
	if _, err := os.Lstat(linked); err != nil {
		t.Error(err)
	}
}

func TestTwoCleaningsAtOnceDoNotFail(t *testing.T) {
	files := map[string]time.Time{}
	for _, folder := range []string{"00", "1c", "9e", "ff"} {
		for _, fill := range strings.Split("0123456789abcdef", "") {
			files[piece(folder, fill, "a")] = old
			files[filepath.Join(piece(folder, fill, "d"), "tool")] = old
		}
	}
	dir := goCache(t, files)
	for name := range files {
		if filepath.Base(name) == "tool" {
			used(t, filepath.Join(dir, filepath.Dir(name)), old)
		}
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if did, err := CleanGoCache(context.Background(), dir, at.Add(-24*time.Hour)); err != nil || did.Failed > 0 {
				t.Errorf("it did %+v, %v", did, err)
			}
		})
	}
	wg.Wait()
	if got := filesIn(t, dir); !slices.Equal(got, []string{"README"}) {
		t.Errorf("there are still %v", got)
	}
}
