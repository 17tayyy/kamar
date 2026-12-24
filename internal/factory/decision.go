package factory

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/store"
)

// Decision is a question for the user as a choice: short, with a line or two of context, from two to four options, of
// which exactly one, Recommended, numbered from 1, is the one its asker would pick.
type Decision struct {
	Question    string   `json:"question"`
	Context     string   `json:"context,omitempty"`
	Options     []Option `json:"options"`
	Recommended int      `json:"recommended"`
}

// Option is one of a decision's choices: a short label, and what happens if the user picks it. Do and Say are what
// kamar does with it, for the decisions kamar makes itself: nothing but pass the choice on to the agent when empty.
type Option struct {
	Label  string `json:"label"`
	Effect string `json:"effect"`
	Do     string `json:"do,omitempty"`
	Say    string `json:"say,omitempty"`
}

// What an option of kamar's own decisions does: have the agent go on with its Say, open the pull request as the
// branch is, leave the task to the user, or cancel it.
const (
	DoGoOn    = "go_on"
	DoPublish = "publish"
	DoLook    = "look"
	DoCancel  = "cancel"
)

// The limits of a decision, in characters.
const (
	maxQuestion = 200
	maxContext  = 400
	maxLabel    = 60
	maxEffect   = 200
)

// Valid says what is wrong with a decision, or nothing when it is good.
func (d Decision) Valid() error {
	switch {
	case strings.TrimSpace(d.Question) == "":
		return errors.New("it has no question")
	case utf8.RuneCountInString(d.Question) > maxQuestion:
		return fmt.Errorf("its question is longer than %d characters", maxQuestion)
	case strings.Count(strings.TrimSpace(d.Context), "\n") > 1 || utf8.RuneCountInString(d.Context) > maxContext:
		return fmt.Errorf("its context is longer than two lines or %d characters", maxContext)
	case len(d.Options) < 2 || len(d.Options) > 4:
		return fmt.Errorf("it has %d options, not 2 to 4", len(d.Options))
	case d.Recommended < 1 || d.Recommended > len(d.Options):
		return fmt.Errorf("it recommends option %d, not one of its %d", d.Recommended, len(d.Options))
	}
	for i, o := range d.Options {
		switch {
		case strings.TrimSpace(o.Label) == "":
			return fmt.Errorf("option %d has no label", i+1)
		case utf8.RuneCountInString(o.Label) > maxLabel || strings.Contains(o.Label, "\n"):
			return fmt.Errorf("the label of option %d is longer than %d characters or a line", i+1, maxLabel)
		case utf8.RuneCountInString(o.Effect) > maxEffect || strings.Contains(strings.TrimSpace(o.Effect), "\n"):
			return fmt.Errorf("the effect of option %d is longer than %d characters or a line", i+1, maxEffect)
		}
	}
	return nil
}

// Text is the decision as the question in words, for what reads the question as text.
func (d Decision) Text() string {
	var b strings.Builder
	b.WriteString(d.Question)
	if c := strings.TrimSpace(d.Context); c != "" {
		b.WriteString("\n" + c)
	}
	b.WriteString("\n")
	for i, o := range d.Options {
		fmt.Fprintf(&b, "\n%d. %s", i+1, o.Label)
		if i+1 == d.Recommended {
			b.WriteString(" (recommended)")
		}
		if o.Effect != "" {
			b.WriteString(": " + o.Effect)
		}
	}
	return b.String()
}

// Chosen is what the agent hears when the user picks option n, numbered from 1, with what they add in note.
func (d Decision) Chosen(n int, note string) string {
	o := d.Options[n-1]
	say := store.UserChose + o.Label
	if o.Say != "" {
		say += "\n\n" + strings.TrimSpace(o.Say)
	}
	if note = strings.TrimSpace(note); note != "" {
		say += store.UserAdds + note
	}
	return say
}

// decisionOf is the decision an agent's question holds as a JSON object, or why it holds none that is good.
func decisionOf(question string) (*Decision, error) {
	raw := question
	if _, after, ok := strings.Cut(raw, "```json"); ok {
		raw, _, _ = strings.Cut(after, "```")
	}
	start, end := strings.Index(raw, "{"), strings.LastIndex(raw, "}")
	if start < 0 || end < start {
		return nil, errors.New("it has no JSON object")
	}
	var in struct {
		Question string `json:"question"`
		Context  string `json:"context"`
		Options  []struct {
			Label       string `json:"label"`
			Effect      string `json:"effect"`
			Recommended bool   `json:"recommended"`
		} `json:"options"`
		Recommended json.RawMessage `json:"recommended"`
	}
	if err := json.Unmarshal([]byte(raw[start:end+1]), &in); err != nil {
		return nil, fmt.Errorf("its JSON does not read: %w", err)
	}
	d := Decision{Question: strings.TrimSpace(in.Question), Context: strings.TrimSpace(in.Context)}
	var picked []int
	for i, o := range in.Options {
		d.Options = append(d.Options, Option{Label: strings.TrimSpace(o.Label), Effect: strings.TrimSpace(o.Effect)})
		if o.Recommended {
			picked = append(picked, i+1)
		}
	}
	if len(in.Recommended) > 0 && string(in.Recommended) != "null" {
		var one int
		var many []int
		switch {
		case json.Unmarshal(in.Recommended, &one) == nil:
			many = []int{one}
		case json.Unmarshal(in.Recommended, &many) != nil:
			return nil, errors.New("its recommended is not the number of an option")
		}
		for _, n := range many {
			if !slices.Contains(picked, n) {
				picked = append(picked, n)
			}
		}
	}
	if len(picked) != 1 {
		return nil, fmt.Errorf("it recommends %d options, not exactly one", len(picked))
	}
	d.Recommended = picked[0]
	if err := d.Valid(); err != nil {
		return nil, err
	}
	return &d, nil
}

