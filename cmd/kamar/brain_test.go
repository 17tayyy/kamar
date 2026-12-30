package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	wongmemory "github.com/17tayyy/wong/memory"
	"github.com/17tayyy/wong/memory/hook"

	"github.com/17tayyy/kamar/internal/api"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/remote"
	"github.com/17tayyy/kamar/internal/store"
)

func TestTheBrainSyncsBothWays(t *testing.T) {
	cfg, state := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("XDG_STATE_HOME", state)
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	srv := httptest.NewServer((&api.Server{Store: st, Data: t.TempDir()}).Handler())
	defer srv.Close()
	_, token, _ := st.AddDevice("desk (worker)")
	os.MkdirAll(filepath.Join(cfg, "kamar"), 0o700)
	os.WriteFile(filepath.Join(cfg, "kamar", "worker.yaml"), []byte("server: "+srv.URL+"\nmachine: desk\nslots: 1\ntoken: "+token+"\n"), 0o600)

	brain := t.TempDir()
	write := func(rel, content string) {
		os.MkdirAll(filepath.Dir(filepath.Join(brain, rel)), 0o755)
		os.WriteFile(filepath.Join(brain, rel), []byte(content), 0o644)
	}
	note := func(name, body string) string {
		return "---\nname: " + name + "\ndescription: d\nkind: preference\nscope: global\n---\n\n" + body + "\n"
	}
	write("me/a.md", note("a", "first"))
	write("me/MEMORY.md", "- [a](a.md) — d\n")
	write("projects/k/b.md", note("b", "second"))
	write("me/secret.md", note("secret", "ghp_"+strings.Repeat("aB3dE5fG7h", 4)[:36]))
	write("me/mine.md", "---\nname: mine\ndescription: d\nkind: preference\nscope: global\nvisibility: local\n---\n\nonly here\n")
	write(".wong/sync.json", "{}")
	write("linear.json", `{"token":"x"}`)

	out, err := execute(t, "brain", "sync", "--dir", brain)
	if err != nil || !strings.Contains(out, "0 down, 4 up") || !strings.Contains(out, "me/secret.md stays here") {
		t.Fatalf("the first sync: %v\n%s", err, out)
	}
	files, _ := st.BrainFiles()
	var paths []string
	for _, f := range files {
		paths = append(paths, f.Path)
	}
	if strings.Join(paths, " ") != "me/MEMORY.md me/a.md projects/k/MEMORY.md projects/k/b.md" {
		t.Errorf("kamar got %v", paths)
	}
	// The notes written here have their shelves' indexes written from them before they go up, without the one that
	// stays here.
	if idx, _ := st.BrainFile("me/MEMORY.md"); !strings.HasSuffix(string(idx.Content), "-->\n## Core\n- a — d\n") {
		t.Errorf("the index written from the notes, on kamar =\n%s", idx.Content)
	}

	a, _ := st.BrainFile("me/a.md")
	st.PutBrain("me/a.md", []byte(note("a", "edited on kamar")), a.Sha, "app", "edit")
	write("projects/k/b.md", note("b", "edited here"))
	out, err = execute(t, "brain", "sync", "--dir", brain)
	if err != nil || !strings.Contains(out, "1 down, 1 up") {
		t.Fatalf("the second sync: %v\n%s", err, out)
	}
	if got, _ := os.ReadFile(filepath.Join(brain, "me/a.md")); !strings.Contains(string(got), "edited on kamar") {
		t.Errorf("what kamar changed did not come down: %s", got)
	}
	if b, _ := st.BrainFile("projects/k/b.md"); !strings.Contains(string(b.Content), "edited here") {
		t.Errorf("what changed here did not go up: %s", b.Content)
	}

	a, _ = st.BrainFile("me/a.md")
	st.PutBrain("me/a.md", []byte(note("a", "kamar again")), a.Sha, "app", "edit")
	write("me/a.md", note("a", "here again"))
	os.Remove(filepath.Join(brain, "projects/k/b.md"))
	out, err = execute(t, "brain", "sync", "--dir", brain)
	if err != nil || !strings.Contains(out, "1 changed on both sides") {
		t.Fatalf("a sync with a conflict: %v\n%s", err, out)
	}
	if got, _ := os.ReadFile(filepath.Join(brain, "me/a.md")); !strings.Contains(string(got), "here again") {
		t.Errorf("the conflict overwrote this computer's copy: %s", got)
	}
	aside, _ := filepath.Glob(filepath.Join(state, "kamar", "brain-conflicts", "me", "a.md.*"))
	if len(aside) != 1 {
		t.Errorf("kamar's copy was not kept aside: %v", aside)
	}
	if a, _ := st.BrainFile("me/a.md"); !strings.Contains(string(a.Content), "here again") {
		t.Errorf("this computer's copy did not win the conflict on kamar: %s", a.Content)
	}
	if out, err := execute(t, "brain", "sync", "--dir", brain); err != nil || !strings.Contains(out, "0 down, 0 up") {
		t.Errorf("a sync once settled: %v\n%s", err, out)
	}
	if _, err := st.BrainFile("projects/k/b.md"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a note removed here is still on kamar: %v", err)
	}

	// A note approved in the app and one written here change the shelf's index on both sides: it is written again
	// from the notes, which has both.
	idx, _ := st.BrainFile("me/MEMORY.md")
	st.PutBrain("me/approved.md", []byte(note("approved", "from the app")), "", "app", "approve")
	st.PutBrain("me/MEMORY.md", []byte(string(idx.Content)+"- [approved](approved.md) — d\n"), idx.Sha, "app", "approve")
	write("me/c.md", note("c", "written here"))
	write("me/MEMORY.md", "- [a](a.md) — d\n- [c](c.md) — d\n")
	out, err = execute(t, "brain", "sync", "--dir", brain)
	if err != nil || !strings.Contains(out, "written again from the notes") {
		t.Fatalf("a sync where the index changed on both sides: %v\n%s", err, out)
	}
	got, _ := os.ReadFile(filepath.Join(brain, "me/MEMORY.md"))
	want := string(got)
	if !strings.HasSuffix(want, "-->\n## Core\n- a — d\n- approved — d\n- c — d\n") {
		t.Errorf("the joined index here =\n%s", got)
	}
	if idx, _ := st.BrainFile("me/MEMORY.md"); string(idx.Content) != want {
		t.Errorf("the joined index on kamar =\n%s", idx.Content)
	}
}

