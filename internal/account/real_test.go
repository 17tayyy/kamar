package account_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/account"
)

// TestRealClaudeSignsInWithNoTerminal has the claude on PATH begin signing in, in a folder of its own with no account:
// it gives Claude's page and refuses a false code through pipes, as the button of Settings needs. It spends nothing, and
// runs only with KAMAR_REAL_CLAUDE=1.
func TestRealClaudeSignsInWithNoTerminal(t *testing.T) {
	if os.Getenv("KAMAR_REAL_CLAUDE") != "1" {
		t.Skip("set KAMAR_REAL_CLAUDE=1 to run the real claude")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("DISABLE_AUTOUPDATER", "1")
	var said reports
	k := &account.Keeper{Data: t.TempDir(), Tell: said.tell}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	stage := func(want string) account.Login {
		t.Helper()
		l := *said.wait(t, want, func(r account.Report) bool { return r.Login != nil && r.Login.Stage == want }).Login
		page, _, _ := strings.Cut(l.URL, "?")
		t.Logf("%s: page %q, error %q", l.Stage, page, l.Error)
		return l
	}
	k.Do(ctx, account.Order{Do: "start"})
	if l := stage(account.Waiting); !strings.HasPrefix(l.URL, "https://claude.") || !strings.Contains(l.URL, "/oauth/authorize?") {
		t.Errorf("Claude's page is %q", l.URL)
	}
	k.Do(ctx, account.Order{Do: "code", Code: "false-code#false-state"})
	if l := stage(account.Failed); !strings.Contains(l.Error, "code") {
		t.Errorf("a false code ends with %q", l.Error)
	}
	who, err := account.Identify(ctx, "claude", filepath.Join(home, ".claude-chats"))
	t.Logf("claude auth status there: %+v, %v", who, err)
	if err != nil || who.SignedIn {
		t.Errorf("after a false code the account is %+v, %v", who, err)
	}
}
