package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// maxButtons is the most buttons a next step offers.
const maxButtons = 2

var nextStepTool = tool{
	Name:  "next_step",
	Title: "Propose the next step",
	Description: "In a conversation of kamar's app, end a turn with what comes next: a summary of where the work stands, " +
		"an optional question for the user, and up to two buttons, each the text of the message it sends when the user " +
		"presses it, such as \"Open the pull request\" or \"Run the tests again\". The app shows it in a box at the foot of " +
		"the conversation until the user writes. Call it last in a turn that leaves a decision or a clear next step, never " +
		"in the middle of one. It does nothing outside the app, and changes nothing in kamar.",
	InputSchema: object([]string{"summary"}, map[string]any{
		"summary":  str("Where the work stands now, in a sentence or two."),
		"question": str("What the user has to decide, if anything."),
		"buttons":  list("Up to two short replies, each the message its button sends."),
	}),
	Annotations: readOnly,
	run:         nextStep,
}

func init() { tools = append(tools, nextStepTool) }

// NextStep is what next_step hands the app, which draws it as it reads the call.
type NextStep struct {
	Summary  string   `json:"summary"`
	Question string   `json:"question,omitempty"`
	Buttons  []string `json:"buttons,omitempty"`
}

func nextStep(_ context.Context, _ *Server, args json.RawMessage) (any, error) {
	var a struct {
		Summary, Question string
		Buttons           []string
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	out := NextStep{Summary: strings.TrimSpace(a.Summary), Question: strings.TrimSpace(a.Question)}
	if out.Summary == "" {
		return nil, errors.New("summary is required")
	}
	for _, b := range a.Buttons {
		if b = strings.TrimSpace(b); b != "" {
			out.Buttons = append(out.Buttons, b)
		}
	}
	if len(out.Buttons) > maxButtons {
		return nil, errors.New("give two buttons at most")
	}
	return out, nil
}
