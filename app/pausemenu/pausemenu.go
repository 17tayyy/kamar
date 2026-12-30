// Package pausemenu is what the tray's menu does to pause this computer, and start it again, with the kamar installed
// here: apart from Wails, so that it can be tested anywhere.
package pausemenu

import (
	"context"
	"errors"
	"strings"

	"github.com/17tayyy/kamar/app/words"
	"github.com/17tayyy/kamar/app/wslkamar"
)

// Choice is an item of the menu: how long the pause lasts and what becomes of the work under way, with the arguments of
// kamar pause that say so and what the app says once it is done.
type Choice struct {
	Label words.Key
	Args  []string
	lasts words.Key
	then  words.Key
}

// Choices are the ways to pause this computer, those that let its work end first.
func Choices() []Choice {
	hour, tomorrow := []string{"--for", "1h"}, []string{"--until", "tomorrow"}
	now := func(args ...string) []string { return append([]string{"--now"}, args...) }
	return []Choice{
		{words.OpenLetEnd, nil, words.PausedOpen, words.LetsEnd},
		{words.HourLetEnd, hour, words.PausedHour, words.LetsEnd},
		{words.TomorrowLetEnd, tomorrow, words.PausedTomorrow, words.LetsEnd},
		{words.OpenStopNow, now(), words.PausedOpen, words.StopsNow},
		{words.HourStopNow, now(hour...), words.PausedHour, words.StopsNow},
		{words.TomorrowStopNow, now(tomorrow...), words.PausedTomorrow, words.StopsNow},
	}
}

// Pause is the shell line that pauses the computer called machine as c says, and Resume the one that ends its pause.
func Pause(machine string, c Choice) string { return line("pause", machine, c.Args) }
func Resume(machine string) string          { return line("resume", machine, nil) }

// Paused is the notification that machine is paused as c says.
func Paused(lang words.Lang, machine string, c Choice) (title, body string) {
	return lang.Say(words.Paused, "name", machine), lang.Say(c.lasts) + "\n" + lang.Say(c.then)
}

// Resumed is the notification that the pause of machine ended, given what kamar printed: that it gets no work yet, when its
// disk has no room.
func Resumed(lang words.Lang, machine, out string) (title, body string) {
	if strings.Contains(out, "its disk has no room") {
		return lang.Say(words.StartedNoRoom, "name", machine), lang.Say(words.NoRoomHere)
	}
	return lang.Say(words.Started, "name", machine), ""
}

// Failed is what the app says when the line did not work, after failed: what kamar said or, when it said nothing, that it
// did not answer in time or could not be run. A kamar that gives up on its server only says so in Go's words, so it did
// not answer in time either. What else is in out and in err, of the shell, of WSL or of the app, is for the log.
func Failed(lang words.Lang, failed words.Key, out string, err error) string {
	why := lang.Say(words.KamarDidNotRun)
	said := ofKamar(out)
	var late interface{ Timeout() bool }
	if strings.HasSuffix(said, context.DeadlineExceeded.Error()) || said == "" && errors.As(err, &late) && late.Timeout() {
		why = lang.Say(words.KamarLate)
	} else if said != "" {
		why = lang.Say(words.KamarSaid) + "\n" + said
	}
	return lang.Say(failed) + "\n\n" + why
}

// ofKamar is the error of kamar in what its line printed, which starts with its name.
func ofKamar(out string) string {
	_, said, _ := strings.Cut("\n"+out, "\nkamar: ")
	return strings.TrimSpace(said)
}

func line(command, machine string, args []string) string {
	words := append([]string{command, "--machine", machine}, args...)
	for i, w := range words {
		words[i] = "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
	}
	return wslkamar.Run + strings.Join(words, " ")
}
