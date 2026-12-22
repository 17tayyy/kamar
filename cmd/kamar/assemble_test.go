package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/everyfield"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/linear"
	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/queue"
)

// here is a kamar of its own on this computer, with yaml as its kamar.yaml.
func here(t *testing.T, yaml string) *kamar {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("KAMAR_DATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := os.MkdirAll(filepath.Join(dir, "kamar"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "kamar", "kamar.yaml"), []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	k, err := open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { k.Close() })
	return k
}

func TestTheLocalMCPListsTheIssues(t *testing.T) {
	k := here(t, "repos:\n  - source: /code/api\n    linear:\n      team: ENG\n")
	key, err := linear.KeyFile()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(key, []byte("lin_api_x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var title atomic.Value
	title.Store("Retry the webhook")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Slower than the session that asked takes to end.
		time.Sleep(200 * time.Millisecond)
		fmt.Fprintf(w, `{"data":{"issues":{"nodes":[{"id":"u1","identifier":"ENG-1","title":%q,"description":"It gives up.","url":"u",
			"updatedAt":"2026-11-16T10:00:00Z","team":{"key":"ENG"},"state":{"name":"Todo","type":"unstarted"},"labels":{"nodes":[]}}]}}}`, title.Load())
	}))
	defer srv.Close()
	t.Setenv(linear.EndpointEnv, srv.URL)
	if got := tool(t, "", "list_issues", `{}`); !strings.Contains(got, `"ENG-1"`) || !strings.Contains(got, "Retry the webhook") {
		t.Errorf("list_issues = %s", got)
	}

	// Once what it read is old it answers it still and reads it again, which the session that ends at once keeps.
	const kept = "issues:linear:ENG"
	c, ok, err := k.store.Cached(kept)
	if err != nil || !ok {
		t.Fatalf("the issues were not kept: %v", err)
	}
	c.At = time.Now().Add(-time.Hour)
	if err := k.store.SetCached(kept, c); err != nil {
		t.Fatal(err)
	}
	title.Store("Retry the webhook twice")
	tool(t, "", "list_issues", `{}`)
	if got := tool(t, "", "list_issues", `{}`); !strings.Contains(got, "Retry the webhook twice") {
		t.Errorf("the next session still reads the old issues: %s", got)
	}
}

func TestTheLocalMCPSaysThePlansLimitsOfKamarServe(t *testing.T) {
	k := here(t, "repos:\n  - source: /code/api\n")
	if err := k.store.SetUsage(agent.Usage{Status: "allowed", FiveHour: agent.Window{Utilization: 0.31}}); err != nil {
		t.Fatal(err)
	}
	limits := func() (five, week int) {
		var v struct {
			Plan struct {
				FiveHour int `json:"five_hour_pause_percent"`
				Week     int `json:"week_pause_percent"`
			} `json:"plan"`
		}
		if err := json.Unmarshal([]byte(tool(t, "", "status", `{}`)), &v); err != nil {
			t.Fatal(err)
		}
		return v.Plan.FiveHour, v.Plan.Week
	}
	if five, week := limits(); five != plan.DefaultPause || week != plan.DefaultPause {
		t.Errorf("before kamar serve ever ran, status says %d and %d", five, week)
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	w := &queue.Worker{Exec: queue.Exec{Store: k.store}, Pause: plan.Limits{FiveHour: 0.8, SevenDay: 0.7}}
	if err := w.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if five, week := limits(); five != 80 || week != 70 {
		t.Errorf("with kamar serve stopping at 80 and 70, status says %d and %d", five, week)
	}
}

// onlyInServe are what the MCP server of kamar serve has and one of a command does not: its updates and when it
// started, and an agent that outlasts the command, for which add_repo says kamar serve does it.
var onlyInServe = []string{"Update", "Started", "Detect"}

// ofTheSession are what kamar mcp says of the session it serves, and what is left unset unless a test or a project's
// scope says it.
var ofTheSession = []string{"Session", "InChat", "Task", "Watching", "Project", "PublishWait"}

// A field added to mcp.Server has to be given in apps, for kamar serve and kamar mcp alike, or said here to be of one.
func TestTheLocalMCPServerIsGivenAllItsToolsTake(t *testing.T) {
	k := here(t, "")
	cfg, err := config.Open("")
	if err != nil {
		t.Fatal(err)
	}
	apps, err := k.local(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range everyfield.Empty(apps.Tools) {
		if !slices.Contains(onlyInServe, field) && !slices.Contains(ofTheSession, field) {
			t.Errorf("mcp.Server.%s: the kamar mcp of this computer is not given it", field)
		}
	}
}

// kamar run, sync, publish and serve all take from exec what kamar.yaml and the vault say of a task's repository.
func TestTheTasksOfEveryCommandRunAsKamarYAMLSays(t *testing.T) {
	k := here(t, "address: https://kamar.example.com\nrounds: 4\nstrange:\n  language: español\nrepos:\n  - source: /code/api\n    setup: make setup\n    verify: run it\n    public: true\n")
	cfg, err := config.Open("")
	if err != nil {
		t.Fatal(err)
	}
	if err := k.vault().Set("/code/api", "API_KEY", "a secret value"); err != nil {
		t.Fatal(err)
	}
	e := k.exec(cfg, factory.Factory{})
	if e.SetupFor("/code/api") != "make setup" || e.VerifyFor("/code/api") != "run it" || !e.PublicFor("/code/api") || e.PublicFor("/code/web") ||
		e.SecretsFor("/code/api")["API_KEY"] != "a secret value" {
		t.Error("a task does not run as kamar.yaml says of its repository")
	}
	if f := e.Factory; f.Rounds() != 4 || f.Language() != "español" || f.Address() != "https://kamar.example.com" || f.Data != k.data {
		t.Errorf("the factory takes %d rounds, in %q, at %q", f.Rounds(), f.Language(), f.Address())
	}
}
