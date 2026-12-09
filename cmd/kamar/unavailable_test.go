package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
)

// kamar run says what Claude Code lacks, and how to fix it, and fails, when it is not installed or not signed in.
func TestRunSaysWhatClaudeCodeLacks(t *testing.T) {
	src := source(t)
	t.Setenv("KAMAR_DATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	signedOut := filepath.Join(t.TempDir(), "claude")
	script := `#!/bin/sh
case " $* " in *" --input-format stream-json "*) IFS= read -r line ;; *) cat > /dev/null ;; esac
echo '{"type":"result","subtype":"success","is_error":true,"result":"Not logged in · Please run /login","session_id":"s-1","num_turns":1}'
`
	if err := os.WriteFile(signedOut, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, bin string
		want      error
	}{
		{"not installed", filepath.Join(t.TempDir(), "claude"), agent.ErrNotInstalled},
		{"not signed in", signedOut, agent.ErrSignedOut},
	} {
		out, err := execute(t, "run", "--repo", src, "--task", "Add done.txt", "--claude", c.bin, "--author", "Ada <ada@example.com>")
		if !errors.Is(err, errQuiet) || !strings.Contains(out, "\nneeds a human: "+c.want.Error()+"\n") || strings.Contains(out, "\ndone\n") {
			t.Errorf("%s: %v\n%s", c.name, err, out)
		}
	}
}
