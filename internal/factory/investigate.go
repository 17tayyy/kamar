package factory

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// What an option of the decision that closes the investigation of an error does, which kamar does once the user picks
// it, never the agent: make the task that fixes it, leave the report as a comment on the error and on its issue of
// Linear, resolve it in the tracker, resolve it in the next release, silence it, or nothing.
const (
	DoFix         = "fix"
	DoComment     = "comment"
	DoResolve     = "resolve"
	DoResolveNext = "resolve_next"
	DoSilence     = "silence"
	DoNothing     = "nothing"
)

// ClosingDoes are what an option of the decision that closes an error's investigation may do.
var ClosingDoes = []string{DoFix, DoComment, DoResolve, DoResolveNext, DoSilence, DoNothing}

// closingEffects are what kamar does with each, as the decision tells the user, whatever the agent wrote.
var closingEffects = map[string]string{
	DoFix:         "kamar makes the task that fixes it, with this report, in the backlog, tied to the error's Linear issue if it has one.",
	DoComment:     "kamar leaves this report as a comment on the error in the tracker, and on its Linear issue if it has one.",
	DoResolve:     "kamar marks the error resolved in the tracker.",
	DoResolveNext: "kamar marks the error resolved in the next release in the tracker.",
	DoSilence:     "kamar silences the error in the tracker.",
	DoNothing:     "kamar does nothing more: the report stays on the task.",
}

// closingOf is the decision that closes an error's investigation, from an agent's question as a JSON object whose
// options each say in "do" which of ClosingDoes they are, or why the question is not one. kamar writes what each
// option does; an option to do nothing is added when there is room and none says it.
func closingOf(question string) (*Decision, error) {
	d, err := decisionOf(question)
	if err != nil {
		return nil, err
	}
	raw := question
	if _, after, ok := strings.Cut(raw, "```json"); ok {
		raw, _, _ = strings.Cut(after, "```")
	}
	start, end := strings.Index(raw, "{"), strings.LastIndex(raw, "}")
	var in struct {
		Options []struct {
			Do string `json:"do"`
		} `json:"options"`
	}
	if err := json.Unmarshal([]byte(raw[start:end+1]), &in); err != nil {
		return nil, err
	}
	var seen []string
	for i, o := range in.Options {
		do := strings.ToLower(strings.TrimSpace(o.Do))
		switch {
		case !slices.Contains(ClosingDoes, do):
			return nil, fmt.Errorf("option %d does %q, not one of %s", i+1, o.Do, strings.Join(ClosingDoes, ", "))
		case slices.Contains(seen, do):
			return nil, fmt.Errorf("two options do %s", do)
		}
		seen = append(seen, do)
		d.Options[i].Do, d.Options[i].Effect = do, closingEffects[do]
	}
	if !slices.Contains(seen, DoNothing) && len(d.Options) < 4 {
		d.Options = append(d.Options, Option{Label: "Nothing more", Effect: closingEffects[DoNothing], Do: DoNothing})
	}
	if err := d.Valid(); err != nil {
		return nil, err
	}
	return d, nil
}

// Closes says whether an option is one of those that close an error's investigation, which kamar does itself.
func (o Option) Closes() bool { return slices.Contains(ClosingDoes, o.Do) }

// defaultClosing is the decision of a report on an error whose agent gave none: every way kamar closes it but those in
// the tracker, which only the report can tell apart, and nothing as the one to pick.
func defaultClosing() *Decision {
	opt := func(label, do string) Option { return Option{Label: label, Effect: closingEffects[do], Do: do} }
	return &Decision{
		Question: "What does kamar do with this error?",
		Context:  "The report did not say; read it before you pick.",
		Options: []Option{opt("Make the task that fixes it", DoFix), opt("Comment the report on the error", DoComment),
			opt("Nothing more", DoNothing)},
		Recommended: 3,
	}
}

// closingAsk is what an agent that investigates an error is told again when it writes its report anew.
const closingAsk = "\nAs before, end your reply, after everything else, with the decision on what kamar does with the error: a line " +
	"that says only QUESTION FOR THE USER, followed by its JSON object, each option with its \"do\".\n"

// FixText is the task that fixes an error from the report that investigated it.
func FixText(title, url, report string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Fix the error «%s»\n\n", clipRunes(strings.TrimSpace(title), 120))
	if url != "" {
		fmt.Fprintf(&b, "The error in its tracker: %s\n\n", url)
	}
	b.WriteString("An investigation that changed nothing found its cause; its report follows. Fix it at its root cause, as the " +
		"report proposes, with a test that fails without the fix, and log better what the report says was missing. If what " +
		"you find in the code says the report is wrong, stop and say why instead.\n\n<report>\n")
	b.WriteString(strings.TrimSpace(report))
	b.WriteString("\n</report>\n")
	return b.String()
}
