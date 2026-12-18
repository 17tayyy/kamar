package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// maxVisual is the most HTML show takes for a visual.
const maxVisual = 256 << 10

var showTool = tool{
	Name:  "show",
	Title: "Show something in kamar's app",
	Description: "Show the user something in kamar's app, in the conversation they hold with you there: open a view, " +
		"a task (view task, id its id), a pull request (view pull, id owner/name#number), a task's changes (view diff, id the task's id) " +
		"or a section of the app (view section, id one of now, tasks, pulls, schedules, guards, settings): with place main the app moves " +
		"to it; with place panel, the default, it shows as a card in the conversation with a button to open it, since the app has no side panel yet. " +
		"Or draw a visual of your own, HTML in html, inside the thread, isolated, without scripts reaching the app. Tell the user what you showed as it is: " +
		"in the conversation, or opened. " +
		"It does nothing outside the app, and changes nothing in kamar.",
	InputSchema: object(nil, map[string]any{
		"view":  enum("What to open. Leave it out to draw html.", "task", "pull", "diff", "section"),
		"id":    str("What of the view to open: a task's id, a pull request as owner/name#number, or a section's name."),
		"place": enum("Where to open it: panel, the default, shows it in the conversation for now; main moves the app to it.", "panel", "main"),
		"html":  str("A visual to draw in the thread, as a whole HTML document or a fragment of it."),
		"title": str("A short title for it."),
	}),
	Annotations: readOnly,
	run:         show,
}

func init() { tools = append(tools, showTool) }

var sections = []string{"now", "tasks", "pulls", "schedules", "guards", "settings"}

// Shown is what show hands the app, which acts on it as it reads the call.
type Shown struct {
	View  string `json:"view,omitempty"`
	ID    string `json:"id,omitempty"`
	Place string `json:"place,omitempty"`
	HTML  bool   `json:"html,omitempty"`
	Title string `json:"title,omitempty"`
}

func show(_ context.Context, _ *Server, args json.RawMessage) (any, error) {
	var a struct {
		View, ID, Place, HTML, Title string
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	a.ID = strings.TrimSpace(a.ID)
	switch {
	case a.View == "" && strings.TrimSpace(a.HTML) == "":
		return nil, errors.New("name a view or give html")
	case a.View != "" && a.HTML != "":
		return nil, errors.New("give a view or html, not both")
	case len(a.HTML) > maxVisual:
		return nil, errors.New("html is too long")
	case a.View != "" && a.ID == "":
		return nil, errors.New("id is required with a view")
	case a.View == "section" && !slices.Contains(sections, a.ID):
		return nil, errors.New("id of a section is one of " + strings.Join(sections, ", "))
	case a.View == "pull" && !strings.Contains(a.ID, "#"):
		return nil, errors.New("id of a pull request is owner/name#number")
	}
	if a.Place == "" && a.View != "" {
		a.Place = "panel"
	}
	return Shown{View: a.View, ID: a.ID, Place: a.Place, HTML: a.HTML != "", Title: a.Title}, nil
}
