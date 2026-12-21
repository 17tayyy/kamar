package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/vault"
)

func TestTheBridgeAnswersEveryRequest(t *testing.T) {
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n\n" +
		`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n" +
		`{"jsonrpc":"2.0","id":"two","method":"tools/call"}` + "\n")
	var out bytes.Buffer
	err := bridge(context.Background(), in, &out, func(_ context.Context, m []byte) ([]byte, error) {
		switch {
		case bytes.Contains(m, []byte(`"id":1`)):
			return []byte(`{"jsonrpc":"2.0","id":1,"result":{}}`), nil
		case bytes.Contains(m, []byte("notifications")):
			return nil, nil
		}
		return nil, errors.New("unreachable")
	})
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("want an answer per request, got %q", out.String())
	}
	got := strings.Join(lines, "\n")
	if !strings.Contains(got, `{"jsonrpc":"2.0","id":1,"result":{}}`) || !strings.Contains(got, `"id":"two"`) || !strings.Contains(got, "kamar's server: unreachable") {
		t.Errorf("answers: %s", got)
	}
}

// TestTheToolsOfThisComputersKamarKnowTheKeyOfAnAccount has kamar mcp, which serves no app, choose an account with an
// API key, and tell no plan while the tasks go with it.
func TestTheToolsOfThisComputersKamarKnowTheKeyOfAnAccount(t *testing.T) {
	workerHome(t)
	data := t.TempDir()
	t.Setenv("KAMAR_DATA", data)
	conf := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "kamar", "kamar.yaml")
	if err := os.MkdirAll(filepath.Dir(conf), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(conf, []byte("claude_accounts:\n  - folder: ~/.claude-api\n    kind: api_key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	here, err := store.Open(filepath.Join(data, "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer here.Close()
	v := &vault.Vault{DB: here.DB(), KeyFile: filepath.Join(data, "vault.key")}
	if err := v.Set("claude-account:~/.claude-api", "ANTHROPIC_API_KEY", plantedValue); err != nil {
		t.Fatal(err)
	}
	if err := here.SetUsage(agent.Usage{Status: "allowed", FiveHour: agent.Window{Utilization: 0.5, ResetsAt: time.Now().Add(time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	call := func(tool, args string) string {
		out, err := executeIn(t, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+tool+`","arguments":`+args+`}}`+"\n", "mcp", "--local")
		if err != nil || strings.Contains(out, plantedValue) || strings.Contains(out, `"isError":true`) {
			t.Fatalf("%s = %v\n%s", tool, err, out)
		}
		return out
	}
	if out := call("status", `{}`); !strings.Contains(out, "five_hour_used_percent") {
		t.Errorf("with the subscription, status tells no plan: %s", out)
	}
	if out := call("set_account", `{"computer":"server","tasks":"~/.claude-api"}`); strings.Contains(out, "it has not its API key") || !strings.Contains(out, "api_key") {
		t.Errorf("set_account = %s", out)
	}
	if out := call("status", `{}`); strings.Contains(out, "five_hour_used_percent") {
		t.Errorf("with the API key, status tells a plan: %s", out)
	}
}
