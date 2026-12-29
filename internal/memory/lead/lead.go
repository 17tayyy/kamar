// Package lead writes what the user said of a note in front of what the note says, and reads it back.
package lead

import (
	"regexp"
	"strings"

	"github.com/17tayyy/wong/memory/note"
)

const saidInDescription = 150

// Labels are what introduces the user's words and what the note said before, in one language.
type Labels struct{ said, before string }

// In are the labels in Spanish or in English.
func In(es bool) Labels {
	if es {
		return Labels{"Corregido por el usuario:", "Antes decía:"}
	}
	return Labels{"Corrected by the user:", "It said before:"}
}

// RE finds the labels in a note's description or text.
var RE = regexp.MustCompile(`(?m)Corregido por el usuario:|Corrected by the user:|^Antes decía:$|^It said before:$`)

var fences = strings.NewReplacer("```", "", "~~~", "")

// InDescription is what goes in front of a note's description: as much of what the user said as fits in a line, without
// the fences of code that would make the rest of it code.
func (l Labels) InDescription(said string) string {
	line := strings.Join(strings.Fields(fences.Replace(said)), " ")
	if r := []rune(line); len(r) > saidInDescription {
		line = strings.TrimSpace(string(r[:saidInDescription-1])) + "…"
	} else if !strings.HasSuffix(line, ".") && !strings.HasSuffix(line, "!") && !strings.HasSuffix(line, "?") {
		line += "."
	}
	return l.said + " " + line + " " + l.before + " "
}

// InBody is what goes in front of a note's text: all the user said, quoted line by line, with any block of code they left
// open closed, so that it takes none of the note's text in.
func (l Labels) InBody(said string) string {
	var b strings.Builder
	b.WriteString("\n" + l.said + "\n\n")
	quote := Quote(said)
	for _, end := range []string{"", "> ```\n", "> ~~~\n", "> ```\n> ~~~\n", "> ~~~\n> ```\n"} {
		if closed(quote + end) {
			quote += end
			break
		}
	}
	b.WriteString(quote + "\n" + l.before + "\n")
	return b.String()
}

// closed says whether the blocks of code of a text that follows this one are read as they are without it.
func closed(text string) bool {
	const after = "\na\n```\nb\n```\nc\n~~~\nd\n~~~\ne\n"
	return strings.HasSuffix(note.WithoutCode(text+after), note.WithoutCode(after))
}

// Quote is a text as a quote in Markdown, line by line.
func Quote(text string) string {
	var b strings.Builder
	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		b.WriteString(strings.TrimRight("> "+strings.TrimRight(line, " \t\r"), " ") + "\n")
	}
	return b.String()
}

// Without takes what the user said out of the front of a note's description and text, and says whether it was there.
func Without(n *note.Note, said string) (*note.Note, bool) {
	out, had := *n, false
	for _, es := range []bool{true, false} {
		l := In(es)
		if rest, ok := strings.CutPrefix(out.Description, l.InDescription(said)); ok && rest != "" {
			out.Description, had = rest, true
		}
		if rest, ok := strings.CutPrefix(out.Body, l.InBody(said)); ok {
			out.Body, had = rest, true
		}
	}
	return &out, had
}

// Bare is a note without the user's words in front, whichever they were: its text quotes them whole.
func Bare(n *note.Note) *note.Note {
	for _, l := range []Labels{In(true), In(false)} {
		rest, ok := strings.CutPrefix(n.Body, "\n"+l.said+"\n\n")
		if !ok {
			continue
		}
		var said []string
		for line := range strings.Lines(rest) {
			quoted, ok := strings.CutPrefix(line, ">")
			if !ok {
				break
			}
			said = append(said, strings.TrimPrefix(quoted, " "))
		}
		n, _ = Without(n, strings.Join(said, ""))
		break
	}
	return n
}

// Leads says whether what the user said is still in front of a note's description or text, as a file's content has it.
func Leads(content []byte, said string) bool {
	n, err := note.Parse(content)
	if err != nil {
		return false
	}
	_, there := Without(n, said)
	return there
}
