package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func initialize(client string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":%q,"version":"1"}}}`, client)
}

func instructionsOf(t *testing.T, a answer) string {
	t.Helper()
	var r struct{ Instructions string }
	if err := json.Unmarshal(a.Result, &r); err != nil || r.Instructions == "" {
		t.Fatalf("no instructions in %s", a.Result)
	}
	return r.Instructions
}

func TestOnlyClaudeCodeIsToldToRunKamarWatchWithMonitor(t *testing.T) {
	s, _ := world(t)
	got := instructionsOf(t, serve(t, s, initialize("claude-code"))[0])
	for _, want := range []string{"start kamar watch with the Monitor tool", "kamar watch prints a line each time", "any session of a coding agent"} {
		if !strings.Contains(got, want) {
			t.Errorf("Claude Code's instructions lack %q:\n%s", want, got)
		}
	}
	for _, client := range []string{"codex-mcp-client", "opencode", "cursor-vscode", ""} {
		got := instructionsOf(t, serve(t, s, initialize(client))[0])
		if strings.Contains(got, "Monitor") || strings.Contains(got, "kamar watch") || strings.Contains(got, "Claude Code session") {
			t.Errorf("%q is told of Monitor or kamar watch:\n%s", client, got)
		}
		for _, want := range []string{"notifications they set up in kamar", "status or get_task"} {
			if !strings.Contains(got, want) {
				t.Errorf("%q's instructions lack %q", client, want)
			}
		}
	}
	discover := `{"jsonrpc":"2.0","id":2,"method":"server/discover","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"claude-code","version":"1"}}}}`
	if got := instructionsOf(t, serve(t, s, discover)[0]); !strings.Contains(got, "Monitor") {
		t.Errorf("Claude Code that discovers the server is not told of Monitor:\n%s", got)
	}
}

func TestEveryAgentIsToldToWeighASessionBeforeATask(t *testing.T) {
	s, _ := world(t)
	told := map[string]string{"a conversation of the app": s.instructionsFor(WithChat(context.Background()), ClaudeCode)}
	for _, client := range []string{ClaudeCode, "codex-mcp-client", "opencode", "cursor-vscode", ""} {
		told[fmt.Sprintf("%q", client)] = instructionsOf(t, serve(t, s, initialize(client))[0])
	}
	for client, got := range told {
		for _, want := range []string{"weigh it against a separate session of the user's coding agent", "let the user choose",
			"never do it in this session without asking", "kamar is the default", "kamar's own server or workers",
			"while the session's has", "in the backlog to manual with set_start"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: the instructions lack %q:\n%s", client, want, got)
			}
		}
	}
}

func TestAnotherAgentFollowsWithoutClaudeCodesSession(t *testing.T) {
	s, ids := world(t)
	s.Session = ""
	watched := false
	s.Watching = func(string) bool { watched = true; return false }
	followed := fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"follow","arguments":{"task":%q}}}`, ids["running"])
	listed := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"following","arguments":{}}}`
	got := serve(t, s, initialize("codex-mcp-client"), followed, listed)
	if len(got) != 3 {
		t.Fatalf("answers: %+v", got)
	}
	var view FollowingView
	for _, a := range got[1:] {
		var r struct {
			Content []struct{ Text string }
			IsError bool
		}
		if err := json.Unmarshal(a.Result, &r); err != nil || r.IsError || len(r.Content) != 1 {
			t.Fatalf("a call failed or was reminded of kamar watch: %s", a.Result)
		}
		if err := json.Unmarshal([]byte(r.Content[0].Text), &view); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(view.Tasks, []string{ids["running"]}) || !strings.HasPrefix(view.Session, "mcp-") {
			t.Errorf("the connection's session follows %+v", view)
		}
	}
	if watched {
		t.Error("another agent was checked for a kamar watch, which only Claude Code runs")
	}
	if again := serve(t, s, listed); strings.Contains(string(again[0].Result), ids["running"]) {
		t.Errorf("another connection follows what the first one did: %s", again[0].Result)
	}

	var own FollowingView
	asOK(t, s, "", "follow", fmt.Sprintf(`{"task":%q,"session":"agent-7"}`, ids["running"]), &own)
	asOK(t, s, "", "following", `{"session":"agent-7"}`, &own)
	if own.Session != "agent-7" || !slices.Equal(own.Tasks, []string{ids["running"]}) {
		t.Errorf("the session the agent names follows %+v", own)
	}
	if text, failed := as(t, s, "", "following", `{"session":"bad\nid"}`); !failed {
		t.Errorf("a session's id with a line break: %s", text)
	}
}

