package store

import (
	"strings"

	"github.com/17tayyy/kamar/internal/reason"
)

// Voice is a part of what a round's agent was told, and who said it: ByUser or ByKamar.
type Voice struct{ By, Text string }

// onItsOwn are what kamar tells a task's agent on its own, by how it starts.
var onItsOwn = []reason.Code{reason.CIFailed, reason.BaseConflicts, reason.BaseBroke, reason.SecretStored, reason.DecisionsAgainst}

// Voices are the parts of told, what a round's agent was told, in order. byKamar says kamar had the task go on in that
// round, as its replies have it. What it says as a task goes on after a cut, a pause or a move, or once the user stored
// its secret, is kamar's whoever had it go on, and what the agent was told before goes with it, of whoever said it.
func Voices(told string, byKamar bool) []Voice {
	told = strings.TrimSpace(told)
	if told == "" {
		return nil
	}
	if at, back := backIn(told); at >= 0 {
		before := told[:at]
		rest, again := strings.CutPrefix(told[at+len(back):], toldBefore)
		// The person may have said it, whoever had the task go on now: only its text tells.
		next := Voices(rest, kamars(rest))
		if again && len(next) > 0 && next[0].By == ByKamar {
			back += strings.TrimRight(toldBefore, "\n")
		}
		return joined(append(append(Voices(before, kamars(before)), Voice{ByKamar, back}), next...))
	}
	switch {
	case reason.Tells(told, reason.SecretStored):
		// It is a paragraph, and what follows the user's.
		note, more, _ := strings.Cut(told, "\n\n")
		return joined(append([]Voice{{ByKamar, note}}, Voices(also(more), false)...))
	case reason.Tells(told, reason.DecisionsAgainst):
		note, more, _ := strings.Cut(told, userAlso)
		return joined(append([]Voice{{ByKamar, strings.TrimSpace(note)}}, Voices(also(more), false)...))
	case byKamar && !kamars(told):
		// A new agent is told first what the one before it never heard.
		for _, code := range onItsOwn {
			if i := startOf(told, code.Text()); i > 0 {
				return joined(append([]Voice{{ByUser, strings.TrimSpace(told[:i])}}, Voices(told[i:], true)...))
			}
		}
		return []Voice{{ByKamar, told}}
	case byKamar:
		return []Voice{{ByKamar, told}}
	}
	return []Voice{{ByUser, told}}
}

// SaidByUser is what the user says in what a task was told and no round got. Who had it go on is known only by the text of
// each.
func SaidByUser(told []string) string {
	var said []string
	for _, one := range told {
		for _, v := range Voices(one, kamars(one)) {
			if v.By == ByUser {
				said = append(said, v.Text)
			}
		}
	}
	return strings.Join(said, "\n\n")
}

// AskedIn are the parts of told, what a round's agent was told, without what kamar says as a task goes on after a cut, a
// pause or a move. None when that is all it says: the round goes on with what the one before was told.
func AskedIn(told string) []string {
	told = strings.TrimSpace(told)
	if told == "" {
		return nil
	}
	at, back := backIn(told)
	if at < 0 {
		return []string{told}
	}
	return append(AskedIn(told[:at]), AskedIn(strings.TrimPrefix(told[at+len(back):], toldBefore))...)
}

// backIn is where told first says that a task goes on after a cut, a pause or a move, -1 when nowhere, and what it says.
func backIn(told string) (int, string) {
	at, back := -1, ""
	for _, b := range []string{ComputerBack, PausedBack, MovedOn} {
		if i := startOf(told, b); i >= 0 && (at < 0 || i < at) {
			at, back = i, b
		}
	}
	return at, back
}

// startOf is where a paragraph of told starts with text, -1 when none does.
func startOf(told, text string) int {
	if strings.HasPrefix(told, text) {
		return 0
	}
	if i := strings.Index(told, "\n\n"+text); i >= 0 {
		return i + 2
	}
	return -1
}

// kamars says whether told starts as what kamar says on its own.
func kamars(told string) bool {
	told = strings.TrimSpace(told)
	for _, code := range onItsOwn {
		if reason.Tells(told, code) {
			return true
		}
	}
	return false
}

// also is what the user added to what kamar told, each time in a paragraph, without the line that says it is theirs.
func also(more string) string {
	more = strings.TrimPrefix("\n\n"+strings.TrimSpace(more), userAlso)
	return strings.TrimSpace(strings.ReplaceAll(more, userAlso, "\n\n"))
}

// joined has the parts in a row of the same voice as one.
func joined(vs []Voice) []Voice {
	var out []Voice
	for _, v := range vs {
		if n := len(out); n > 0 && out[n-1].By == v.By {
			out[n-1].Text += "\n\n" + v.Text
			continue
		}
		out = append(out, v)
	}
	return out
}
