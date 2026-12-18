package agent

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestARunSaysWhoseAccountItsUsageIsOf has the account of kamar's tasks move while a run goes on: the run spends the
// one it started with, and so its events and its usage say that folder, while the next run says the new one.
func TestARunSaysWhoseAccountItsUsageIsOf(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude-work"))
	bin, _ := fakeClaude(t, `cat "$(dirname "$0")/stream"`)
	var folders []string
	var said []Usage
	r := Runner{Binary: bin, OnEvent: func(e Event) {
		if e.Type == "system" {
			os.Unsetenv("CLAUDE_CONFIG_DIR")
		}
		folders = append(folders, e.Folder)
		if u, ok := UsageOf(e); ok {
			said = append(said, u)
		}
	}}
	res, err := r.Run(context.Background(), Spec{Dir: t.TempDir(), Prompt: "Read hello.txt"})
	if err != nil {
		t.Fatal(err)
	}
	for i, f := range folders {
		if f != "~/.claude-work" {
			t.Errorf("event %d of the run says %q", i, f)
		}
	}
	if len(said) != 1 || said[0].Folder != "~/.claude-work" || said[0].SevenDay.Utilization != 0.57 {
		t.Errorf("the usage its events said: %+v", said)
	}
	if res.Usage.Folder != "~/.claude-work" {
		t.Errorf("the usage of the run is of %q", res.Usage.Folder)
	}

	r.OnEvent = nil
	if res, err = r.Run(context.Background(), Spec{Dir: t.TempDir(), Prompt: "Read hello.txt"}); err != nil || res.Usage.Folder != "~/.claude" {
		t.Errorf("the next run, with Claude Code's own folder: %q, %v", res.Usage.Folder, err)
	}
	// What a run says of a plan it read from a folder of its own, as the accounts of a computer are read, is of that one.
	ask := usageClaude(t, `{"type":"result","subtype":"success","result":"Current session: 10% used · resets 4pm (UTC)\nCurrent week (all models): 50% used · resets Dec 1, 9am (UTC)"}`)
	u, _, err := Runner{Binary: ask, ConfigDir: filepath.Join(home, ".claude-chats")}.ReadUsage(context.Background(), t.TempDir())
	if err != nil || u.Folder != "~/.claude-chats" || u.SevenDay.Utilization != 0.5 {
		t.Errorf("the usage read from ~/.claude-chats: %+v, %v", u, err)
	}
	// A folder outside the home folder is said whole.
	t.Setenv("CLAUDE_CONFIG_DIR", "/srv/claude")
	if res, err = r.Run(context.Background(), Spec{Dir: t.TempDir(), Prompt: "Read hello.txt"}); err != nil || res.Usage.Folder != "/srv/claude" {
		t.Errorf("a run with /srv/claude: %q, %v", res.Usage.Folder, err)
	}
}
