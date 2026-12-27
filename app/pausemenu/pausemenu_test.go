package pausemenu

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/app/words"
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
		got = append(got, words.English.Say(c.Label)+" = "+run(Pause("my desk", c)))
	}
	want := []string{
		"Until I start it, and let its work end = pause|--machine|my desk|",
		"For 1 hour, and let its work end = pause|--machine|my desk|--for|1h|",
		"Until tomorrow, and let its work end = pause|--machine|my desk|--until|tomorrow|",
		"Until I start it, and stop its work now = pause|--machine|my desk|--now|",
		"For 1 hour, and stop its work now = pause|--machine|my desk|--now|--for|1h|",
		"Until tomorrow, and stop its work now = pause|--machine|my desk|--now|--until|tomorrow|",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the menu runs\n%s", strings.Join(got, "\n"))
	}
	if got := run(Resume("it's $HOME")); got != "resume|--machine|it's $HOME|" {
		t.Errorf("resuming runs %s", got)
	}
}

func TestTheAppSaysItsOwnWordsOnceItIsPaused(t *testing.T) {
	var got []string
	say := func(title, body string) { got = append(got, title+" / "+strings.ReplaceAll(body, "\n", " / ")) }
	for _, c := range Choices() {
		say(Paused(words.Spanish, "workstation", c))
	}
	say(Resumed(words.Spanish, "workstation"))
	say(Paused(words.English, "workstation", Choices()[1]))
	want := []string{
		"workstation está en pausa / No coge nada hasta que lo pongas en marcha / Lo que esté haciendo sigue hasta que acabe",
		"workstation está en pausa / No coge nada durante 1 hora / Lo que esté haciendo sigue hasta que acabe",
		"workstation está en pausa / No coge nada hasta mañana / Lo que esté haciendo sigue hasta que acabe",
		"workstation está en pausa / No coge nada hasta que lo pongas en marcha / Lo que estuviera haciendo se para, y sigue después donde estaba",
		"workstation está en pausa / No coge nada durante 1 hora / Lo que estuviera haciendo se para, y sigue después donde estaba",
		"workstation está en pausa / No coge nada hasta mañana / Lo que estuviera haciendo se para, y sigue después donde estaba",
		"workstation vuelve a coger trabajos / ",
		"workstation is paused / Takes nothing for 1 hour / Whatever it is doing goes on until it ends",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the app says\n%s", strings.Join(got, "\n"))
	}
}
