package store

import "strings"

// How what a task is told starts, and the lines it has, when the user asks for it with a press or a comment and kamar puts
// it in words. asked finds in it what the user asked.
const (
	// WantsChanged and WantsKept are the answers to a decision of its pull request: to change it, and to leave one kamar had
	// it change as it was. The rest goes a line each, with the user's note last.
	WantsChanged = "On reviewing the pull request, the user wants a decision it made changed."
	WantsKept    = "On reviewing the pull request, kamar asked you to change a decision it made, and the user wants it left as it was."
	ItDecided    = "It decided: "
	ChangeItTo   = "Change it to: "
	Because      = "Why: "
	// PageComment... is what the user says of a page of the task: a tag, a line of which page and where, ending in a colon,
	// and their words up to the closing tag.
	PageCommentOpens  = "<kamar-page-comment page="
	PageCommentCloses = "\n</kamar-page-comment>"
	// UserChose is the option of a decision the user picked, by its label on the same line. What the option has the agent do
	// may follow, and the user's note, after UserAdds, is last.
	UserChose = "The user chose: "
	UserAdds  = "\n\nThe user adds: "
)

// intros go before what the user says of the changes of a task and which findings of its reviewer they want fixed, in each
// language of the app, as review.intro and findings.intro of ui/src/strings/work.ts have them.
var intros = []string{
	"Comments on the changes:", "Comentarios sobre los cambios:",
	"From what the reviewer found, fix these:", "De lo que encontró el revisor, arregla esto:",
}

// asked is what the user asked in what a task was told, without what kamar writes before it.
func asked(told string) string {
	switch {
	case strings.HasPrefix(told, WantsChanged):
		return askedOfDecision(told, ChangeItTo)
	case strings.HasPrefix(told, WantsKept):
		return askedOfDecision(told, ItDecided)
	case strings.HasPrefix(told, PageCommentOpens):
		_, text, _ := strings.Cut(told, ":\n")
		text, _, _ = strings.Cut(text, PageCommentCloses)
		return strings.TrimSpace(text)
	case strings.HasPrefix(told, UserChose):
		if i := strings.LastIndex(told, UserAdds); i >= 0 {
			return told[i+len(UserAdds):]
		}
		// Going on after its computer cut it tells it again what it never heard, which no other round has.
		if _, unheard, ok := strings.Cut(told, toldBefore); ok {
			if _, said := whyTold(unheard); said != "" {
				return said
			}
		}
		return strings.TrimPrefix(told, UserChose)
	}
	for _, intro := range intros {
		if rest, ok := strings.CutPrefix(told, intro+"\n"); ok {
			lines := strings.SplitN(strings.TrimSpace(rest), "\n", 3)
			// A comment on a line goes under where it is and what the line says.
			if len(lines) == 3 && strings.HasPrefix(lines[0], "- ") && strings.HasPrefix(lines[1], "  > ") {
				return strings.TrimSpace(lines[2])
			}
			return strings.TrimPrefix(lines[0], "- ")
		}
	}
	return told
}

// askedOfDecision is the user's note on a decision, or else its line that starts with otherwise. More decisions may follow
// in the same round: it is of the first.
func askedOfDecision(told, otherwise string) string {
	told, _, _ = strings.Cut(told, userAlso)
	line := ""
	for l := range strings.Lines(told) {
		if note, ok := strings.CutPrefix(l, Because); ok {
			return strings.TrimSpace(note)
		}
		if line == "" && strings.HasPrefix(l, otherwise) {
			line = strings.TrimSpace(l)
		}
	}
	return line
}
