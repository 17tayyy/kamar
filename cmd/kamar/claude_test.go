package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/remote"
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

func TestClaudeRunsAsStrange(t *testing.T) {
	args, err := claudeArgs("/home/u/it's/kamar", remote.Terminal{Conversation: "c1", System: "You are Strange.", Model: "opus"}, false)
	if err != nil {
		t.Fatal(err)
	}
	flag := func(name string) string {
		i := slices.Index(args, name)
		if i < 0 || i+1 >= len(args) {
			t.Fatalf("no %s in %q", name, args)
		}
		return args[i+1]
	}
	if flag("--tools") != "" || flag("--allowedTools") != "mcp__kamar" || flag("--system-prompt") != "You are Strange." ||
		flag("--setting-sources") != "project" || flag("--model") != "opus" || !slices.Contains(args, "--strict-mcp-config") || slices.Contains(args, "--effort") || slices.Contains(args, "--remote-control") {
		t.Errorf("args: %q", args)
	}
	if rc, _ := claudeArgs("kamar", remote.Terminal{Conversation: "c1"}, true); !slices.Contains(rc, "--remote-control") {
		t.Errorf("with Remote Control: %q", rc)
	}
	var servers struct {
		MCPServers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(flag("--mcp-config")), &servers); err != nil {
		t.Fatal(err)
	}
	if k := servers.MCPServers["kamar"]; k.Command != "/home/u/it's/kamar" || !slices.Equal(k.Args, []string{"claude", "bridge", "c1"}) {
		t.Errorf("kamar's tools: %+v", servers)
	}
	if s := flag("--settings"); !strings.Contains(s, `'/home/u/it'\\''s/kamar' claude news 'c1'`) || !strings.Contains(s, `"autoMemoryEnabled":false`) {
		t.Errorf("settings: %s", s)
	}
}
