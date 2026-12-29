package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/17tayyy/kamar/internal/remote"
	"github.com/17tayyy/kamar/internal/store"
)

const deployNote = "---\nname: Deploys\ndescription: Deploys wait for the queue to drain\nkind: pitfall\nscope: project:web\n---\n\nIt takes a minute.\n"

func readNote(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func onKamar(t *testing.T, st *store.Store, p string) store.BrainFile {
	t.Helper()
	f, err := st.BrainFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestANoteThatCannotBeWrittenWholeLeavesTheOneThereWas(t *testing.T) {
	dir := t.TempDir()
	full := filepath.Join(dir, "projects", "web", "deploys.md")
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(deployNote), 0o600); err != nil {
		t.Fatal(err)
	}
	newer := strings.Replace(deployNote, "a minute", "two minutes", 1)
	change := remote.BrainChange{Path: "projects/web/deploys.md", Sha: store.Sha([]byte(newer)), Content: []byte(newer)}
	st := brainState{Files: map[string]string{change.Path: store.Sha([]byte(deployNote))}}
	b := brainSync{dir: dir, say: func(string) {}, write: func(name string, data []byte, perm os.FileMode) error {
		if err := os.WriteFile(name, data[:len(data)/2], perm); err != nil {
			return err
		}
		return syscall.ENOSPC
	}}
	if err := b.take(&st, change); err == nil {
		t.Error("a note that was not written whole is said to have come down")
	}
	if got := readNote(t, full); got != deployNote {
		t.Errorf("the note is now %q", got)
	}
	if st.Files[change.Path] != store.Sha([]byte(deployNote)) {
		t.Error("this computer counts on the version it could not write")
	}
	b.write = nil
	if err := b.take(&st, change); err != nil {
		t.Fatal(err)
	}
	if got := readNote(t, full); got != newer || st.Files[change.Path] != change.Sha {
		t.Errorf("with room, the note is %q", got)
	}
	if info, err := os.Stat(full); err != nil || info.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Errorf("others can read now a note only its user could: %v %v", info.Mode(), err)
	}
	entries, _ := os.ReadDir(filepath.Dir(full))
	if len(entries) != 1 {
		t.Errorf("what was written apart stays: %v", entries)
	}
}

func TestANoteThatLostItsTextDoesNotGoUpAndComesDownAgain(t *testing.T) {
	for name, left := range map[string]string{"empty": "", "only blanks": "\n \n"} {
		t.Run(name, func(t *testing.T) {
			st, dir, sync := syncedBrain(t, map[string]string{"web/deploys": deployNote, "web/other": strings.ReplaceAll(deployNote, "Deploys", "Others")})
			sync()
			index := onKamar(t, st, "projects/web/MEMORY.md").Sha
			full := filepath.Join(dir, "web", "deploys.md")
			if err := os.WriteFile(full, []byte(left), 0o644); err != nil {
				t.Fatal(err)
			}
			out := sync()
			if !strings.Contains(out, "projects/web/deploys.md had text and was empty here") || !strings.Contains(out, "0 up") {
				t.Errorf("the sync said\n%s", out)
			}
			if got := readNote(t, full); got != deployNote {
				t.Errorf("here the note is %q", got)
			}
			if got := string(onKamar(t, st, "projects/web/deploys.md").Content); got != deployNote {
				t.Errorf("on kamar the note is %q", got)
			}
			if onKamar(t, st, "projects/web/MEMORY.md").Sha != index {
				t.Error("the index went up without the note")
			}
			// Deleting it still deletes it everywhere.
			if err := os.Remove(full); err != nil {
				t.Fatal(err)
			}
			sync()
			files, err := st.BrainFiles()
			if err != nil {
				t.Fatal(err)
			}
			if slices.ContainsFunc(files, func(f store.BrainFile) bool { return f.Path == "projects/web/deploys.md" && f.Sha != "" }) {
				t.Error("the note deleted here is still on kamar")
			}
			if there(full) {
				t.Error("the note deleted here came back")
			}
		})
	}
}

func TestANoteThatLostItsTextTakesWhatKamarHasSince(t *testing.T) {
	st, dir, sync := syncedBrain(t, map[string]string{"web/deploys": deployNote})
	sync()
	full := filepath.Join(dir, "web", "deploys.md")
	if err := os.WriteFile(full, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	newer := strings.Replace(deployNote, "a minute", "two minutes", 1)
	was := onKamar(t, st, "projects/web/deploys.md").Sha
	if conflicts, err := st.ApplyBrain([]store.BrainWrite{{Path: "projects/web/deploys.md", Base: was, Content: []byte(newer)}}, "app", store.NewOp("edit")); err != nil || len(conflicts) > 0 {
		t.Fatal(conflicts, err)
	}
	if out := sync(); !strings.Contains(out, "had text and is empty here") || strings.Contains(out, "both sides") {
		t.Errorf("the sync said\n%s", out)
	}
	if got := readNote(t, full); got != newer {
		t.Errorf("here the note is %q", got)
	}
	if got := string(onKamar(t, st, "projects/web/deploys.md").Content); got != newer {
		t.Errorf("on kamar the note is %q", got)
	}
}

// With no room to bring it down either, the sync says so and sends nothing.
func TestANoteThatLostItsTextStaysOutWhileItCannotComeDown(t *testing.T) {
	st, dir, sync := syncedBrain(t, map[string]string{"web/deploys": deployNote})
	sync()
	full := filepath.Join(dir, "web", "deploys.md")
	if err := os.WriteFile(full, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	wc, err := loadWorker()
	if err != nil {
		t.Fatal(err)
	}
	b := brainSync{client: wc.client(), dir: filepath.Dir(dir), say: func(string) {},
		write: func(string, []byte, os.FileMode) error { return syscall.ENOSPC }}
	state, err := loadBrainState(b.dir)
	if err != nil {
		t.Fatal(err)
	}
	if sent, err := b.push(context.Background(), &state); err == nil || sent != 0 {
		t.Errorf("it sent %d, %v", sent, err)
	}
	if got := string(onKamar(t, st, "projects/web/deploys.md").Content); got != deployNote {
		t.Errorf("on kamar the note is %q", got)
	}
}
