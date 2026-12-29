package notifier

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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

func TestWSLHandsTheNoticeToWindows(t *testing.T) {
	t.Setenv("WSLENV", "PATH/l")
	if got := wslenv(); got != "PATH/l:KAMAR_NOTICE_TITLE:KAMAR_NOTICE_BODY" {
		t.Errorf("WSLENV is %q", got)
	}
	t.Setenv("WSL_DISTRO_NAME", "Ubuntu")
	if !InWSL() {
		t.Error("WSL_DISTRO_NAME set and not in WSL")
	}
}

func TestTheNoticeTravelsToWindowsAsBase64OfItsUTF8(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake notifier is a shell script")
	}
	dir := t.TempDir()
	logf := filepath.Join(dir, "env")
	bin := filepath.Join(dir, "notifier")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '%s|%s' \"$KAMAR_NOTICE_TITLE\" \"$KAMAR_NOTICE_BODY\" > "+logf+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Show(context.Background(), bin, "Un trabajo te pregunta · demo", "¿Sí o no?"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(logf)
	title, body, _ := strings.Cut(string(b), "|")
	for _, p := range []struct{ got, want string }{{title, "Un trabajo te pregunta · demo"}, {body, "¿Sí o no?"}} {
		if d, err := base64.StdEncoding.DecodeString(p.got); err != nil || string(d) != p.want {
			t.Errorf("Windows would read %q (%v), not %q", d, err, p.want)
		}
	}
}
