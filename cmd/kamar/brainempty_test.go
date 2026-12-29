package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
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
	writeOnKamar(t, st, "projects/web/deploys.md", newer)
	if out := sync(); !strings.Contains(out, "had text and was empty here: it did not go up, and kamar's came down again") || strings.Contains(out, "both sides") {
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

// writeOnKamar changes a note on kamar, or deletes it there when it has no text.
func writeOnKamar(t *testing.T, st *store.Store, p, text string) {
	t.Helper()
	w := store.BrainWrite{Path: p, Base: onKamar(t, st, p).Sha}
	if text != "" {
		w.Content = []byte(text)
	}
	if conflicts, err := st.ApplyBrain([]store.BrainWrite{w}, "app", store.NewOp("edit")); err != nil || len(conflicts) > 0 {
		t.Fatal(conflicts, err)
	}
}

// inFrontOfKamar puts a server between this computer and kamar's, which sees each request before it does, and answers
// it instead when it says so.
func inFrontOfKamar(t *testing.T, sees func(w http.ResponseWriter, r *http.Request) bool) {
	t.Helper()
	wc, err := loadWorker()
	if err != nil {
		t.Fatal(err)
	}
	real, err := url.Parse(wc.Server)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(real)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !sees(w, r) {
			proxy.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	name := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "kamar", "worker.yaml")
	if err := os.WriteFile(name, []byte(strings.Replace(readNote(t, name), wc.Server, srv.URL, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
}

// ruleNote is a note of a shelf's core, which its index lists in the order it had them.
func ruleNote(name string) string {
	return "---\nname: " + name + "\ndescription: What to do about " + name + "\nkind: preference\nscope: project:web\n---\n\nAlways.\n"
}

func TestANoteThatLostItsTextStaysInItsShelfsIndex(t *testing.T) {
	const index = "projects/web/MEMORY.md"
	st, dir, sync := syncedBrain(t, map[string]string{"web/alpha": ruleNote("Alpha"), "web/beta": ruleNote("Beta"), "web/gamma": ruleNote("Gamma")})
	sync()
	// The index has an order of its own, not the one it would be given anew.
	was := string(onKamar(t, st, index).Content)
	lines := strings.Split(was, "\n")
	at := func(name string) int {
		return slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, name+".md") })
	}
	first, last := at("alpha"), at("gamma")
	if first < 0 || last < 0 {
		t.Fatalf("the index does not list them:\n%s", was)
	}
	lines[first], lines[last] = lines[last], lines[first]
	ordered := strings.Join(lines, "\n")
	writeOnKamar(t, st, index, ordered)
	sync()
	if got := readNote(t, filepath.Join(dir, "web", "MEMORY.md")); got != ordered {
		t.Fatalf("here the index is\n%s", got)
	}

	if err := os.WriteFile(filepath.Join(dir, "web", "gamma.md"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	newer := strings.Replace(ruleNote("Beta"), "Always.", "Always, but on Fridays.", 1)
	writeOnKamar(t, st, "projects/web/beta.md", newer)
	out := sync()
	if got := readNote(t, filepath.Join(dir, "web", "gamma.md")); got != ruleNote("Gamma") {
		t.Errorf("the note that was empty is %q", got)
	}
	if got := readNote(t, filepath.Join(dir, "web", "beta.md")); got != newer {
		t.Errorf("the note that changed on kamar is %q", got)
	}
	if got := readNote(t, filepath.Join(dir, "web", "MEMORY.md")); got != ordered {
		t.Errorf("here the index is now\n%s\nand was\n%s", got, ordered)
	}
	if got := string(onKamar(t, st, index).Content); got != ordered {
		t.Errorf("on kamar the index is now\n%s\nand was\n%s", got, ordered)
	}
	if strings.Count(out, "gamma.md had text and was empty here") != 1 {
		t.Errorf("the sync said\n%s", out)
	}
}

// What someone writes in the note while kamar's is on its way stays, and goes up.
func TestANoteWrittenWhileItsTextComesDownStays(t *testing.T) {
	st, dir, sync := syncedBrain(t, map[string]string{"web/deploys": deployNote})
	sync()
	full := filepath.Join(dir, "web", "deploys.md")
	if err := os.WriteFile(full, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	written := strings.Replace(deployNote, "a minute", "an hour", 1)
	inFrontOfKamar(t, func(_ http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/api/brain/version" {
			if err := os.WriteFile(full, []byte(written), 0o644); err != nil {
				t.Error(err)
			}
		}
		return false
	})
	out := sync()
	if got := readNote(t, full); got != written {
		t.Errorf("here the note is %q", got)
	}
	if got := string(onKamar(t, st, "projects/web/deploys.md").Content); got != written {
		t.Errorf("on kamar the note is %q", got)
	}
	if strings.Contains(out, "came down again") {
		t.Errorf("the sync said\n%s", out)
	}
}

func TestANoteThatLostItsTextGoesWhenKamarDeletedIt(t *testing.T) {
	st, dir, sync := syncedBrain(t, map[string]string{"web/deploys": deployNote, "web/other": ruleNote("Other")})
	sync()
	full := filepath.Join(dir, "web", "deploys.md")
	if err := os.WriteFile(full, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	writeOnKamar(t, st, "projects/web/deploys.md", "")
	out := sync()
	if there(full) {
		t.Error("the note deleted on kamar is still here")
	}
	if strings.Contains(out, "down again") || !strings.Contains(out, "projects/web/deploys.md had text and was empty here, and it is gone from kamar: it goes from here too") {
		t.Errorf("the sync said\n%s", out)
	}
	if out := sync(); strings.Contains(out, "deploys.md") {
		t.Errorf("the next sync still speaks of it:\n%s", out)
	}
}

// A kamar that has no copy to give back keeps its own, and its index of the shelf, until the note has text here again.
func TestANoteThatLostItsTextWaitsForAKamarWithNoCopyToGive(t *testing.T) {
	const index = "projects/web/MEMORY.md"
	st, dir, sync := syncedBrain(t, map[string]string{"web/deploys": ruleNote("Deploys"), "web/other": ruleNote("Other")})
	sync()
	was := string(onKamar(t, st, index).Content)
	full := filepath.Join(dir, "web", "deploys.md")
	if err := os.WriteFile(full, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	inFrontOfKamar(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/api/brain/version" {
			return false
		}
		http.NotFound(w, r)
		return true
	})
	writeOnKamar(t, st, "projects/web/other.md", strings.Replace(ruleNote("Other"), "Always.", "Never.", 1))
	if err := os.WriteFile(filepath.Join(dir, "web", "third.md"), []byte(ruleNote("Third")), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := sync(); !strings.Contains(out, "deploys.md had text and is empty here: neither it nor its shelf's index goes up") {
		t.Errorf("the sync said\n%s", out)
	}
	if got := string(onKamar(t, st, "projects/web/deploys.md").Content); got != ruleNote("Deploys") {
		t.Errorf("on kamar the note is %q", got)
	}
	if got := string(onKamar(t, st, index).Content); got != was {
		t.Errorf("on kamar the index is now\n%s", got)
	}
	if got := string(onKamar(t, st, "projects/web/third.md").Content); got != ruleNote("Third") {
		t.Errorf("the other notes of the shelf do not go up: %q", got)
	}
	if err := os.WriteFile(full, []byte(strings.Replace(ruleNote("Deploys"), "Always.", "At night.", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	sync()
	got := string(onKamar(t, st, index).Content)
	for _, name := range []string{"deploys.md", "other.md", "third.md"} {
		if !strings.Contains(got, name) {
			t.Errorf("once the note has text, the index on kamar lacks %s:\n%s", name, got)
		}
	}
}
