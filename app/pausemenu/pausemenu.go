// Package pausemenu is what the tray's menu does to pause this computer, and start it again, with the kamar installed
// here: apart from Wails, so that it can be tested anywhere.
package pausemenu

import (
	"strings"

	"github.com/17tayyy/kamar/app/words"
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

// Paused is the notification that machine is paused as c says, and Resumed the one that its pause ended.
func Paused(lang words.Lang, machine string, c Choice) (title, body string) {
	return lang.Say(words.Paused, "name", machine), lang.Say(c.lasts) + "\n" + lang.Say(c.then)
}
func Resumed(lang words.Lang, machine string) (title, body string) {
	return lang.Say(words.Started, "name", machine), ""
}

func line(command, machine string, args []string) string {
	words := append([]string{command, "--machine", machine}, args...)
	for i, w := range words {
		words[i] = "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
	}
	return `exec "$HOME/.local/bin/kamar" ` + strings.Join(words, " ")
}
