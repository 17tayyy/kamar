package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/api"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
)

// toolUse runs the hook before a tool of a session, as Claude Code does, and gives what it answered.
func toolUse(t *testing.T, repo, session, tool string, input map[string]string) string {
	t.Helper()
	in, _ := json.Marshal(map[string]any{"session_id": session, "cwd": repo, "hook_event_name": "PreToolUse", "tool_name": tool, "tool_input": input})
	out, err := executeIn(t, string(in), "hook", "pre-tool-use")
	if err != nil {
		t.Fatalf("pre-tool-use %s: %v\n%s", tool, err, out)
	}
	return out
}

func TestASessionKeepsTheNotesItReadAndWhetherTheMessagesHookGaveThem(t *testing.T) {
	repo, brain := shelfWorld(t, "")
	db := t.TempDir()
	st, err := store.Open(filepath.Join(db, "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	conf := config.Fixed(config.Config{})
	srv := httptest.NewServer((&api.Server{Store: st, Data: t.TempDir(), Config: conf, Strange: &strange.Strange{Store: st, Config: conf}}).Handler())
	defer srv.Close()
	_, token, _ := st.AddDevice("desk (worker)")
	if err := os.WriteFile(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "kamar", "worker.yaml"),
		[]byte("server: "+srv.URL+"\nmachine: desk\nslots: 1\ntoken: "+token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(brain, "projects", "shop", "MEMORY.md"), []byte("- [Weekly review](weekly-review.md)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	note := func(name string) string { return filepath.Join(brain, "projects", "shop", name+".md") }
	const secret = "the payments webhook gives a 401 since the card of Ada Lovelace ended in 4242"

	if got := say(t, repo, "s1", secret); !strings.Contains(got, "payments-webhook-signature") {
		t.Fatalf("the message brought no note on the webhook:\n%s", got)
	}
	toolUse(t, repo, "s1", "Read", map[string]string{"file_path": note("payments-webhook-signature")})
	toolUse(t, repo, "s1", "Read", map[string]string{"file_path": note("payments-webhook-signature")})
	if got := toolUse(t, repo, "s1", "Edit", map[string]string{"file_path": filepath.Join(repo, "app", "billing", "invoice.py")}); !strings.Contains(got, "billing-migrations") {
		t.Fatalf("editing app/billing told nothing of its note:\n%s", got)
	}
	toolUse(t, repo, "s1", "Read", map[string]string{"file_path": note("billing-migrations")})
	toolUse(t, repo, "s1", "mcp__plugin_kamar_kamar__read_note", map[string]string{"note": "weekly-review"})
	toolUse(t, repo, "s1", "Grep", map[string]string{"pattern": "logging", "path": filepath.Join(brain, "projects")})
	toolUse(t, repo, "s1", "Read", map[string]string{"file_path": note("logging-00")})
	if out, err := executeIn(t, `{"session_id": "s1", "cwd": "`+repo+`"}`, "hook", "session-end"); err != nil {
		t.Fatalf("session end: %v\n%s", err, out)
	}

	reads, err := st.NoteReads(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]store.NoteRead{}
	for _, r := range reads {
		t.Logf("read %s: via %s, the messages' hook gave it before: %v", r.Path, r.Via, r.Prompted)
		got[r.Path] = r
	}
	want := map[string]store.NoteRead{
		"projects/shop/payments-webhook-signature.md": {Via: "prompt", Prompted: true},
		"projects/shop/billing-migrations.md":         {Via: "file"},
		"projects/shop/weekly-review.md":              {Via: "index"},
		"projects/shop/logging-00.md":                 {Via: "search"},
	}
	if len(reads) != len(want) {
		t.Errorf("the server keeps %d reads, want %d, each note once", len(reads), len(want))
	}
	for p, w := range want {
		if r, ok := got[p]; !ok || r.Via != w.Via || r.Prompted != w.Prompted || r.At.IsZero() {
			t.Errorf("%s: %+v, want via %s and prompted %v", p, r, w.Via, w.Prompted)
		}
	}

	for _, dir := range []string{filepath.Join(brain, ".kamar"), db} {
		filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			data, _ := os.ReadFile(p)
			for _, piece := range []string{"Ada Lovelace", "4242", "since the card"} {
				if strings.Contains(string(data), piece) {
					t.Errorf("%s keeps what the user said, %q", p, piece)
				}
			}
			return nil
		})
	}
	if left, _ := os.ReadDir(filepath.Join(brain, ".kamar", "reads")); len(left) != 0 {
		t.Errorf("the session's reads stay on the computer after it ended: %v", left)
	}
}

func TestASessionOnAComputerWithoutAServerKeepsItsReadsInItsOwnKamar(t *testing.T) {
	repo, brain := shelfWorld(t, "")
	note := filepath.Join(brain, "projects", "shop", "weekly-review.md")
	end := func(session string) {
		t.Helper()
		if out, err := executeIn(t, `{"session_id": "`+session+`", "cwd": "`+repo+`"}`, "hook", "session-end"); err != nil {
			t.Fatalf("session end: %v\n%s", err, out)
		}
	}
	toolUse(t, repo, "s1", "Read", map[string]string{"file_path": note})
	end("s1")
	if left, _ := os.ReadDir(filepath.Join(brain, ".kamar", "reads")); len(left) != 1 {
		t.Fatalf("without a kamar here, the read is not kept for later: %v", left)
	}

	st, err := store.Open(filepath.Join(os.Getenv("KAMAR_DATA"), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	toolUse(t, repo, "s2", "mcp__plugin_kamar_kamar__read_note", map[string]string{"note": "billing-migrations"})
	end("s2")

	st, err = store.Open(filepath.Join(os.Getenv("KAMAR_DATA"), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	reads, err := st.NoteReads(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range reads {
		t.Logf("kept in this computer's kamar: %s, via %s", r.Path, r.Via)
	}
	if len(reads) != 2 {
		t.Errorf("this computer's kamar keeps %d reads, want the two sessions'", len(reads))
	}
	if left, _ := os.ReadDir(filepath.Join(brain, ".kamar", "reads")); len(left) != 0 {
		t.Errorf("reads left once kept: %v", left)
	}
}
