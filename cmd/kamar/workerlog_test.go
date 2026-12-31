package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/exetest"
)

func TestKamarWorkerKeepsItsLogAndDoctorSaysWhere(t *testing.T) {
	config := workerHome(t)
	home := os.Getenv("HOME")
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("KAMAR_DATA", filepath.Join(home, "data"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	path := filepath.Join(home, ".local", "state", "kamar", "worker.log")
	if f := workerLogKeptAt(); f.Status != checkOK || !strings.Contains(f.Detail, "none yet") || !strings.Contains(f.Detail, path) {
		t.Errorf("before it ran, doctor says %+v", f)
	}
	claude := filepath.Join(home, "claude")
	exetest.Write(t, claude, "#!/bin/sh\necho '{\"loggedIn\": false}'\nexit 1\n")
	for file, text := range map[string]string{
		config: "server: http://127.0.0.1:1\ntoken: t\nmachine: desk\n",
		// A kamar worker that was killed leaves its state behind: no process has this pid.
		filepath.Join(filepath.Dir(path), "worker.json"): `{"pid":2147483646,"tasks":["a1b2","c3d4"]}`,
	} {
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := executeUntil(t, "running here, as", "worker", "--claude", claude, "--author", "Ada <ada@example.com>"); err != nil {
		t.Fatalf("kamar worker: %v\n%s", err, out)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"starts, pid", "ended without stopping, with these tasks running: a1b2, c3d4", `running here, as "desk"`, "kamar worker stops, pid"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("its log does not say %q:\n%s", want, data)
		}
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Errorf("its log is %v, not 0600", st.Mode().Perm())
	}
	found(t, doctor{OS: "linux", Data: t.TempDir(), Listen: "127.0.0.1:0", Claude: claude}.check(context.Background()), "kamar worker's log")
	if f := workerLogKeptAt(); f.Status != checkOK || !strings.HasPrefix(f.Detail, path+", last written ") {
		t.Errorf("once it ran, doctor says %+v", f)
	}
}

func TestKamarWorkersLogStartsAnotherWhenItGrows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "worker.log")
	l := &workerLog{Path: path, Most: 100, Kept: 2}
	defer l.Close()
	for _, line := range []string{"one", "two", "three", "four"} {
		l.Say(line + " " + strings.Repeat("x", 60))
	}
	for file, want := range map[string]string{path: "four", path + ".1": "three", path + ".2": "two"} {
		data, err := os.ReadFile(file)
		if err != nil || strings.Count(string(data), "\n") != 1 || !strings.Contains(string(data), " "+want+" ") {
			t.Errorf("%s has %q, %v", filepath.Base(file), data, err)
		}
	}
	if left, _ := filepath.Glob(path + "*"); len(left) != 3 {
		t.Errorf("it keeps %v", left)
	}
	l.Close()
	l.Say("five")
	if data, _ := os.ReadFile(path); strings.Count(string(data), "\n") != 2 {
		t.Errorf("opened again it starts over: %q", data)
	}
}
