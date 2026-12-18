package chat

import (
	"encoding/json"
	"regexp"
	"strings"
)

// AskTool is the tool Claude Code asks the user questions with, each with a few options. It reaches kamar as a
// permission, and the answers go back in the input it lets through.
const AskTool = "AskUserQuestion"

// PlanTool is how Claude Code leaves plan mode: the user's permission to use it approves the plan it carries.
const PlanTool = "ExitPlanMode"

// Question is one of the questions of a call to AskTool.
type Question struct {
	Question string   `json:"question"`
	Header   string   `json:"header,omitempty"`
	Options  []Option `json:"options"`
	Multi    bool     `json:"multiSelect,omitempty"`
}

// Option is one of a question's options: Label is what Claude Code takes back as the answer, and Name the label
// without the mark that says Claude recommends it.
type Option struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	Name        string `json:"-"`
	Recommended bool   `json:"-"`
}

// recommendedMark is how Claude Code marks the option it recommends, at the end of its label.
var recommendedMark = regexp.MustCompile(`(?i)\s*[(\[]\s*(recommended|recomendad[ao])\s*[)\]]\s*$`)

// Questions reads the questions of a call to AskTool from its input.
func Questions(input json.RawMessage) []Question {
	var in struct {
		Questions []Question `json:"questions"`
	}
	if json.Unmarshal(input, &in) != nil {
		return nil
	}
	out := in.Questions[:0]
	for _, q := range in.Questions {
		if strings.TrimSpace(q.Question) == "" {
			continue
		}
		for i, o := range q.Options {
			q.Options[i].Name = strings.TrimSpace(recommendedMark.ReplaceAllString(o.Label, ""))
			q.Options[i].Recommended = recommendedMark.MatchString(o.Label)
		}
		out = append(out, q)
	}
	return out
}

// Recommended is the option of q Claude recommends, if it marked one.
func (q Question) Recommended() (Option, bool) {
	for _, o := range q.Options {
		if o.Recommended {
			return o, true
		}
	}
	return Option{}, false
}
