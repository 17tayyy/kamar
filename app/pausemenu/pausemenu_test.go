package pausemenu

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestTheMenuPausesThisComputerEachWayAndResumesIt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the lines are for a shell, in WSL")
	}
	home := t.TempDir()
	bin := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "kamar"), []byte("#!/bin/sh\nprintf '%s|' \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(line string) string {
		cmd := exec.Command("sh", "-c", line)
		cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH")}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v %s", line, err, out)
		}
		return string(out)
	}
	var got []string
	for _, c := range Choices() {
		got = append(got, c.Label+" = "+run(Pause("my desk", c)))
	}
	want := []string{
		"Until I resume it, let its tasks end = pause|--machine|my desk|",
		"For 1 hour, let its tasks end = pause|--machine|my desk|--for|1h|",
		"Until tomorrow, let its tasks end = pause|--machine|my desk|--until|tomorrow|",
		"Until I resume it, stop its tasks now = pause|--machine|my desk|--now|",
		"For 1 hour, stop its tasks now = pause|--machine|my desk|--now|--for|1h|",
		"Until tomorrow, stop its tasks now = pause|--machine|my desk|--now|--until|tomorrow|",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the menu runs\n%s", strings.Join(got, "\n"))
	}
	if got := run(Resume("it's $HOME")); got != "resume|--machine|it's $HOME|" {
		t.Errorf("resuming runs %s", got)
	}
}
