package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/store"
)

func TestPauseAndResumeOneComputerFromTheCommandLine(t *testing.T) {
	t.Setenv("KAMAR_DATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	k, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	d, _, err := k.store.AddDevice("desk")
	if err != nil {
		t.Fatal(err)
	}
	if err := k.store.SetMachine(d.ID, "desk", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := k.store.Add(store.Task{Source: "/src", Text: "one", Machine: "desk"}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := k.store.ClaimFor("desk", d.ID); !ok || err != nil {
		t.Fatalf("the desk took nothing: %v", err)
	}
	if out, err := execute(t, "pause", "--machine", "desk"); err != nil || !strings.Contains(out, "the tasks it runs end first") {
		t.Errorf("pause = %q, %v", out, err)
	}
	if p, paused, _ := k.store.MachinePaused("desk", time.Now()); !paused || p.Stop || !p.Until.IsZero() {
		t.Errorf("paused as %+v, %v", p, paused)
	}
	if out, err := execute(t, "pause", "--machine", "desk", "--now", "--until", "tomorrow"); err != nil || !strings.Contains(out, "the task it runs stops now") {
		t.Errorf("pause --now = %q, %v", out, err)
	}
	if p, _, _ := k.store.MachinePaused("desk", time.Now()); !p.Stop || p.Until.Local().Hour() != 8 {
		t.Errorf("paused until tomorrow as %+v", p)
	}
	if paused, _, _ := k.store.Paused(); paused {
		t.Error("it paused the whole queue")
	}
	if out, err := execute(t, "resume", "--machine", "desk"); err != nil || out != "desk takes tasks again\n" {
		t.Errorf("resume = %q, %v", out, err)
	}
	if _, paused, _ := k.store.MachinePaused("desk", time.Now()); paused {
		t.Error("still paused")
	}
	if _, err := execute(t, "pause", "--now"); err == nil {
		t.Error("pause --now took no computer")
	}
	if paused, _, _ := k.store.Paused(); paused {
		t.Error("pause --now with no computer paused the whole queue")
	}
}

// Typed on the server, whose clock may be another, the hour is the user's.
func TestAPauseTypedOnTheServerEndsByTheUsersClock(t *testing.T) {
	t.Setenv("KAMAR_DATA", t.TempDir())
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := os.MkdirAll(filepath.Join(dir, "kamar"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "kamar", "kamar.yaml"), []byte("strange:\n  zone: Pacific/Kiritimati\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	k, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	d, _, err := k.store.AddDevice("desk")
	if err != nil {
		t.Fatal(err)
	}
	if err := k.store.SetMachine(d.ID, "desk", 1); err != nil {
		t.Fatal(err)
	}
	if out, err := execute(t, "pause", "--machine", "desk", "--until", "18:30"); err != nil || !strings.Contains(out, " 18:30: ") {
		t.Errorf("pause = %q, %v", out, err)
	}
	there := time.FixedZone("there", 14*60*60)
	if p, _, _ := k.store.MachinePaused("desk", time.Now()); p.Until.In(there).Format("15:04") != "18:30" {
		t.Errorf("paused until %s", p.Until.In(there))
	}
}

func TestAConnectedComputerPausesOneOnTheServer(t *testing.T) {
	server, here := connectedToAServer(t)
	ds, err := server.Devices()
	if err != nil || len(ds) != 1 {
		t.Fatalf("the devices: %+v, %v", ds, err)
	}
	if err := server.SetMachine(ds[0].ID, "desk", 1); err != nil {
		t.Fatal(err)
	}
	if out, err := execute(t, "pause", "--machine", "desk", "--now", "--for", "1h"); err != nil || !strings.Contains(out, "desk is paused until ") {
		t.Fatalf("pause = %q, %v", out, err)
	}
	if p, paused, _ := server.MachinePaused("desk", time.Now()); !paused || !p.Stop || p.Until.IsZero() {
		t.Errorf("on the server it is paused as %+v, %v", p, paused)
	}
	if _, paused, _ := here.MachinePaused("desk", time.Now()); paused {
		t.Error("it is paused on this computer's own kamar")
	}
	if out, err := execute(t, "resume", "--machine", "desk"); err != nil || out != "desk takes tasks again\n" {
		t.Errorf("resume = %q, %v", out, err)
	}
}
