package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

var chapterTool = tool{
	Name:  "chapter",
	Title: "Start a chapter of the work",
	Description: "In a conversation of kamar's app, mark that a phase of the work starts here, such as \"Reading the code\", " +
		"\"Fixing the bug\" or \"Testing\", with a short title. The app shows it as a heading in the thread and lists the " +
		"chapters in an index the user jumps to each one from. Use it for long work of several phases, not for each step. " +
		"It does nothing outside the app, and changes nothing in kamar.",
	InputSchema: object([]string{"title"}, map[string]any{
		"title": str("The phase that starts, in a few words."),
	}),
	Annotations: readOnly,
	run:         chapter,
}

func init() { tools = append(tools, chapterTool) }

// maxChapter is the longest title of a chapter.
const maxChapter = 120

func chapter(_ context.Context, _ *Server, args json.RawMessage) (any, error) {
	var a struct{ Title string }
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	title := strings.TrimSpace(a.Title)
	switch {
	case title == "":
		return nil, errors.New("title is required")
	case len(title) > maxChapter:
		return nil, errors.New("title is too long: say it in a few words")
	}
	return map[string]string{"chapter": title}, nil
}
