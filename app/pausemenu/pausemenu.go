// Package pausemenu is what the tray's menu does to pause this computer, and resume it, with the kamar installed here:
// apart from Wails, so that it can be tested anywhere.
package pausemenu

import "strings"

// Choice is an item of the menu: how long the pause lasts and what becomes of the tasks at work, with the arguments of
// kamar pause that say so.
type Choice struct {
	Label string
	Args  []string
}

// Choices are the ways to pause this computer, those that let its tasks end first.
func Choices() []Choice {
	var out []Choice
	for _, then := range []struct {
		label string
		args  []string
	}{{"let its tasks end", nil}, {"stop its tasks now", []string{"--now"}}} {
		for _, lasts := range []struct {
			label string
			args  []string
		}{{"Until I resume it", nil}, {"For 1 hour", []string{"--for", "1h"}}, {"Until tomorrow", []string{"--until", "tomorrow"}}} {
			out = append(out, Choice{Label: lasts.label + ", " + then.label, Args: append(append([]string{}, then.args...), lasts.args...)})
		}
	}
	return out
}

// Pause is the shell line that pauses the computer called machine as c says, and Resume the one that ends its pause.
func Pause(machine string, c Choice) string { return line("pause", machine, c.Args) }
func Resume(machine string) string          { return line("resume", machine, nil) }

func line(command, machine string, args []string) string {
	words := append([]string{command, "--machine", machine}, args...)
	for i, w := range words {
		words[i] = "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
	}
	return `exec "$HOME/.local/bin/kamar" ` + strings.Join(words, " ")
}