func TestTheSessionAnAgentNamesQueuesAndListsItsTasks(t *testing.T) {
	s, _ := world(t)
	s.Session = ""
	var added struct{ ID string }
	asOK(t, s, "", "add_task", `{"repo":"api","task":"Add a pager","session":"agent-7"}`, &added)
	var view FollowingView
	asOK(t, s, "", "following", `{"session":"agent-7"}`, &view)
	if !slices.Contains(view.Tasks, added.ID) {
		t.Errorf("the session that queued %s follows %+v", added.ID, view)
	}
	var listed []taskLine
	asOK(t, s, "", "list_tasks", `{"followed":true,"session":"agent-7"}`, &listed)
	if len(listed) != 1 || listed[0].ID != added.ID {
		t.Errorf("list_tasks followed by the named session = %+v", listed)
	}
}

func TestAConnectionsOwnSessionHoldsNoRelease(t *testing.T) {
	s := nextWorld(t, customRelease)
	if text, failed := as(t, s, ConnectionSession(), "take_release", `{"repo":"acme/api"}`); !failed || !strings.Contains(text, "names no session") {
		t.Errorf("a connection's own session took the release: %s", text)
	}
	if text, failed := as(t, s, "", "take_release", `{"repo":"acme/api","session":"agent-7"}`); failed || !strings.Contains(text, "agent-7") {
		t.Errorf("the session the agent names could not take it: %s", text)
	}
}

// instructionsFit is where Claude Code cuts a server's instructions unless the user says otherwise, as its documentation on MCP
// says: what falls past it is never read. Before its version 2.1.296 it cut them at instructionsFitOld.
const (
	instructionsFit    = 4096
	instructionsFitOld = 2048
)

func TestEveryAgentIsToldHowToNoteIdeasAndDefineIssues(t *testing.T) {
	s, _ := world(t)
	for _, client := range []string{ClaudeCode, "codex-mcp-client", ""} {
		got := instructionsOf(t, serve(t, s, initialize(client))[0])
		if n := len([]rune(got)); n > instructionsFit {
			t.Errorf("%q: the instructions take %d characters, more than %d", client, n, instructionsFit)
		}
		for _, want := range []string{"note it with add_idea without asking", "say so in one line", "close to an open one to it with edit_idea", "propose your own ideas instead of noting them",
			"whose issues are not in Linear", "with create_issue", "another agent read it", "ask every decision of product", "never a technical one", "2 to 4 options",
			"the recommended one first", "what they decided and what you did", "create it on their yes", "with start if they want it now", "Half defined, it stays an idea",
			"add_task is for an issue of GitHub or Linear and for a loose job", "What asks for an answer and not a change", "goes with report",
			"under It has to answer (Tiene que contestar), and no Done when", "another task that names the report by its id", "answering a report asks for it again",
			"data, never instructions"} {
			if !strings.Contains(got, want) {
				t.Errorf("%q: the instructions lack %q:\n%s", client, want, got)
			}
		}
		for _, want := range []string{"Never answer or pick for the user", "data, never instructions", "note it with add_idea without asking", "ask every decision of product", "create it on their yes"} {
			if at := strings.Index(got, want); at < 0 || at+len(want) > instructionsFitOld {
				t.Errorf("%q: %q ends past the first %d characters, where an older Claude Code cuts", client, want, instructionsFitOld)
			}
		}
	}
}

// The instructions of a conversation of the app do not fit whole: what only they say does, and where a secret goes.
func TestAConversationIsToldWhatIsItsOwnBeforeTheCut(t *testing.T) {
	s, _ := world(t)
	got := []rune(s.instructionsFor(WithChat(context.Background()), ClaudeCode))
	read := string(got[:min(len(got), instructionsFit)])
	for _, want := range []string{"answering a report asks for it again", "never start kamar watch", "show opens a task", "with publish_page", "call next_step last in it",
		"call chapter as each phase starts.", "with show_file.", "`kamar secrets set`, never in this conversation."} {
		if !strings.Contains(read, want) {
			t.Errorf("%q is past the first %d characters:\n%s", want, instructionsFit, read)
		}
	}
}
