package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

func init() {
	tools = append(tools, tool{
		Name:  "set_account",
		Title: "Choose the Claude account of a computer's tasks or Remote Control",
		Description: "Choose which of a computer's Claude accounts its tasks run with, or the sessions the user opens on it from the " +
			"Claude app, with Remote Control, as Settings › Claude accounts in kamar's app does. A computer knows the " +
			"accounts it has signed in to, each in a folder such as ~/.claude or " +
			"~/.claude-work; the answer lists them, whose each is and where its plan stands, five hours and week with when " +
			"each starts over. The tasks move from their next step, with no restart and without cutting what runs; Remote " +
			"Control starts again with its own. With neither tasks nor chats it only lists the accounts. Before changing " +
			"one, show the user the accounts and the change, and make it only once they agree; never on your own. Signing in " +
			"to another account stays in kamar's app.",
		InputSchema: object([]string{"computer"}, map[string]any{
			"computer": str("The computer, by the name kamar gives it, or server for kamar's server."),
			"tasks": str("The folder of the account its tasks run with, one of those it lists; auto for whichever has the most " +
				"room left in its plan, and the one that starts over first of two alike; empty to leave them to the computer's " +
				"own settings."),
			"chats": str("The folder of the account of the sessions the user opens on it from the Claude app, one of those it " +
				"lists; empty for the account of its tasks. kamar's server runs none."),
		}),
		Annotations: idempotent,
		run:         setAccount,
	})
}

func setAccount(_ context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Computer string  `json:"computer"`
		Tasks    *string `json:"tasks"`
		Chats    *string `json:"chats"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if s.Accounts == nil {
		return nil, errors.New("this kamar chooses no Claude accounts: kamar mcp, on the computer of kamar's server or connected to it, does")
	}
	machine := strings.TrimSpace(a.Computer)
	if strings.EqualFold(machine, "server") {
		machine = ""
	}
	return s.Accounts(machine, a.Tasks, a.Chats)
}