func TestTheBrainSyncTakesWhatTheUserSaidOfANoteThisComputerChangedWithoutKnowing(t *testing.T) {
	cfg, state := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("XDG_STATE_HOME", state)
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	srv := httptest.NewServer((&api.Server{Store: st, Data: t.TempDir()}).Handler())
	defer srv.Close()
	_, token, _ := st.AddDevice("desk (worker)")
	os.MkdirAll(filepath.Join(cfg, "kamar"), 0o700)
	os.WriteFile(filepath.Join(cfg, "kamar", "worker.yaml"), []byte("server: "+srv.URL+"\nmachine: desk\nslots: 1\ntoken: "+token+"\n"), 0o600)
	brain := t.TempDir()
	at := func(name string) string { return filepath.Join(brain, "me", name+".md") }
	note := func(name, body string) string {
		// Words of its own keep it off the subject of the others.
		own := name + "1 " + name + "2 " + name + "3 " + name + "4"
		return "---\nname: " + name + "\ndescription: " + own + "\nkind: preference\nscope: global\n---\n\n" + body + "\n"
	}
	os.MkdirAll(filepath.Join(brain, "me"), 0o755)
	for _, name := range []string{"editor", "coffee", "trains", "shoes"} {
		os.WriteFile(at(name), []byte(note(name, "first")), 0o644)
	}
	sync := func() string {
		t.Helper()
		out, err := execute(t, "brain", "sync", "--dir", brain)
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return out
	}
	read := func(name string) string { data, _ := os.ReadFile(at(name)); return string(data) }
	aside := func(name string) string {
		t.Helper()
		found, _ := filepath.Glob(filepath.Join(state, "kamar", "brain-conflicts", "me", name+".md.*"))
		if len(found) != 1 {
			t.Fatalf("the copies of %s kept aside: %v", name, found)
		}
		data, _ := os.ReadFile(found[0])
		return string(data)
	}
	sync()
	b := memory.Brain{Store: st}
	if _, _, err := b.Correct("phone", "editor", "It is another one.", false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.Forget("phone", "coffee"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.Correct("phone", "shoes", "Not those.", false); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(at("editor"), []byte(note("editor", "changed here")), 0o644)
	os.WriteFile(at("coffee"), []byte(note("coffee", "changed here")), 0o644)
	os.Remove(at("shoes"))
	out := sync()
	if !strings.Contains(read("editor"), "> It is another one.") || !strings.Contains(aside("editor"), "changed here") {
		t.Errorf("the corrected note here =\n%s\n%s", read("editor"), out)
	}
	if read("coffee") != "" || !strings.Contains(aside("coffee"), "changed here") {
		t.Errorf("the forgotten note here =\n%s", read("coffee"))
	}
	if !strings.Contains(read("shoes"), "> Not those.") {
		t.Errorf("the corrected note removed here =\n%s", read("shoes"))
	}
	if _, err := st.BrainFile("me/coffee.md"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("this computer brought the forgotten note back: %v", err)
	}
	if out := sync(); !strings.Contains(out, "0 down, 0 up") {
		t.Errorf("a sync once settled: %s", out)
	}

	// Knowing the correction, what is written here holds, though kamar changes the note meanwhile; and a note moved here
	// takes its words along.
	f, _ := st.BrainFile("me/editor.md")
	if _, err := b.SetDescription("app", "editor", f.Sha, "changed on kamar"); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(at("editor"), []byte(note("editor", "written here on purpose")), 0o644)
	os.MkdirAll(filepath.Join(brain, "me", "archive"), 0o755)
	os.Rename(at("shoes"), filepath.Join(brain, "me", "archive", "shoes.md"))
	sync()
	if f, _ := st.BrainFile("me/editor.md"); !strings.Contains(string(f.Content), "written here on purpose") {
		t.Errorf("what a computer that knew the correction wrote is lost:\n%s", f.Content)
	}
	if w, err := st.WordsOn("me/archive/shoes.md"); err != nil || w == nil || w.Said != "Not those." {
		t.Errorf("the words of the note archived here = %+v, %v", w, err)
	}
	os.WriteFile(at("coffee"), []byte(note("coffee", "written again on purpose")), 0o644)
	sync()
	if w, _ := st.WordsOn("me/coffee.md"); w != nil {
		t.Errorf("a note written again on purpose is still forgotten: %+v", w)
	}
}

func TestTheBrainSyncDoesNotBringBackAForgottenNoteThisComputerMoved(t *testing.T) {
	cfg, state := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("XDG_STATE_HOME", state)
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	srv := httptest.NewServer((&api.Server{Store: st, Data: t.TempDir()}).Handler())
	defer srv.Close()
	_, token, _ := st.AddDevice("desk (worker)")
	os.MkdirAll(filepath.Join(cfg, "kamar"), 0o700)
	os.WriteFile(filepath.Join(cfg, "kamar", "worker.yaml"), []byte("server: "+srv.URL+"\nmachine: desk\nslots: 1\ntoken: "+token+"\n"), 0o600)
	brain := t.TempDir()
	at := func(rel string) string { return filepath.Join(brain, "me", filepath.FromSlash(rel)+".md") }
	text := func(name, body string) []byte {
		own := name + "1 " + name + "2 " + name + "3 " + name + "4"
		return []byte("---\nname: " + name + "\ndescription: " + own + "\nkind: preference\nscope: global\n---\n\n" + body + "\n")
	}
	os.MkdirAll(filepath.Join(brain, "me", "archive"), 0o755)
	os.MkdirAll(filepath.Join(brain, "projects", "api"), 0o755)
	names := []string{"coffee", "trains", "boats", "shoes", "editor"}
	for _, name := range names {
		os.WriteFile(at(name), text(name, "about "+name), 0o644)
	}
	sync := func() string {
		t.Helper()
		out, err := execute(t, "brain", "sync", "--dir", brain)
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return out
	}
	sync()
	b := memory.Brain{Store: st}
	for _, name := range names[:4] {
		if _, _, err := b.Forget("phone", name); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := b.Correct("phone", "editor", "It is another one.", false); err != nil {
		t.Fatal(err)
	}
	// Archived, moved to another shelf and changed, renamed, and named otherwise only in its file.
	os.Rename(at("coffee"), at("archive/coffee"))
	os.Remove(at("trains"))
	os.WriteFile(filepath.Join(brain, "projects", "api", "trains.md"), text("trains", "changed too"), 0o644)
	os.Remove(at("boats"))
	os.WriteFile(at("ships"), []byte(strings.Replace(string(text("boats", "about boats")), "name: boats", "name: ships", 1)), 0o644)
	os.Rename(at("shoes"), at("boots"))
	os.Rename(at("editor"), at("archive/editor"))
	os.WriteFile(at("tea"), text("tea", "a new one"), 0o644)
	out := sync()
	for _, rel := range []string{"me/archive/coffee.md", "projects/api/trains.md", "me/ships.md", "me/boots.md", "me/archive/editor.md"} {
		if _, err := os.Stat(filepath.Join(brain, filepath.FromSlash(rel))); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s stays here: %v", rel, err)
		}
		if _, err := st.BrainFile(rel); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s went up: %v", rel, err)
		}
		if found, _ := filepath.Glob(filepath.Join(state, "kamar", "brain-conflicts", filepath.FromSlash(rel)+".*")); len(found) != 1 {
			t.Errorf("the copies of %s kept aside: %v", rel, found)
		}
	}
	for _, name := range names[:4] {
		if w, err := st.WordsOn("me/" + name + ".md"); err != nil || w == nil || w.Kind != store.Forgotten {
			t.Errorf("%s is no longer forgotten: %+v, %v", name, w, err)
		}
	}
	if data, _ := os.ReadFile(at("editor")); !strings.Contains(string(data), "> It is another one.") {
		t.Errorf("the corrected note here =\n%s\n%s", data, out)
	}
	if _, err := st.BrainFile("me/tea.md"); err != nil {
		t.Errorf("a new note did not go up: %v", err)
	}
	if out := sync(); !strings.Contains(out, "0 down, 0 up") {
		t.Errorf("a sync once settled: %s", out)
	}

	// Undone and done again on kamar, the correction leaves the note as this computer has it: archiving it here holds.
	op, err := b.UndoCorrection("phone", "me/editor.md")
	if err != nil {
		t.Fatal(err)
	}
	vs, _ := st.BrainOp(op)
	if _, err := b.Undo(vs[0].Seq, "phone"); err != nil {
		t.Fatal(err)
	}
	os.Rename(at("editor"), at("archive/editor"))
	sync()
	if w, err := st.WordsOn("me/archive/editor.md"); err != nil || w == nil || w.Said != "It is another one." {
		t.Errorf("the words of the note archived here = %+v, %v", w, err)
	}
}

// overruledFixture is a computer in step with a brain that changed its copy of a note, me/editor.md, while the user
// corrected it on kamar, and then kamar changed as many files more as a page of changes takes, and the note again.
func overruledFixture(t *testing.T, more int) (h *hookServer, corrected string, fail *atomic.Bool) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	fail = &atomic.Bool{}
	kamar, first := (&api.Server{Store: st, Data: t.TempDir()}).Handler(), ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if since := r.URL.Query().Get("since"); fail.Load() && since != "" {
			// The page after the first one does not come.
			if first == "" {
				first = since
			}
			if since != first {
				http.Error(w, `{"error":"down"}`, http.StatusBadGateway)
				return
			}
		}
		kamar.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	_, token, _ := st.AddDevice("desk (worker)")
	const editor = "---\nname: editor\ndescription: The editor they use\nkind: preference\nscope: global\n---\n\nvim\n"
	write := func(writes ...store.BrainWrite) {
		t.Helper()
		if conflicts, err := st.ApplyBrain(writes, "app", store.NewOp("edit")); err != nil || len(conflicts) > 0 {
			t.Fatal(conflicts, err)
		}
	}
	write(store.BrainWrite{Path: "me/editor.md", Content: []byte(editor)}, store.BrainWrite{Path: "me/tea.md", Content: []byte(strings.ReplaceAll(editor, "editor", "tea"))})
	h = &hookServer{sync: brainSync{client: remote.Client{Server: srv.URL, Token: token}, dir: t.TempDir(), say: func(string) {}}, wait: time.Second}
	if _, _, err := h.Pull(context.Background()); err != nil {
		t.Fatal(err)
	}
	b := memory.Brain{Store: st}
	if _, _, err := b.Correct("phone", "me/editor.md", "They use emacs.", false); err != nil {
		t.Fatal(err)
	}
	var writes []store.BrainWrite
	for i := range more {
		writes = append(writes, store.BrainWrite{Path: fmt.Sprintf("projects/acme/n%03d.md", i), Content: []byte("x")})
	}
	if more > 0 {
		write(writes...)
	}
	f, _ := st.BrainFile("me/editor.md")
	if _, err := b.SetDescription("app", "me/editor.md", f.Sha, "They use emacs"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.sync.dir, "me", "editor.md"), []byte(editor+"And tmux.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, _ = st.BrainFile("me/editor.md")
	return h, string(f.Content), fail
}

func TestASessionIsToldToLeaveWhatTheUserCorrectedAsItIs(t *testing.T) {
	h, corrected, _ := overruledFixture(t, 0)
	text := hook.SessionStart(context.Background(), hook.Input{Cwd: t.TempDir()}, hook.Env{Agent: hook.Claude, Brain: h.sync.dir, Home: t.TempDir(), Server: h})
	if strings.Contains(text, "changed both here and on") || strings.Contains(text, "This machine's version stays") {
		t.Errorf("the session is told to bring the old text back:\n%s", text)
	}
	if !strings.Contains(text, "- me/editor.md (corrected)") || !strings.Contains(text, "do not bring back into them") {
		t.Errorf("the session starts with\n%s", text)
	}
	if got, _ := os.ReadFile(filepath.Join(h.sync.dir, "me", "editor.md")); string(got) != corrected {
		t.Errorf("the note here =\n%s", got)
	}
	if _, _, err := h.Pull(context.Background()); err != nil || h.Notices(context.Background()) != "" {
		t.Errorf("the next session is told again: %v\n%s", err, h.Notices(context.Background()))
	}
}

func TestTheBrainSyncKnowsWhatItDidNotKnowOverManyPages(t *testing.T) {
	for _, cut := range []bool{false, true} {
		h, corrected, fail := overruledFixture(t, 500)
		if fail.Store(cut); cut {
			if _, _, err := h.Pull(context.Background()); err == nil {
				t.Fatal("the pull went on without its second page")
			}
			fail.Store(false)
		}
		conflicts, _, err := h.Pull(context.Background())
		if err != nil || len(conflicts) > 0 || len(h.overruled) != 1 {
			t.Errorf("cut %v: conflicts %v, overruled %v, %v", cut, conflicts, h.overruled, err)
		}
		if got, _ := os.ReadFile(filepath.Join(h.sync.dir, "me", "editor.md")); string(got) != corrected {
			t.Errorf("cut %v: the note here =\n%s", cut, got)
		}
		if st, err := loadBrainState(h.sync.dir); err != nil || st.Knew != nil {
			t.Errorf("cut %v: once whole, the pull still goes on: %+v, %v", cut, st.Knew, err)
		}
	}
}

func TestTheBrainSyncLeavesTheRemindersOfAnotherProgramHere(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	srv := httptest.NewServer((&api.Server{Store: st, Data: t.TempDir()}).Handler())
	defer srv.Close()
	_, token, _ := st.AddDevice("desk (worker)")
	os.MkdirAll(filepath.Join(cfg, "kamar"), 0o700)
	os.WriteFile(filepath.Join(cfg, "kamar", "worker.yaml"), []byte("server: "+srv.URL+"\nmachine: desk\nslots: 1\ntoken: "+token+"\n"), 0o600)
	brain := t.TempDir()
	for rel, content := range map[string]string{
		"reminders/abc123.yaml": "text: Ask for the certificate\nproject: acme\nfor: agent\nby: user\ncreated: 2026-11-01T09:00:00Z\n",
		"skills/k/SKILL.md":     "first\n",
	} {
		os.MkdirAll(filepath.Dir(filepath.Join(brain, rel)), 0o755)
		os.WriteFile(filepath.Join(brain, rel), []byte(content), 0o644)
	}
	out, err := execute(t, "brain", "sync", "--dir", brain)
	if err != nil || !strings.Contains(out, "0 down, 1 up") || strings.Contains(out, "reminders") {
		t.Errorf("the sync: %v\n%s", err, out)
	}
}

func TestTheBrainSyncLeavesFilesTooLargeHereAndSaysSoOnce(t *testing.T) {
	cfg, state := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("XDG_STATE_HOME", state)
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	srv := httptest.NewServer((&api.Server{Store: st, Data: t.TempDir()}).Handler())
	defer srv.Close()
	_, token, _ := st.AddDevice("desk (worker)")
	os.MkdirAll(filepath.Join(cfg, "kamar"), 0o700)
	os.WriteFile(filepath.Join(cfg, "kamar", "worker.yaml"), []byte("server: "+srv.URL+"\nmachine: desk\nslots: 1\ntoken: "+token+"\n"), 0o600)

	brain := t.TempDir()
	write := func(rel, content string) {
		os.MkdirAll(filepath.Dir(filepath.Join(brain, rel)), 0o755)
		os.WriteFile(filepath.Join(brain, rel), []byte(content), 0o644)
	}
	big := "skills/k/data/index.json"
	warning := big + " stays only on this computer"
	write(big, strings.Repeat("x", wongmemory.MaxFileSize+10))
	write("skills/k/SKILL.md", "first\n")

	out, err := execute(t, "brain", "sync", "--dir", brain)
	if err != nil || strings.Count(out, warning) != 1 {
		t.Fatalf("the first sync: %v\n%s", err, out)
	}
	if !strings.Contains(out, "1 up") || !strings.Contains(out, "1048586 bytes") || !strings.Contains(out, "1048576 bytes") {
		t.Errorf("the first sync did not send the rest or say the sizes:\n%s", out)
	}
	if _, err := st.BrainFile(big); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the file too large reached kamar: %v", err)
	}
	if _, err := st.BrainFile("skills/k/SKILL.md"); err != nil {
		t.Errorf("the other file did not reach kamar: %v", err)
	}

	write("skills/k/SKILL.md", "second\n")
	out, err = execute(t, "brain", "sync", "--dir", brain)
	if err != nil || strings.Contains(out, warning) || !strings.Contains(out, "0 down, 1 up") {
		t.Fatalf("a second sync with the same file: %v\n%s", err, out)
	}

	write(big, strings.Repeat("y", wongmemory.MaxFileSize+20))
	out, err = execute(t, "brain", "sync", "--dir", brain)
	if err != nil || strings.Count(out, warning) != 1 || !strings.Contains(out, "0 down, 0 up") {
		t.Fatalf("a sync after the file changed and is still too large: %v\n%s", err, out)
	}
	if out, err = execute(t, "brain", "sync", "--dir", brain); err != nil || strings.Contains(out, warning) {
		t.Fatalf("a sync after that: %v\n%s", err, out)
	}

	write(big, `{"fonts":[]}`)
	out, err = execute(t, "brain", "sync", "--dir", brain)
	if err != nil || strings.Contains(out, warning) || !strings.Contains(out, "0 down, 1 up") {
		t.Fatalf("a sync once the file fits: %v\n%s", err, out)
	}
	if f, err := st.BrainFile(big); err != nil || string(f.Content) != `{"fonts":[]}` {
		t.Errorf("the file that fits did not reach kamar: %v", err)
	}
}

