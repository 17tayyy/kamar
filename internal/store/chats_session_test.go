package store

import "testing"

// A conversation is that of the session its agent goes on in; one with an agent of the Agent Client Protocol is also that
// of its own id, which its agent's MCP server names as the session may change.
func TestTheConversationOfASession(t *testing.T) {
	s, _ := open(t)
	claude, _ := s.AddChat(ClaudeChat{Title: "a"})
	codex, _ := s.AddChat(ClaudeChat{Title: "b", Provider: "codex"})
	if err := s.SetChatSession(claude.ID, "claude-session", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.SetChatSession(codex.ID, "acp-session", ""); err != nil {
		t.Fatal(err)
	}
	for session, want := range map[string]string{"claude-session": claude.ID, "acp-session": codex.ID, codex.ID: codex.ID, claude.ID: "", "": "", "other": ""} {
		if got, err := s.ChatOfSession(session); err != nil || got != want {
			t.Errorf("ChatOfSession(%q) = %q, %v; want %q", session, got, err, want)
		}
	}
}
