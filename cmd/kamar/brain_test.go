package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	wongmemory "github.com/17tayyy/wong/memory"

	"github.com/17tayyy/kamar/internal/api"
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
