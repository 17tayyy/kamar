package main

import (
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/api"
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
	srv := httptest.NewServer((&api.Server{Store: st, Data: t.TempDir(), DeepgramKey: func() (string, error) { return "", errors.New("none") }}).Handler())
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
	if err != nil || !strings.Contains(out, "0 down, 3 up") || !strings.Contains(out, "me/secret.md stays here") {
		t.Fatalf("the first sync: %v\n%s", err, out)
	}
	files, _ := st.BrainFiles()
	var paths []string
	for _, f := range files {
		paths = append(paths, f.Path)
	}
	if strings.Join(paths, " ") != "me/MEMORY.md me/a.md projects/k/b.md" {
		t.Errorf("kamar got %v", paths)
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

	// A note approved in the app and one written here change the shelf's index on both sides: both lines stay.
	idx, _ := st.BrainFile("me/MEMORY.md")
	st.PutBrain("me/approved.md", []byte(note("approved", "from the app")), "", "app", "approve")
	st.PutBrain("me/MEMORY.md", []byte(string(idx.Content)+"- [approved](approved.md) — d\n"), idx.Sha, "app", "approve")
	write("me/c.md", note("c", "written here"))
	write("me/MEMORY.md", "- [a](a.md) — d\n- [c](c.md) — d\n")
	out, err = execute(t, "brain", "sync", "--dir", brain)
	if err != nil || !strings.Contains(out, "both lists are joined") {
		t.Fatalf("a sync where the index changed on both sides: %v\n%s", err, out)
	}
	want := "- [a](a.md) — d\n- [c](c.md) — d\n- [approved](approved.md) — d\n"
	if got, _ := os.ReadFile(filepath.Join(brain, "me/MEMORY.md")); string(got) != want {
		t.Errorf("the joined index here =\n%s", got)
	}
	if idx, _ := st.BrainFile("me/MEMORY.md"); string(idx.Content) != want {
		t.Errorf("the joined index on kamar =\n%s", idx.Content)
	}
}
