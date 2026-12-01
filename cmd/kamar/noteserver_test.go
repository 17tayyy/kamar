package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/api"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
)

// linearOnTheServer has this computer, without a Linear key, connected to a kamar server that reads a Linear where
// ENG-1 is in progress, ENG-2 was done just now and asking for ENG-3 fails; with keyed false, the server has no Linear key either.
func linearOnTheServer(t *testing.T, keyed bool) {
	t.Helper()
	// Closed past the end of tomorrow in any time zone: a verify counts what closed on the day it marks as checked.
	closed := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)
	lin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Query     string
			Variables struct{ Numbers []int }
		}
		_ = json.NewDecoder(r.Body).Decode(&q)
		if strings.Contains(q.Query, "teams(") {
			w.Write([]byte(`{"data":{"teams":{"nodes":[{"key":"ENG"}]}}}`))
			return
		}
		if slices.Contains(q.Variables.Numbers, 3) {
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}
		var nodes []string
		if slices.Contains(q.Variables.Numbers, 1) {
			nodes = append(nodes, `{"identifier":"ENG-1","state":{"name":"In Progress","type":"started"}}`)
		}
		if slices.Contains(q.Variables.Numbers, 2) {
			nodes = append(nodes, fmt.Sprintf(`{"identifier":"ENG-2","completedAt":%q,"state":{"name":"Done","type":"completed"}}`, closed))
		}
		w.Write([]byte(`{"data":{"issues":{"nodes":[` + strings.Join(nodes, ",") + `]}}}`))
	}))
	t.Cleanup(lin.Close)

	path := workerHome(t)
	t.Setenv("XDG_STATE_HOME", filepath.Join(filepath.Dir(path), "state"))
	t.Setenv("LINEAR_API_KEY", "")
	conf := config.Fixed(config.Config{})
	server, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Close() })
	key := func() (string, error) { return "lin", nil }
	if !keyed {
		key = func() (string, error) { return "", os.ErrNotExist }
	}
	srv := httptest.NewServer((&api.Server{Store: server, Data: t.TempDir(), Config: conf,
		Sources: map[string]api.Source{"linear": api.LinearIssues{Config: conf, Key: key, URL: lin.URL}}}).Handler())
	t.Cleanup(srv.Close)
	_, token, err := server.AddDevice("desk (worker)")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("server: "+srv.URL+"\nmachine: desk\nslots: 1\ntoken: "+token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func linearNotes(t *testing.T) string {
	t.Helper()
	brain := t.TempDir()
	for rel, content := range map[string]string{
		"projects/acme/pager.md":  "---\nname: pager\ndescription: the pager pages twice\nkind: project\nscope: project:acme\n---\nENG-1 fixes the pager.\n",
		"projects/acme/logger.md": "---\nname: logger\ndescription: the logger bump\nkind: project\nscope: project:acme\n---\nThe logger bump in ENG-2 is still pending.\n",
		"projects/acme/queue.md":  "---\nname: queue\ndescription: the queue\nkind: project\nscope: project:acme\n---\nENG-3 drains the queue.\n",
		"projects/acme/MEMORY.md": "- [Pager](pager.md) · [Logger](logger.md) · [Queue](queue.md) — three notes\n",
	} {
		path := filepath.Join(brain, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return brain
}

func TestNoteVerifyReadsLinearThroughTheServer(t *testing.T) {
	linearOnTheServer(t, true)
	brain := linearNotes(t)

	out, err := run(t, "--brain", brain, "note", "verify", "pager", "--source", "linear:ENG-1")
	if err != nil {
		t.Fatalf("verify of a note citing an open issue: %v\n%s", err, out)
	}
	got, _ := os.ReadFile(filepath.Join(brain, "projects/acme/pager.md"))
	if !strings.Contains(string(got), "sources:\n  - linear:ENG-1\nverified: "+time.Now().Format(time.DateOnly)+"\n") {
		t.Errorf("note = %s", got)
	}

	path := filepath.Join(brain, "projects/acme/logger.md")
	before, _ := os.ReadFile(path)
	out, err = run(t, "--brain", brain, "note", "verify", "logger", "--source", "linear:ENG-2")
	if err == nil || !strings.Contains(err.Error(), "still has 1 findings") || !strings.Contains(out, `ENG-2  Done since`) {
		t.Errorf("verify of a note that has a closed issue open: %v\n%s", err, out)
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Errorf("note changed after a refused verify:\n%s", after)
	}
}

func TestNoteVerifyWithoutLinearRefusesAsBefore(t *testing.T) {
	const refusal = "the note cites Linear issues and this machine cannot read Linear: set LINEAR_API_KEY to a personal API key, or save one in kamar's Linear key file"
	for _, c := range []struct {
		name      string
		connected bool
	}{{"not connected", false}, {"a server without a Linear key", true}} {
		t.Run(c.name, func(t *testing.T) {
			if c.connected {
				linearOnTheServer(t, false)
			} else {
				workerHome(t)
				t.Setenv("LINEAR_API_KEY", "")
			}
			brain := linearNotes(t)
			path := filepath.Join(brain, "projects/acme/pager.md")
			before, _ := os.ReadFile(path)
			if _, err := run(t, "--brain", brain, "note", "verify", "pager", "--source", "linear:ENG-1"); err == nil || err.Error() != refusal {
				t.Errorf("verify = %v", err)
			}
			if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
				t.Errorf("note changed after a refused verify:\n%s", after)
			}
		})
	}
}

func TestNoteVerifySaysWhenTheServerCouldNotReadLinear(t *testing.T) {
	linearOnTheServer(t, true)
	brain := linearNotes(t)
	path := filepath.Join(brain, "projects/acme/queue.md")
	before, _ := os.ReadFile(path)

	_, err := run(t, "--brain", brain, "note", "verify", "queue", "--source", "linear:ENG-3")
	if err == nil || !strings.HasPrefix(err.Error(), "kamar's server could not read the note's Linear issues: the server:") || strings.Contains(err.Error(), "LINEAR_API_KEY") {
		t.Errorf("verify = %v", err)
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Errorf("note changed after a refused verify:\n%s", after)
	}
}