// Options of kamar's own decisions that every stop has.
var (
	lookOption   = Option{Label: "I'll look at it myself", Effect: "The task waits as it is; its agent goes on only with what you tell it.", Do: DoLook}
	cancelOption = Option{Label: "Cancel the task", Effect: "The task ends cancelled, with its worktree and branch left as they are.", Do: DoCancel}
)

// ReviewerStop is the decision of a task whose reviewer still finds problems after rounds rounds, with the feedback
// another round gives the agent.
func ReviewerStop(rounds int, feedback string) *Decision {
	return &Decision{
		Question: fmt.Sprintf("The reviewer still finds problems after %d rounds. How does the task go on?", rounds),
		Context:  "The agent has not seen the last review yet; its findings are in the task's last round.",
		Options: []Option{
			{Label: "Another round with what the reviewer asks", Effect: "The agent fixes the last review's findings, then the gates and the reviewer judge it again.",
				Do: DoGoOn, Say: "Do another round on what the reviewer asks for in its last review.\n\n" + feedback},
			{Label: "Open the PR as it is", Effect: "kamar pushes the branch and opens the draft pull request, with the findings in it.", Do: DoPublish},
			lookOption,
			cancelOption,
		},
		Recommended: 1,
	}
}

// stuckOptions are the choices of a task that stops with rounds left because another alone would not help: the user
// says what to do, first and recommended, or has the agent try again with say. Its pull request can be opened as it is
// when carries says what it would go with.
func stuckOptions(say, carries string) []Option {
	out := []Option{
		lookOption,
		{Label: "Another round all the same", Effect: "The agent gets the same problems again, with what you add, and kamar judges what it does.",
			Do: DoGoOn, Say: "Do another round on this: fix it in another way than before, or say what shows that it is wrong.\n\n" + say},
	}
	if carries != "" {
		out = append(out, Option{Label: "Open the PR as it is", Effect: "kamar pushes the branch and opens the draft pull request, " + carries + ".", Do: DoPublish})
	}
	return append(out, cancelOption)
}

const withFindings = "with the findings in it"

// UnchangedStop is the decision of a task whose agent changed nothing in the round it had for what the reviewer found,
// with what the agent said of it and the feedback another round gives it.
func UnchangedStop(said, feedback string) *Decision {
	context := "The reviewer's findings are in the last round it read."
	if said = strings.Join(strings.Fields(said), " "); said != "" {
		context = clipRunes("Its agent said: "+said, maxContext)
	}
	return &Decision{Question: "The agent changed nothing for what the reviewer found. How does the task go on?",
		Context: context, Options: stuckOptions(feedback, withFindings), Recommended: 1}
}

// RepeatStop is the decision of a task whose reviewer finds again, in what, a problem its agent had a round to fix, with
// opening its pull request among the options when publish says it can have one.
func RepeatStop(what, feedback string, publish bool) *Decision {
	carries := ""
	if publish {
		carries = withFindings
	}
	return &Decision{Question: "The reviewer finds a problem again that the agent had a round to fix. How does the task go on?",
		Context: clipRunes("Found again: "+what, maxContext), Options: stuckOptions(feedback, carries), Recommended: 1}
}

// MapsUnchangedStop is the decision of a task whose agent's maps lack the same after a round for it, with opening its
// pull request among the options when publish says it can have one.
func MapsUnchangedStop(lacks []string, feedback string, publish bool) *Decision {
	carries := ""
	if publish {
		carries = "without what its maps lack"
	}
	return &Decision{Question: "The agent had a round for what its maps lack, and they still lack the same. How does the task go on?",
		Context: clipRunes("Missing"+lacking(lacks)+".", maxContext), Options: stuckOptions(feedback, carries), Recommended: 1}
}

// GatesUnchangedStop is the decision of a task whose gates still fail after a round to fix them that changed nothing.
func GatesUnchangedStop(failed []string, feedback string) *Decision {
	return &Decision{Question: "The gates still fail, and the agent changed nothing to fix them. How does the task go on?",
		Context: clipRunes("Failing: "+strings.Join(failed, ", ")+".", maxContext), Options: stuckOptions(feedback, ""), Recommended: 1}
}

// GatesStop is the decision of a task whose gates still fail after rounds rounds, with the feedback another round
// gives the agent.
func GatesStop(rounds int, failed []string, feedback string) *Decision {
	which := strings.Join(failed, ", ")
	if which == "" {
		which = "the gates"
	}
	label := "Another round to fix " + which
	if utf8.RuneCountInString(label) > maxLabel {
		label = "Another round to fix the gates"
	}
	return &Decision{
		Question: fmt.Sprintf("The gates still fail after %d rounds. How does the task go on?", rounds),
		Context:  clipRunes("Failing: "+which+". The agent has not seen their last output yet.", maxContext),
		Options: []Option{
			{Label: label, Effect: "The agent gets the last output of what failed, fixes it, and kamar runs the gates again.",
				Do: DoGoOn, Say: "Do another round to fix what still fails.\n\n" + feedback},
			lookOption,
			cancelOption,
		},
		Recommended: 1,
	}
}

func clipRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// failedGates are the names of the gates that failed.
func failedGates(outcomes []gates.Outcome) []string {
	var out []string
	for _, o := range outcomes {
		if !o.OK {
			out = append(out, o.Gate.Name)
		}
	}
	return out
}
