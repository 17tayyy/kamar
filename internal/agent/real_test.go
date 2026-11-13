package agent

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestRealClaude runs the claude on PATH, and spends a little of its plan: it runs only with KAMAR_REAL_CLAUDE=1.
func TestRealClaude(t *testing.T) {
	if os.Getenv("KAMAR_REAL_CLAUDE") != "1" {
		t.Skip("set KAMAR_REAL_CLAUDE=1 to run the real claude")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("banana split\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var log bytes.Buffer
	res, err := Runner{}.Run(ctx, Spec{Dir: dir, Prompt: "Read hello.txt and reply with its first word only, lowercase.",
		Tools: []string{"Read"}, Allowed: []string{"Read"}, MaxTurns: 3, Log: &log})
	if err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	if res.IsError || res.Text != "banana" || res.SessionID == "" || res.Usage.SevenDay.ResetsAt.IsZero() {
		t.Errorf("result = %+v", res)
	}
	t.Logf("took %s, %d turns, plan at %.0f%% of 5 h and %.0f%% of the week", res.Duration, res.Turns,
		100*res.Usage.FiveHour.Utilization, 100*res.Usage.SevenDay.Utilization)
}
