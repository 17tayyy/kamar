package notifier

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestShowHandsTitleAndBodyToTheCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake notifier is a shell script")
	}
	dir := t.TempDir()
	logf := filepath.Join(dir, "shown")
	bin := filepath.Join(dir, "notifier")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '%s|%s|%s' \"$1\" \"$2\" \"$3\" > "+logf+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Show(context.Background(), bin+" --urgent", "A title", "a body; $(rm -rf x)"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(logf); string(b) != "--urgent|A title|a body; $(rm -rf x)" {
		t.Errorf("the notifier got %q", b)
	}
}
