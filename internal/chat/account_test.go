package chat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/agent/chattest"
)

func TestAConversationWhoseAccountIsMissingNeverRunsWithTheOneOfTheTasks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude-tasks"))
	bin, dir := chattest.Claude(t)
	k := &account.Keeper{Data: t.TempDir()}
	h := &Host{Binary: bin, Data: t.TempDir(), Account: k.Dir, OnLine: func(string, []byte) {}, OnEnd: func(string, string, error) {}}
	t.Cleanup(h.CloseAll)

	own := "~/.claude-chats"
	k.Settle(&own)
	if err := h.Start("c-1", Spec{Repo: t.TempDir()}); err == nil || !strings.Contains(err.Error(), ".claude-chats is not a folder") {
		t.Errorf("with its account missing the conversation started: %v", err)
	}
	if ran := chattest.Read(t, dir, "pids"); ran != "" {
		t.Errorf("Claude Code ran, as %s", ran)
	}

	// With the folder there, the same conversation runs.
	if err := os.Mkdir(filepath.Join(home, ".claude-chats"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := h.Start("c-1", Spec{Repo: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	chattest.Eventually(t, "Claude Code to run", func() bool { return chattest.Read(t, dir, "pids") != "" })
}
