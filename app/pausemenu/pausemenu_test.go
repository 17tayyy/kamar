package pausemenu

import (
	"errors"
	"fmt"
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
	// kamar is where it said it is, in a folder that is not on the PATH.
	bin, state := filepath.Join(home, "my tools"), filepath.Join(home, ".local", "state", "kamar")
	for _, dir := range []string{bin, state} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(bin, "kamar"), []byte("#!/bin/sh\nprintf '%s|' \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "program"), []byte(filepath.Join(bin, "kamar")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func(line string) string {
		cmd := exec.Command("sh", "-c", line)
		cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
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
	say(Resumed(words.Spanish, "workstation", "workstation takes tasks again\n"))
	say(Resumed(words.Spanish, "workstation", "workstation is no longer paused, but it still starts no task, as its disk has no room: 5.0 GB left\n"))
	say(Paused(words.English, "workstation", Choices()[1]))
	want := []string{
		"workstation está en pausa / No coge nada hasta que lo pongas en marcha / Lo que esté haciendo sigue hasta que acabe",
		"workstation está en pausa / No coge nada durante 1 hora / Lo que esté haciendo sigue hasta que acabe",
		"workstation está en pausa / No coge nada hasta mañana / Lo que esté haciendo sigue hasta que acabe",
		"workstation está en pausa / No coge nada hasta que lo pongas en marcha / Lo que estuviera haciendo se para, y sigue después donde estaba",
		"workstation está en pausa / No coge nada durante 1 hora / Lo que estuviera haciendo se para, y sigue después donde estaba",
		"workstation está en pausa / No coge nada hasta mañana / Lo que estuviera haciendo se para, y sigue después donde estaba",
		"workstation vuelve a coger trabajos / ",
		"workstation ya no está en pausa, pero sigue sin coger trabajos / No queda sitio en su disco. Libera sitio y seguirá solo.",
		"workstation is paused / Takes nothing for 1 hour / Whatever it is doing goes on until it ends",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the app says\n%s", strings.Join(got, "\n"))
	}
}

type late struct{}

func (late) Error() string { return "it took longer than 40s" }
func (late) Timeout() bool { return true }

func TestAPauseThatFailsIsToldInTheWordsOfTheApp(t *testing.T) {
	gone := exec.Command(filepath.Join(t.TempDir(), "wsl.exe")).Run()
	if gone == nil {
		t.Fatal("a program that is not there runs")
	}
	said := func(what string) [2]string {
		return [2]string{"What kamar said:\n" + what, "Lo que ha dicho kamar:\n" + what}
	}
	tooLate := [2]string{"kamar did not answer in time. See in Settings, Computers how it was left.",
		"kamar no ha contestado a tiempo. Mira en Ajustes, Ordenadores cómo ha quedado."}
	notRun := [2]string{"kamar could not be run on this computer. The reason is in the app's log, Kamar.log.",
		"No se ha podido ejecutar kamar en este ordenador. El motivo está en el registro de la app, Kamar.log."}
	for _, c := range []struct {
		name, out string
		err       error
		want      [2]string
	}{
		{"kamar says why", `kamar: the server: kamar knows no computer named "desk"`, errors.New("exit status 1"), said(`the server: kamar knows no computer named "desk"`)},
		{"kamar says why after the shell said something", "bash: warning: setlocale\nkamar: no server\nand more", errors.New("exit status 1"), said("no server\nand more")},
		{"kamar says why and does not end", "kamar: no server", late{}, said("no server")},
		{"it takes too long", "", late{}, tooLate},
		{"it takes too long, as another error says", "", fmt.Errorf("pausing: %w", late{}), tooLate},
		{"kamar itself gives up on its server", `kamar: Post "http://workstation:7473/api/machines/pause": context deadline exceeded`, errors.New("exit status 1"), tooLate},
		{"it ends without a word", "", errors.New("exit status 1"), notRun},
		{"there is no WSL", "", gone, notRun},
		{"there is no kamar in WSL", "bash: line 1: /home/user/.local/bin/kamar: No such file or directory", errors.New("exit status 127"), notRun},
	} {
		for i, l := range []words.Lang{words.English, words.Spanish} {
			got := Failed(l, words.PauseFailed, c.out, c.err)
			if want := l.Say(words.PauseFailed) + "\n\n" + c.want[i]; got != want {
				t.Errorf("%s: says\n%s\nand not\n%s", c.name, got, want)
			}
			t.Logf("%s:\n%s", c.name, got)
		}
	}
}
