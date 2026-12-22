package agent

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/proc"
)

func TestRunSaysClaudeCodeIsNotInstalled(t *testing.T) {
	for _, bin := range []string{filepath.Join(t.TempDir(), "claude"), "kamar-no-such-claude"} {
		_, err := Runner{Binary: bin}.Run(context.Background(), Spec{Dir: t.TempDir(), Prompt: "hi"})
		if !errors.Is(err, ErrNotInstalled) || Unavailable(err) != ErrNotInstalled {
			t.Errorf("%s: %v", bin, err)
		}
	}
	// A folder that is gone is not a missing Claude Code.
	bin, _ := fakeClaude(t, `cat "$(dirname "$0")/stream"`)
	_, err := Runner{Binary: bin}.Run(context.Background(), Spec{Dir: filepath.Join(t.TempDir(), "gone"), Prompt: "hi"})
	if err == nil || Unavailable(err) != nil {
		t.Errorf("a run in a folder that is gone: %v", err)
	}
}

func TestRunSaysClaudeCodeIsNotSignedIn(t *testing.T) {
	for _, text := range []string{"Not logged in · Please run /login", "Invalid API key · Please run /login"} {
		bin, _ := fakeClaude(t, `echo '{"type":"result","subtype":"success","is_error":true,"result":"`+text+`","session_id":"s-1","num_turns":1}'`)
		res, err := Runner{Binary: bin}.Run(context.Background(), Spec{Dir: t.TempDir(), Prompt: "hi"})
		if !errors.Is(err, ErrSignedOut) || Unavailable(err) != ErrSignedOut || res.Text != text || res.SessionID != "s-1" {
			t.Errorf("%q: %+v, %v", text, res, err)
		}
	}
	// An agent that only speaks of signing in, with no error, is no signed-out Claude Code.
	bin, _ := fakeClaude(t, `echo '{"type":"result","subtype":"success","is_error":false,"result":"The page asks you: please run /login","session_id":"s-1","num_turns":4}'`)
	if _, err := (Runner{Binary: bin}).Run(context.Background(), Spec{Dir: t.TempDir(), Prompt: "hi"}); err != nil {
		t.Errorf("an agent that answered: %v", err)
	}
}

// TestARunWhoseKeyIsNotTakenAsksForTheKey has Claude Code answer as 2.1.349 does to a key the API does not know.
func TestARunWhoseKeyIsNotTakenAsksForTheKey(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	proc.SetClaudeAccounts(map[string][]string{filepath.Join(home, ".claude-api"): {"ANTHROPIC_API_KEY=sk-test-1"}, filepath.Join(home, ".claude-bare"): nil})
	OnSignedOut = func(folder string) { t.Errorf("kamar reads whose %s is again", folder) }
	t.Cleanup(func() { proc.SetClaudeAccounts(nil); OnSignedOut = nil })
	for folder, text := range map[string]string{".claude-api": "Invalid API key · Fix external API key", ".claude-bare": "Not logged in · Please run /login"} {
		bin, _ := fakeClaude(t, `echo '{"type":"result","subtype":"success","is_error":true,"result":"`+text+`","session_id":"s-1","num_turns":1}'`)
		_, err := Runner{Binary: bin, ConfigDir: filepath.Join(home, folder)}.Run(context.Background(), Spec{Dir: t.TempDir(), Prompt: "hi"})
		if why := Unavailable(err); why != ErrKeyRefused || !Said(why.Error()) || strings.Contains(why.Error(), "/login") {
			t.Errorf("%s: %v", folder, err)
		}
	}
}

// TestARunThatIsSignedOutIsHeardOf has claude -p answer as Claude Code 2.1.354 did with --bare and no key.
func TestARunThatIsSignedOutIsHeardOf(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Cleanup(func() { OnSignedOut = nil })
	var heard []string
	OnSignedOut = func(folder string) { heard = append(heard, folder) }
	real, err := filepath.Abs(filepath.Join("testdata", "signed-out.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	bin, _ := fakeClaude(t, `cat "`+real+`"; exit 1`)
	r := Runner{Binary: bin, ConfigDir: filepath.Join(home, ".claude-work")}
	if _, err := r.Run(context.Background(), Spec{Dir: t.TempDir(), Prompt: "hi"}); !errors.Is(err, ErrSignedOut) {
		t.Errorf("err = %v", err)
	}
	bin, _ = fakeClaude(t, `echo '{"type":"result","subtype":"success","result":"Done.","session_id":"s-1"}'`)
	if _, err := (Runner{Binary: bin}).Run(context.Background(), Spec{Dir: t.TempDir(), Prompt: "hi"}); err != nil {
		t.Error(err)
	}
	if len(heard) != 1 || heard[0] != "~/.claude-work" {
		t.Errorf("heard of %q", heard)
	}
}

// TestAReadingOfThePlanThatIsSignedOutIsNoNews has /usage itself answer that nobody is signed in: who asked for the
// plan knows, and asking again for that would never end.
func TestAReadingOfThePlanThatIsSignedOutIsNoNews(t *testing.T) {
	t.Cleanup(func() { OnSignedOut = nil })
	OnSignedOut = func(folder string) { t.Errorf("a reading of the plan put %s in doubt", folder) }
	real, err := filepath.Abs(filepath.Join("testdata", "signed-out.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	bin, dir := fakeClaude(t, `cat "`+real+`"; exit 1`)
	if _, _, err := (Runner{Binary: bin}).AskUsage(context.Background(), filepath.Join(dir, "usage")); !errors.Is(err, ErrSignedOut) || !Unread(err) {
		t.Errorf("err = %v", err)
	}
}