func TestTheBrainSyncStopsSendingWhatTheServerFindsTooLarge(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	pushes := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Uploads []remote.BrainUpload `json:"uploads"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		var results []remote.BrainResult
		for _, u := range in.Uploads {
			pushes[u.Path]++
			res := remote.BrainResult{Path: u.Path, Sha: store.Sha(u.Content)}
			if u.Path == "skills/k/big.json" {
				res = remote.BrainResult{Path: u.Path, TooLarge: true, Error: "a file of up to 8 bytes"}
			}
			results = append(results, res)
		}
		json.NewEncoder(w).Encode(map[string]any{"results": results})
	}))
	defer srv.Close()

	brain := t.TempDir()
	os.MkdirAll(filepath.Join(brain, "skills", "k"), 0o755)
	os.WriteFile(filepath.Join(brain, "skills", "k", "big.json"), []byte("more than eight"), 0o644)
	os.WriteFile(filepath.Join(brain, "skills", "k", "SKILL.md"), []byte("s\n"), 0o644)
	var said []string
	b := brainSync{client: remote.Client{Server: srv.URL}, dir: brain, say: func(l string) { said = append(said, l) }}
	st := brainState{Files: map[string]string{}}
	for range 2 {
		if _, err := b.push(context.Background(), &st); err != nil {
			t.Fatal(err)
		}
	}
	if pushes["skills/k/big.json"] != 1 || pushes["skills/k/SKILL.md"] != 1 {
		t.Errorf("pushes: %v", pushes)
	}
	if len(said) != 1 || !strings.Contains(said[0], "skills/k/big.json stays only on this computer") || !strings.Contains(said[0], "up to 8 bytes") {
		t.Errorf("said: %q", said)
	}
}

func TestTheBrainSyncWritesTheIndexOfAShelfWhoseNotesChangedHere(t *testing.T) {
	cfg, state := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("XDG_STATE_HOME", state)
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	srv := httptest.NewServer((&api.Server{Store: st, Data: t.TempDir()}).Handler())
	defer srv.Close()
	_, token, _ := st.AddDevice("desk (worker)")
	os.MkdirAll(filepath.Join(cfg, "kamar"), 0o700)
	os.WriteFile(filepath.Join(cfg, "kamar", "worker.yaml"), []byte("server: "+srv.URL+"\nmachine: desk\nslots: 1\ntoken: "+token+"\n"), 0o600)

	brain := t.TempDir()
	write := func(rel, content string) {
		os.MkdirAll(filepath.Dir(filepath.Join(brain, rel)), 0o755)
		os.WriteFile(filepath.Join(brain, rel), []byte(content), 0o644)
	}
	note := func(name, kind string) string {
		return "---\nname: " + name + "\ndescription: about " + name + "\nkind: " + kind + "\nscope: project:k\n---\n\nBody.\n"
	}
	write("projects/k/a.md", note("a", "preference"))
	write("projects/k/b.md", note("b", "preference"))
	if out, err := execute(t, "brain", "sync", "--dir", brain); err != nil {
		t.Fatalf("the first sync: %v\n%s", err, out)
	}
	index := func() string {
		f, _ := st.BrainFile("projects/k/MEMORY.md")
		return string(f.Content)
	}
	if got := index(); !strings.HasSuffix(got, "-->\n## Core\n- a — about a\n- b — about b\n") {
		t.Fatalf("the index on kamar after the first sync =\n%s", got)
	}

	// Claude Code's memory writes a note and its line under kamar's part; another note is deleted by hand.
	write("projects/k/c.md", note("c", "preference"))
	data, _ := os.ReadFile(filepath.Join(brain, "projects/k/MEMORY.md"))
	write("projects/k/MEMORY.md", string(data)+"- [c](c.md) — about c\n")
	os.Remove(filepath.Join(brain, "projects/k/b.md"))
	if out, err := execute(t, "brain", "sync", "--dir", brain); err != nil {
		t.Fatalf("the second sync: %v\n%s", err, out)
	}
	if got := index(); !strings.HasSuffix(got, "-->\n## Core\n- a — about a\n- c — about c\n") {
		t.Errorf("the index on kamar once c is written and b deleted here =\n%s", got)
	}
	if out, err := execute(t, "brain", "sync", "--dir", brain); err != nil || !strings.Contains(out, "0 down, 0 up") {
		t.Errorf("a sync once settled: %v\n%s", err, out)
	}
}

func TestBrainEvalSaysWhatTheSearchFinds(t *testing.T) {
	conf, brain := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", conf)
	// The invented brain of the search's evaluation lives with the brain's core, in the module of github.com/17tayyy/wong.
	mod, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/17tayyy/wong").Output()
	if err != nil {
		t.Fatal(err)
	}
	sample := filepath.Join(strings.TrimSpace(string(mod)), "memory", "testdata", "eval")
	if err := os.CopyFS(brain, os.DirFS(filepath.Join(sample, "brain"))); err != nil {
		t.Fatal(err)
	}

	out, err := executeIn(t, "", "brain", "eval", "--dir", brain, filepath.Join(sample, "cases.yaml"))
	if err != nil || !strings.Contains(out, "11   1/1     1     send.py sends the confirmation twice") ||
		!strings.Contains(out, "total: 11/11 of the notes wanted among the first 5 (100%), at least one in 11/11 cases, mean 1/first 1.00") {
		t.Errorf("brain eval: %v\n%s", err, out)
	}

	if _, err := executeIn(t, "", "brain", "eval", "--dir", brain); err == nil || !strings.Contains(err.Error(), filepath.Join(conf, "kamar", "brain-eval.yaml")) {
		t.Errorf("without cases nor brain-eval.yaml: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(conf, "kamar"), 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(conf, "kamar", "brain-eval.yaml"), []byte("shelf: demo\ncases:\n  - text: the api returns a product twice\n    want: [deploy-viernes]\n"), 0o600)
	out, err = executeIn(t, "", "brain", "eval", "--dir", brain)
	if err != nil || !strings.Contains(out, "1    0/1     -     the api returns a product twice\n     wanted deploy-viernes; came api-paginacion") {
		t.Errorf("brain eval with the cases of kamar's config folder: %v\n%s", err, out)
	}
}

func TestTheBrainSyncTakesWhatTheUserSaidOfANoteToTheNameItGetsHere(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	srv := httptest.NewServer((&api.Server{Store: st, Data: t.TempDir()}).Handler())
	defer srv.Close()
	_, token, _ := st.AddDevice("desk (worker)")
	os.MkdirAll(filepath.Join(cfg, "kamar"), 0o700)
	os.WriteFile(filepath.Join(cfg, "kamar", "worker.yaml"), []byte("server: "+srv.URL+"\nmachine: desk\nslots: 1\ntoken: "+token+"\n"), 0o600)
	brain := t.TempDir()
	at := func(name string) string { return filepath.Join(brain, "me", name+".md") }
	read := func(name string) string { data, _ := os.ReadFile(at(name)); return string(data) }
	write := func(name, text string) { os.WriteFile(at(name), []byte(text), 0o644) }
	note := func(name string) string {
		own := name + "1 " + name + "2 " + name + "3 " + name + "4"
		return "---\nname: " + name + "\ndescription: " + own + "\nkind: preference\nscope: global\n---\n\nabout " + name + "\n"
	}
	sync := func() {
		t.Helper()
		if out, err := execute(t, "brain", "sync", "--dir", brain); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	renamed := func(from, to string) {
		write(to, strings.Replace(read(from), "name: "+from, "name: "+to, 1))
		os.Remove(at(from))
	}
	os.MkdirAll(filepath.Join(brain, "me"), 0o755)
	names := []string{"editor", "boats", "shoes"}
	for _, name := range names {
		write(name, note(name))
	}
	sync()
	b := memory.Brain{Store: st}
	said := func(name string) string { return "Not " + name + "5 but " + name + "6 and " + name + "7." }
	for _, name := range names {
		if _, _, err := b.Correct("phone", name, said(name), false); err != nil {
			t.Fatal(err)
		}
	}
	sync()
	// Written here with other marks than kamar's, before it gets its new name.
	write("boats", strings.Replace(read("boats"), "scope: global", `scope: "global"`, 1))
	sync()

	renamed("editor", "writer")
	renamed("boats", "ships")
	os.Remove(at("shoes"))
	write("tea", note("tea"))
	sync()
	for from, to := range map[string]string{"editor": "writer", "boats": "ships"} {
		was, _ := st.WordsOn("me/" + from + ".md")
		w, err := st.WordsOn("me/" + to + ".md")
		if err != nil || was != nil || w == nil || w.Said != said(from) || w.State != store.WordsWaiting {
			t.Fatalf("what the user said of %s, now %s = %+v and %+v, %v", from, to, was, w, err)
		}
		f, _ := st.BrainFile(w.Path)
		if err := st.SetRewriting(w.ID, store.WordsRewriting, "", 0, w.Next); err != nil {
			t.Fatal(err)
		}
		if err := b.RewriteCorrected("librarian", *w, f.Sha, memory.Rewritten{Description: said(from), Body: "Another one: " + to + ".", Kind: "preference"}); err != nil {
			t.Fatal(err)
		}
		if f, _ := st.BrainFile(w.Path); !strings.Contains(string(f.Content), "Another one: "+to+".") || !strings.Contains(string(f.Content), "name: "+to) {
			t.Errorf("%s written again =\n%s", to, f.Content)
		}
	}
	if w, _ := st.WordsOn("me/tea.md"); w != nil {
		t.Errorf("a new note took what the user said of one removed with it: %+v", w)
	}
}

// syncedBrain is a computer in step with a kamar that has these notes, by where they are in projects/, that folder of
// it, and what syncs the two.
func syncedBrain(t *testing.T, notes map[string]string) (st *store.Store, dir string, sync func() string) {
	t.Helper()
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	srv := httptest.NewServer((&api.Server{Store: st, Data: t.TempDir()}).Handler())
	t.Cleanup(srv.Close)
	_, token, _ := st.AddDevice("desk (worker)")
	os.MkdirAll(filepath.Join(cfg, "kamar"), 0o700)
	os.WriteFile(filepath.Join(cfg, "kamar", "worker.yaml"), []byte("server: "+srv.URL+"\nmachine: desk\nslots: 1\ntoken: "+token+"\n"), 0o600)
	var writes []store.BrainWrite
	for name, text := range notes {
		writes = append(writes, store.BrainWrite{Path: "projects/" + name + ".md", Content: []byte(text)})
	}
	if conflicts, err := st.ApplyBrain(writes, "app", store.NewOp("edit")); err != nil || len(conflicts) > 0 {
		t.Fatal(conflicts, err)
	}
	brain := t.TempDir()
	sync = func() string {
		t.Helper()
		out, err := execute(t, "brain", "sync", "--dir", brain)
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return out
	}
	sync()
	return st, filepath.Join(brain, "projects"), sync
}

const (
	retriesNote = "---\nname: Webhook retries\ndescription: Webhooks are sent again three times before they are given up\nkind: pitfall\nscope: project:acme\nsources:\n  - file:api/hooks.go\n---\n\nEach try waits twice as long as the one before.\n"
	// alertsNote, on another shelf, is on a subject near enough to be taken for the other one.
	alertsNote = "---\nname: Webhook alerts\ndescription: Webhooks are sent again three times before the alert that they are given up\nkind: pitfall\nscope: project:web\nsources:\n  - file:api/hooks.go\n---\n\nThe alert goes to the pager of the team.\n"
)

// renamedHere are the ways a computer gives a note another file and another name, with what it said or changing it too.
var renamedHere = map[string]func(text string) string{
	"renamed": func(text string) string {
		return strings.Replace(text, "name: Webhook retries", "name: failed-webhooks", 1)
	},
	"renamed and changed": func(text string) string {
		text = strings.Replace(text, "name: Webhook retries", "name: failed-webhooks", 1)
		return strings.Replace(text, "waits twice as long as the one before", "waits longer than the one before it", 1)
	},
}

func TestTheWordsFollowANoteNamedOtherwiseThanItsFileThatAComputerRenames(t *testing.T) {
	for name, renamed := range renamedHere {
		t.Run(name, func(t *testing.T) {
			st, dir, sync := syncedBrain(t, map[string]string{"acme/webhook-retries": retriesNote, "web/webhook-alerts": alertsNote})
			b := memory.Brain{Store: st}
			if _, _, err := b.Correct("phone", "projects/acme/webhook-retries.md", "Five times.", false); err != nil {
				t.Fatal(err)
			}
			sync()
			// Another note goes at once, one on a subject near it comes, and the words are for neither.
			text, _ := os.ReadFile(filepath.Join(dir, "acme", "webhook-retries.md"))
			os.WriteFile(filepath.Join(dir, "acme", "failed-webhooks.md"), []byte(renamed(string(text))), 0o644)
			os.WriteFile(filepath.Join(dir, "web", "alerts.md"), []byte(strings.Replace(strings.Replace(alertsNote, "name: Webhook alerts", "name: alerts", 1), "the pager", "the phone", 1)), 0o644)
			os.Remove(filepath.Join(dir, "acme", "webhook-retries.md"))
			os.Remove(filepath.Join(dir, "web", "webhook-alerts.md"))
			out := sync()
			was, _ := st.WordsOn("projects/acme/webhook-retries.md")
			if w, err := st.WordsOn("projects/acme/failed-webhooks.md"); err != nil || was != nil || w == nil || w.Said != "Five times." || w.State != store.WordsWaiting {
				t.Errorf("the words = %+v and %+v, %v\n%s", was, w, err, out)
			}
			if w, _ := st.WordsOn("projects/web/alerts.md"); w != nil {
				t.Errorf("another note took them: %+v", w)
			}
		})
	}
}

func TestAComputerThatRenamedANoteBeforeItKnewDoesNotBringItBack(t *testing.T) {
	for name, renamed := range renamedHere {
		for _, forget := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, forgotten %v", name, forget), func(t *testing.T) {
				st, dir, sync := syncedBrain(t, map[string]string{"acme/webhook-retries": retriesNote, "web/webhook-alerts": alertsNote})
				b := memory.Brain{Store: st}
				var err error
				if forget {
					_, _, err = b.Forget("phone", "projects/acme/webhook-retries.md")
				} else {
					_, _, err = b.Correct("phone", "projects/acme/webhook-retries.md", "Five times.", false)
				}
				if err != nil {
					t.Fatal(err)
				}
				alerts := strings.Replace(alertsNote, "name: Webhook alerts", "name: alerts", 1)
				os.WriteFile(filepath.Join(dir, "acme", "failed-webhooks.md"), []byte(renamed(retriesNote)), 0o644)
				os.WriteFile(filepath.Join(dir, "web", "alerts.md"), []byte(alerts), 0o644)
				os.Remove(filepath.Join(dir, "acme", "webhook-retries.md"))
				os.Remove(filepath.Join(dir, "web", "webhook-alerts.md"))
				out := sync()
				if _, err := st.BrainFile("projects/acme/failed-webhooks.md"); !errors.Is(err, store.ErrNotFound) {
					t.Errorf("it went up as a new note: %v\n%s", err, out)
				}
				aside, _ := conflictsDir()
				kept, _ := filepath.Glob(filepath.Join(aside, "projects", "acme", "*"))
				if len(kept) != 1 || !strings.HasPrefix(filepath.Base(kept[0]), "failed-webhooks.md.") {
					t.Errorf("kept aside: %v\n%s", kept, out)
				} else if data, _ := os.ReadFile(kept[0]); string(data) != renamed(retriesNote) {
					t.Errorf("the copy kept aside =\n%s", data)
				}
				w, err := st.WordsOn("projects/acme/webhook-retries.md")
				if err != nil || w == nil || (w.Kind == store.Forgotten) != forget {
					t.Errorf("what the user said = %+v, %v", w, err)
				}
				if here, err := os.ReadFile(filepath.Join(dir, "acme", "webhook-retries.md")); forget != errors.Is(err, fs.ErrNotExist) || !forget && !strings.Contains(string(here), "> Five times.") {
					t.Errorf("the note here = %v\n%s", err, here)
				}
				if f, err := st.BrainFile("projects/web/alerts.md"); err != nil || string(f.Content) != alerts {
					t.Errorf("a note renamed beside it did not go up: %v\n%s", err, out)
				}
			})
		}
	}
}

func TestACorrectedNoteStaysOnKamarWhileTheFileItMovedToCannotGoUp(t *testing.T) {
	st, dir, sync := syncedBrain(t, map[string]string{"acme/webhook-retries": retriesNote})
	b := memory.Brain{Store: st}
	if _, _, err := b.Correct("phone", "projects/acme/webhook-retries.md", "Five times.", false); err != nil {
		t.Fatal(err)
	}
	sync()
	text, _ := os.ReadFile(filepath.Join(dir, "acme", "webhook-retries.md"))
	to := filepath.Join(dir, "acme", "failed-webhooks.md")
	good := renamedHere["renamed and changed"](string(text))
	os.WriteFile(to, []byte(strings.Replace(good, "sources:\n  - file:api/hooks.go\n", "", 1)), 0o644)
	os.Remove(filepath.Join(dir, "acme", "webhook-retries.md"))
	for range 2 {
		out := sync()
		w, err := st.WordsOn("projects/acme/webhook-retries.md")
		if _, ferr := st.BrainFile("projects/acme/webhook-retries.md"); err != nil || w == nil || ferr != nil || !strings.Contains(out, "it stays on kamar, with what the user said of it, until projects/acme/failed-webhooks.md") {
			t.Fatalf("without its sources: %+v, %v, %v\n%s", w, err, ferr, out)
		}
	}
	os.WriteFile(to, []byte(good), 0o644)
	out := sync()
	if w, err := st.WordsOn("projects/acme/failed-webhooks.md"); err != nil || w == nil || w.Said != "Five times." {
		t.Errorf("once it goes up: %+v, %v\n%s", w, err, out)
	}
	if _, err := st.BrainFile("projects/acme/webhook-retries.md"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the note stays where it was too: %v", err)
	}
}

// sessionEnds has the hook of a session of a computer in step with kamar end, which only sends up what changed here.
func sessionEnds(t *testing.T, projects string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	if out, err := runWithInput(t, `{"session_id": "s1", "cwd": "`+home+`"}`, "--brain", filepath.Dir(projects), "hook", "session-end"); err != nil {
		t.Fatalf("session end: %v\n%s", err, out)
	}
}

// writeAgain writes a corrected note of kamar's again, as an agent does.
func writeAgain(t *testing.T, st *store.Store, p, body string) {
	t.Helper()
	w, err := st.WordsOn(p)
	if err != nil || w == nil {
		t.Fatalf("what the user said of %s: %+v, %v", p, w, err)
	}
	f, _ := st.BrainFile(p)
	if err := st.SetRewriting(w.ID, store.WordsRewriting, "", 0, w.Next); err != nil {
		t.Fatal(err)
	}
	if err := (memory.Brain{Store: st}).RewriteCorrected("librarian", *w, f.Sha, memory.Rewritten{Description: body, Body: body, Kind: "pitfall"}); err != nil {
		t.Fatal(err)
	}
}

// movedHere are the ways a session gives a note another place.
var movedHere = map[string]struct {
	to   string
	text func(string) string
}{
	"renamed":             {"acme/failed-webhooks", renamedHere["renamed"]},
	"renamed and changed": {"acme/failed-webhooks", renamedHere["renamed and changed"]},
	"moved":               {"web/webhook-retries", func(s string) string { return strings.Replace(s, "project:acme", "project:web", 1) }},
	"archived":            {"acme/archive/webhook-retries", func(s string) string { return s }},
}

func TestASessionThatEndsDoesNotBringBackWhatTheUserSaidOfANoteItMovedMeanwhile(t *testing.T) {
	const from = "projects/acme/webhook-retries.md"
	for said, c := range map[string]struct {
		say func(*testing.T, *store.Store, memory.Brain)
		at  string
	}{
		"forgotten": {func(t *testing.T, _ *store.Store, b memory.Brain) {
			if _, _, err := b.Forget("phone", from); err != nil {
				t.Fatal(err)
			}
		}, from},
		"corrected": {func(t *testing.T, _ *store.Store, b memory.Brain) {
			if _, _, err := b.Correct("phone", from, "Five times.", false); err != nil {
				t.Fatal(err)
			}
		}, from},
		"corrected and written again": {func(t *testing.T, st *store.Store, b memory.Brain) {
			if _, _, err := b.Correct("phone", from, "Five times.", false); err != nil {
				t.Fatal(err)
			}
			writeAgain(t, st, from, "They go five times.")
		}, from},
		"renamed on kamar and forgotten": {func(t *testing.T, _ *store.Store, b memory.Brain) {
			to, _, err := b.RenameNote("phone", from, "hooks")
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := b.Forget("phone", to); err != nil {
				t.Fatal(err)
			}
		}, "projects/acme/hooks.md"},
		"renamed on kamar and corrected": {func(t *testing.T, _ *store.Store, b memory.Brain) {
			to, _, err := b.RenameNote("phone", from, "hooks")
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := b.Correct("phone", to, "Five times.", false); err != nil {
				t.Fatal(err)
			}
		}, "projects/acme/hooks.md"},
	} {
		for how, m := range movedHere {
			t.Run(said+", "+how, func(t *testing.T) {
				st, dir, sync := syncedBrain(t, map[string]string{"acme/webhook-retries": retriesNote})
				b := memory.Brain{Store: st}
				c.say(t, st, b)
				kamars, _ := st.BrainFiles()
				to, moved := filepath.Join(dir, filepath.FromSlash(m.to)+".md"), m.text(retriesNote)
				os.MkdirAll(filepath.Dir(to), 0o755)
				os.WriteFile(to, []byte(moved), 0o644)
				os.Remove(filepath.Join(dir, "acme", "webhook-retries.md"))
				holds := func(when string) {
					t.Helper()
					if f, err := st.BrainFile("projects/" + m.to + ".md"); !errors.Is(err, store.ErrNotFound) {
						t.Errorf("%s, it is back on kamar: %v\n%s", when, err, f.Content)
					}
					if w, err := st.WordsOn(c.at); err != nil || w == nil {
						t.Errorf("%s, what the user said is lost: %+v, %v", when, w, err)
					}
					for _, was := range kamars {
						if f, _ := st.BrainFile(was.Path); memory.IsNote(was.Path) && f.Sha != was.Sha {
							t.Errorf("%s, %s changed on kamar:\n%s", when, was.Path, f.Content)
						}
					}
				}
				sessionEnds(t, dir)
				holds("once the session ended")
				if data, _ := os.ReadFile(to); string(data) != moved {
					t.Errorf("what the session left here is gone before the next sync:\n%s", data)
				}
				out := sync()
				holds("after the next sync")
				aside, _ := conflictsDir()
				kept, _ := filepath.Glob(filepath.Join(aside, "projects", filepath.FromSlash(m.to)+".md.*"))
				if len(kept) != 1 {
					t.Fatalf("kept aside: %v\n%s", kept, out)
				}
				if data, _ := os.ReadFile(kept[0]); string(data) != moved {
					t.Errorf("the copy kept aside =\n%s", data)
				}
				if _, err := os.Stat(to); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("it stays on this computer: %v", err)
				}
				if out := sync(); !strings.Contains(out, "0 down, 0 up") {
					t.Errorf("a sync once settled: %s", out)
				}
			})
		}
	}
}

func TestTheNotesAndIndexesOfASessionThatRenamedACorrectedNoteDoNotCountOnItsNewName(t *testing.T) {
	const from, alerts = "projects/acme/webhook-retries.md", "projects/ops/webhook-alerts.md"
	// A shelf's index names its preferences, and only counts its pitfalls.
	listed := strings.NewReplacer("kind: pitfall", "kind: preference", "project:web", "project:ops")
	retries, alert := listed.Replace(retriesNote), listed.Replace(alertsNote)
	const tea = "---\nname: tea\ndescription: They drink it without milk\nkind: preference\nscope: project:web\n---\n\nGreen.\n"
	for name, m := range map[string]struct{ to, link string }{
		"renamed":  {"acme/failed-webhooks", "[[failed-webhooks]]"},
		"moved":    {"web/failed-webhooks", "[[failed-webhooks]]"},
		"archived": {"acme/archive/webhook-retries", ""},
	} {
		t.Run(name, func(t *testing.T) {
			st, dir, sync := syncedBrain(t, map[string]string{"acme/webhook-retries": retries, "ops/webhook-alerts": alert + "\nSee [[webhook-retries]].\n", "web/tea": tea})
			sync()
			if _, _, err := (memory.Brain{Store: st}).Correct("phone", from, "Five times.", false); err != nil {
				t.Fatal(err)
			}
			here, to := filepath.Join(dir, "acme", "webhook-retries.md"), filepath.Join(dir, filepath.FromSlash(m.to)+".md")
			if m.link == "" {
				if out, err := execute(t, "--brain", filepath.Dir(dir), "note", "archive", "webhook-retries"); err != nil {
					t.Fatalf("%v\n%s", err, out)
				}
			} else {
				os.WriteFile(to, []byte(renamedHere["renamed"](retries)), 0o644)
				os.Remove(here)
				os.WriteFile(filepath.Join(dir, "ops", "webhook-alerts.md"), []byte(alert+"\nSee "+m.link+".\n"), 0o644)
			}
			holds := func(when string) {
				t.Helper()
				files, _ := st.BrainFiles()
				for _, f := range files {
					if file := path.Base(m.to) + ".md"; path.Dir(f.Path) == path.Dir("projects/"+m.to) && path.Base(f.Path) == memory.Index && strings.Contains(string(f.Content), "("+file+")") {
						t.Errorf("%s, %s has the note where it is not:\n%s", when, f.Path, f.Content)
					}
				}
				if f, _ := st.BrainFile("projects/acme/MEMORY.md"); !strings.Contains(string(f.Content), "(webhook-retries.md)") {
					t.Errorf("%s, the index of its shelf has it no more:\n%s", when, f.Content)
				}
				if f, _ := st.BrainFile(alerts); !strings.Contains(string(f.Content), "[[webhook-retries]]") {
					t.Errorf("%s, the note that links to it =\n%s", when, f.Content)
				}
			}
			holds("before the session ended")
			sessionEnds(t, dir)
			holds("once the session ended")
			sync()
			holds("after the next sync")
			if _, err := os.Stat(to); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("it stays on this computer: %v", err)
			}
			if data, _ := os.ReadFile(filepath.Join(filepath.Dir(to), memory.Index)); strings.Contains(string(data), "("+filepath.Base(to)+")") {
				t.Errorf("this computer's index still has it:\n%s", data)
			}
		})
	}
}

func TestASessionThatKnewACorrectionKeepsItsWordsWithANoteItMovedWhileAnAgentWroteItAgain(t *testing.T) {
	const from = "projects/acme/webhook-retries.md"
	for how, m := range movedHere {
		t.Run(how, func(t *testing.T) {
			st, dir, sync := syncedBrain(t, map[string]string{"acme/webhook-retries": retriesNote})
			if _, _, err := (memory.Brain{Store: st}).Correct("phone", from, "Five times.", false); err != nil {
				t.Fatal(err)
			}
			sync()
			here := filepath.Join(dir, "acme", "webhook-retries.md")
			text, _ := os.ReadFile(here)
			writeAgain(t, st, from, "They go five times.")
			to := filepath.Join(dir, filepath.FromSlash(m.to)+".md")
			os.MkdirAll(filepath.Dir(to), 0o755)
			os.WriteFile(to, []byte(m.text(string(text))), 0o644)
			os.Remove(here)
			sessionEnds(t, dir)
			if _, err := st.BrainFile("projects/" + m.to + ".md"); !errors.Is(err, store.ErrNotFound) {
				t.Errorf("a copy without its words went up beside the note: %v", err)
			}
			if w, _ := st.WordsOn(from); w == nil || w.State != store.WordsDone {
				t.Errorf("the words of the note kamar has = %+v", w)
			}
			out := sync()
			w, err := st.WordsOn("projects/" + m.to + ".md")
			if err != nil || w == nil || w.Said != "Five times." || w.State != store.WordsWaiting {
				t.Fatalf("the words where it moved it, with them in front = %+v, %v\n%s", w, err, out)
			}
			if _, err := st.BrainFile(from); !errors.Is(err, store.ErrNotFound) {
				t.Errorf("the note is where it was too: %v", err)
			}
			writeAgain(t, st, w.Path, "They go five times, all right.")
			if f, _ := st.BrainFile(w.Path); !strings.Contains(string(f.Content), "all right.") || strings.Contains(string(f.Content), "It said before") {
				t.Errorf("written again there =\n%s", f.Content)
			}
		})
	}
}
