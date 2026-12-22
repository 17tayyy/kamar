package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/api"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/remote"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
)

func TestTheHooksSyncTheBrainWithKamar(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".state"))
	t.Setenv("WONG_BRAIN", "")
	t.Setenv("LINEAR_API_KEY", "")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	conf := config.Fixed(config.Config{})
	srv := httptest.NewServer((&api.Server{Store: st, Data: t.TempDir(), Config: conf, Strange: &strange.Strange{Store: st, Config: conf}}).Handler())
	defer srv.Close()
	_, token, _ := st.AddDevice("desk (worker)")
	st.SetFlag("brain_check", `{"notes": 2, "findings": [{"note": "projects/acme/c.md", "severity": "stale", "ref": "acme/api/old.go", `+
		`"message": "deleted or moved in abc1234 on 2026-11-10, after the note was last updated on 2026-11-01"}]}`)
	cfg := filepath.Join(home, ".config", "kamar")
	os.MkdirAll(cfg, 0o700)
	os.WriteFile(filepath.Join(cfg, "worker.yaml"), []byte("server: "+srv.URL+"\nmachine: desk\nslots: 1\ntoken: "+token+"\n"), 0o600)
	repo := filepath.Join(home, "acme", "api")
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	os.WriteFile(filepath.Join(cfg, "repos.yaml"), []byte("acme:\n  - "+repo+"\n"), 0o644)
	brain := filepath.Join(home, ".wong")
	note := func(name string) string {
		return "---\nname: " + name + "\ndescription: d\nkind: decision\nscope: project:acme\ntags: [deploy]\nsources: [file:api/" + name + ".go]\n---\n\n" + name + "-subject.\n"
	}
	os.MkdirAll(filepath.Join(brain, "me"), 0o755)
	os.MkdirAll(filepath.Join(brain, "projects", "acme"), 0o755)
	os.WriteFile(filepath.Join(brain, "projects", "acme", "MEMORY.md"), []byte("- [b](b.md) — d\n"), 0o644)
	if _, err := st.PutBrain("projects/acme/c.md", []byte(note("c")), "", "app", "edit"); err != nil {
		t.Fatal(err)
	}

	input := `{"session_id": "s1", "cwd": "` + repo + `"}`
	// In an agent of a kamar task, which loads the user's plugins, the hooks neither sync the brain nor say anything.
	t.Setenv(agent.InFactory, "1")
	os.WriteFile(filepath.Join(brain, "projects", "acme", "f.md"), []byte(note("f")), 0o644)
	for _, kind := range []string{"session-start", "user-prompt-submit", "pre-tool-use", "post-tool-use", "session-end"} {
		if out, err := runWithInput(t, input, "hook", kind); err != nil || out != "" {
			t.Errorf("%s in a task's agent: %v\n%s", kind, err, out)
		}
	}
	if _, err := os.Stat(filepath.Join(brain, "projects", "acme", "c.md")); err == nil {
		t.Error("the session start of a task's agent brought down what kamar has")
	}
	if _, err := st.BrainFile("projects/acme/f.md"); err == nil {
		t.Error("the session end of a task's agent sent up what changed here")
	}
	os.Remove(filepath.Join(brain, "projects", "acme", "f.md"))
	t.Setenv(agent.InFactory, "")
	out, err := runWithInput(t, input, "hook", "session-start")
	if err != nil || !strings.Contains(out, `kamar: this session's memory is the brain's project "acme" (~/.wong/projects/acme).`) ||
		!strings.Contains(out, "1 finding says notes of this project's memory contradict their sources") ||
		!strings.Contains(out, "- projects/acme/c.md: acme/api/old.go deleted or moved in abc1234") {
		t.Fatalf("session start: %v\n%s", err, out)
	}
	if got, err := os.ReadFile(filepath.Join(brain, "projects", "acme", "c.md")); err != nil || string(got) != note("c") {
		t.Errorf("the session start did not bring down what kamar has: %v", err)
	}

	os.WriteFile(filepath.Join(brain, "projects", "acme", "d.md"), []byte(note("d")), 0o644)
	if out, err := runWithInput(t, input, "hook", "session-end"); err != nil || out != "" {
		t.Fatalf("session end: %v\n%s", err, out)
	}
	if f, err := st.BrainFile("projects/acme/d.md"); err != nil || string(f.Content) != note("d") {
		t.Errorf("the session end did not send up what changed here: %v", err)
	}

	unsourced := strings.Replace(note("e"), "sources: [file:api/e.go]\n", "", 1)
	os.WriteFile(filepath.Join(brain, "projects", "acme", "e.md"), []byte(unsourced), 0o644)
	if _, err := runWithInput(t, input, "hook", "session-end"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.BrainFile("projects/acme/e.md"); err == nil {
		t.Error("a decision without sources went up to kamar's server")
	}
	if got, err := os.ReadFile(filepath.Join(brain, "projects", "acme", "e.md")); err != nil || string(got) != unsourced {
		t.Errorf("the note kamar's server refused is gone from this computer: %v", err)
	}
}

func TestTheHooksTellWhatKamarsServerFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/brain/upkeep" || r.Header.Get("Authorization") != "Bearer t" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"items": [
			{"path": "projects/acme/b.md", "waiting": true, "findings": [{"severity": "stale", "ref": "ENG-1", "message": "Done since 2026-11-01"}]},
			{"path": "me/c.md", "findings": [{"severity": "review", "ref": "app/x.go", "message": "not found"}]},
			{"path": "projects/other/d.md", "findings": [{"severity": "stale", "ref": "release", "message": "released"}]}
		]}`))
	}))
	defer srv.Close()
	h := &hookServer{sync: brainSync{client: remote.Client{Server: srv.URL, Token: "t"}}}
	found, waiting, err := h.Findings(t.Context(), "acme")
	if err != nil || len(found) != 2 || found[0].Note != "projects/acme/b.md" || found[0].Severity != "stale" || found[1].Note != "me/c.md" ||
		len(waiting) != 1 || waiting[0] != "projects/acme/b.md" {
		t.Errorf("Findings = %+v, %v, %v", found, waiting, err)
	}
	if found, _, _ := h.Findings(t.Context(), ""); len(found) != 3 || !found[2].Deploy() {
		t.Errorf("every finding = %+v", found)
	}
}
