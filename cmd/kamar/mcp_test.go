package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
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
