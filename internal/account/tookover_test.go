package account_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/proc"
)

// A kamar that updates itself runs the new one with the folder its tasks had moved to in CLAUDE_CONFIG_DIR, and one from
// before kamar kept the user's says nothing of theirs.
func TestAKamarThatTakesOverKnowsTheUsersFolderFromTheTasks(t *testing.T) {
	for _, c := range []struct {
		name         string
		started      string
		named, saved string
		usesOwn      bool
		want         string
	}{
		{"the settings name the folder it started with", ".claude-agents", "~/.claude-agents", "", true, ".claude"},
		{"what Settings said last names it", ".claude-work", "~/.claude-agents", "~/.claude-work", true, ".claude"},
		{"nothing names it", ".claude-mine", "~/.claude-agents", "~/.claude-work", true, ".claude-mine"},
		{"nothing names any", ".claude-mine", "", "", true, ".claude-mine"},
		{"Claude Code was never used in ~/.claude", ".claude-agents", "~/.claude-agents", "", false, ".claude-agents"},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, c.started))
			t.Setenv("KAMAR_USER_CLAUDE_CONFIG_DIR", "")
			os.Unsetenv("KAMAR_USER_CLAUDE_CONFIG_DIR")
			if c.usesOwn {
				write(t, filepath.Join(home, ".claude.json"), "{}")
			}
			kept := filepath.Join(t.TempDir(), "chat-folder.json")
			if c.saved != "" {
				write(t, kept, `{"folder":null,"tasks":"`+c.saved+`"}`)
			}
			if err := account.TookOver(kept, c.named); err != nil {
				t.Fatal(err)
			}
			// The tasks move on, and the user's folder stays the one it was.
			if _, err := account.UseForTasks(filepath.Join(home, ".claude-next")); err != nil {
				t.Fatal(err)
			}
			if got, want := proc.UserClaudeConfig(), filepath.Join(home, c.want); got != want {
				t.Errorf("the user's folder is %s, not %s", got, want)
			}
		})
	}
}

// What the kamar before said of the user's folder is what counts, even when it is the one of the tasks.
func TestAKamarThatTakesOverGoesByTheUsersFolderItIsTold(t *testing.T) {
	home := t.TempDir()
	mine := filepath.Join(home, ".claude-mine")
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", mine)
	t.Setenv("KAMAR_USER_CLAUDE_CONFIG_DIR", mine)
	write(t, filepath.Join(home, ".claude.json"), "{}")
	if err := account.TookOver("", "~/.claude-mine"); err != nil {
		t.Fatal(err)
	}
	if got := proc.UserClaudeConfig(); got != mine {
		t.Errorf("the user's folder is %s, not %s", got, mine)
	}
}
