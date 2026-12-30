package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/proc"
	"github.com/17tayyy/kamar/internal/store"
)

// serverTells keeps what kamar's server says of its own accounts.
func (k *kit) serverTells(tasks string, known ...account.Known) {
	k.t.Helper()
	if err := k.s.KeepAccount("", account.Report{Accounts: &account.Accounts{Tasks: tasks, Known: known}}); err != nil {
		k.t.Fatal(err)
	}
}

// TestTheServersAgentsWaitForThePlanOfTheirOwnAccount: the tasks of the workstation move to an account with room, and
// its usage is the last kamar keeps of the tasks, while the server's account is over the limit it stops at.
func TestTheServersAgentsWaitForThePlanOfTheirOwnAccount(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Tools.Pause = func() plan.Limits { return plan.Limits{FiveHour: 0.9, SevenDay: 0.9} }
	runs := filepath.Join(t.TempDir(), "runs")
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte(strings.Replace(approvesNotes, "cat > /dev/null", "cat > /dev/null; echo ran >> '"+runs+"'", 1)), 0o755); err != nil {
		t.Fatal(err)
	}
	k.s.Strange.Runner, k.s.Strange.Held = agent.Runner{Binary: bin}, k.s.OwnHeld
	ran := func() int { data, _ := os.ReadFile(runs); return strings.Count(string(data), "ran") }

	k.serverTells("~/.claude", signedIn("~/.claude", "server@example.com", used(0.91, 48*time.Hour)))
	desk := k.worker("workstation", 1)
	desk.pollAccounts()
	desk.tell("~/.claude", signedIn("~/.claude", "me@example.com", used(0.20, 48*time.Hour)))
	if err := k.s.Store.SetUsageOf("workstation", *used(0.20, 48*time.Hour), time.Now()); err != nil {
		t.Fatal(err)
	}
	if u, _, _ := k.s.Store.Usage(); u.SevenDay.Utilization != 0.20 {
		t.Fatalf("the plan of the tasks as a whole is at %v, not that of the workstation's", u.SevenDay.Utilization)
	}
	if _, err := k.s.Store.Propose(store.Proposal{Why: "what a task learned", Items: []store.Item{{Kind: store.ItemNote, Shelf: "me", Task: "no-tables: prose",
		Note: "---\nname: no-tables\ndescription: Answers carry no tables\nkind: preference\nscope: global\n---\n\nThe user wants prose, never a table.\n"}}}); err != nil {
		t.Fatal(err)
	}

	t.Logf("the server's account is at 91%% and the workstation's at 20%%: held, as %q", k.s.OwnHeld())
	if n, err := k.s.Strange.ReviewWaiting(t.Context(), 5); n != 0 || err != nil || ran() != 0 {
		t.Fatalf("with the server's account over its limit the reviewer looked at %d (%v) in %d runs", n, err, ran())
	}

	// The other way round: the workstation's plan is full, and the server's account has room again.
	k.serverTells("~/.claude", signedIn("~/.claude", "server@example.com", used(0.30, 48*time.Hour)))
	if err := k.s.Store.SetUsageOf("workstation", *used(0.97, 48*time.Hour), time.Now()); err != nil {
		t.Fatal(err)
	}
	if n, err := k.s.Strange.ReviewWaiting(t.Context(), 5); n != 1 || err != nil || ran() != 1 {
		t.Errorf("with room in the server's account the reviewer looked at %d (%v) in %d runs", n, err, ran())
	}
}

func TestTheServersPlanIsNeverThatOfAnotherAccount(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Tools.Pause = func() plan.Limits { return plan.Limits{FiveHour: 0.9, SevenDay: 0.9} }
	desk := k.worker("workstation", 1)
	desk.pollAccounts()
	desk.tell("~/.claude", signedIn("~/.claude", "me@example.com", used(0.97, 48*time.Hour)))
	k.s.Store.SetUsageOf("workstation", *used(0.97, 48*time.Hour), time.Now())

	// Kamar knows whose the server's account is and has not read its plan.
	k.serverTells("~/.claude", signedIn("~/.claude", "server@example.com", nil))
	if why := k.s.OwnHeld(); why != "" {
		t.Errorf("the server's agents wait for the plan of another account: %s", why)
	}
	// Its Settings name a folder that is not there, which leaves the tasks to the one they run with.
	gone := "~/.claude-gone"
	if err := k.s.nameTasksFolder("", gone); err != nil {
		t.Fatal(err)
	}
	k.serverTells("~/.claude", signedIn("~/.claude", "server@example.com", used(0.95, 48*time.Hour)))
	if why := k.s.OwnHeld(); !strings.Contains(why, "95% of the week") {
		t.Errorf("held, as %q, not for the account the server's tasks run with", why)
	}
}

// TestTheServersAgentsRunWithTheAccountWhosePlanLetsThem: kamar mcp, another process, moves the server's tasks from an
// account over its limit to one with room, which kamar serve has not heard of yet when its reviewer looks.
func TestTheServersAgentsRunWithTheAccountWhosePlanLetsThem(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Tools.Pause = func() plan.Limits { return plan.Limits{FiveHour: 0.9, SevenDay: 0.9} }
	home := t.TempDir()
	t.Setenv("HOME", home)
	full, roomy := filepath.Join(home, ".claude-full"), filepath.Join(home, ".claude-roomy")
	for _, dir := range []string{full, roomy} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("CLAUDE_CONFIG_DIR", full)
	k.s.Accounts = &account.Keeper{Data: t.TempDir(), Own: func() string { return "" }, Say: func(string) {}}
	k.serverTells("~/.claude-full", signedIn("~/.claude-full", "server@example.com", used(0.95, 48*time.Hour)),
		signedIn("~/.claude-roomy", "spare@example.com", used(0.10, 48*time.Hour)))
	if why := k.s.OwnHeld(); !strings.Contains(why, "95% of the week") || os.Getenv("CLAUDE_CONFIG_DIR") != full {
		t.Fatalf("held, as %q, with the account in %s", why, os.Getenv("CLAUDE_CONFIG_DIR"))
	}

	for _, to := range []string{"~/.claude-roomy", account.MostRoom} {
		t.Setenv("CLAUDE_CONFIG_DIR", full)
		if _, err := (&Server{Store: k.s.Store, Config: k.s.Config}).ChooseAccounts("", &to, nil); err != nil {
			t.Fatal(err)
		}
		if why, with := k.s.OwnHeld(), os.Getenv("CLAUDE_CONFIG_DIR"); why != "" || with != roomy {
			t.Errorf("moved to %s: held, as %q, and an agent that starts runs with %s", to, why, with)
		}
	}
}

// TestTheServersTasksStayWithTheirAccountWhileKamarCannotTellWhichHasTheMostRoom: they go to the account with the most
// room, and kamar then fails to read the plans of the accounts.
func TestTheServersTasksStayWithTheirAccountWhileKamarCannotTellWhichHasTheMostRoom(t *testing.T) {
	k := setup(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	first, roomy := filepath.Join(home, ".claude-first"), filepath.Join(home, ".claude-roomy")
	for _, dir := range []string{first, roomy} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("CLAUDE_CONFIG_DIR", first)
	k.s.Accounts = &account.Keeper{Data: t.TempDir(), Own: func() string { return "" }, Say: func(string) {}}
	k.serverTells("~/.claude-first", signedIn("~/.claude-first", "server@example.com", used(0.60, 48*time.Hour)),
		signedIn("~/.claude-roomy", "spare@example.com", used(0.10, 48*time.Hour)))
	auto := account.MostRoom
	if _, err := k.s.SetAccounts("", &auto, nil); err != nil {
		t.Fatal(err)
	}
	if with := os.Getenv("CLAUDE_CONFIG_DIR"); with != roomy {
		t.Fatalf("with the account with the most room the tasks run with %s", with)
	}

	if _, err := k.s.Store.DB().Exec(`ALTER TABLE account_usage RENAME TO away`); err != nil {
		t.Fatal(err)
	}
	if _, err := k.s.tasksFolder(""); err == nil {
		t.Fatal("kamar still reads the plans of the accounts")
	}
	for what, settle := range map[string]func(){
		"on its own":                 k.s.SettleOwnTasks,
		"before an agent of its own": func() { k.s.OwnHeld() },
		"as Settings are changed":    func() { k.s.SetAccounts("", &auto, nil) },
	} {
		settle()
		if with := os.Getenv("CLAUDE_CONFIG_DIR"); with != roomy {
			t.Errorf("settled %s, the tasks went from %s to %s", what, roomy, with)
			t.Setenv("CLAUDE_CONFIG_DIR", roomy)
		}
	}
}

// TestThePlanOfAComputerIsThatOfItsOwnAccount: what keeps a review from a computer is the plan of the account its tasks go
// to, the same its worker waits for, and never that of the server's.
func TestThePlanOfAComputerIsThatOfItsOwnAccount(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Tools.Pause = func() plan.Limits { return plan.Limits{FiveHour: 0.9, SevenDay: 0.9} }
	desk := k.worker("workstation", 1)
	desk.pollAccounts()
	var device string
	if m, ok := k.s.machineNamed("workstation"); ok {
		device = m.Device
	}
	for name, c := range map[string]struct {
		server, desk         float64
		serverHeld, deskHeld bool
	}{
		"the server's is full":      {server: 0.95, desk: 0.20, serverHeld: true},
		"the workstation's is full": {server: 0.20, desk: 0.95, deskHeld: true},
		"none is":                   {server: 0.20, desk: 0.30},
	} {
		t.Run(name, func(t *testing.T) {
			k.serverTells("~/.claude", signedIn("~/.claude", "server@example.com", used(c.server, 48*time.Hour)))
			desk.tell("~/.claude", signedIn("~/.claude", "me@example.com", used(c.desk, 48*time.Hour)))
			if err := k.s.Store.SetUsageOf("workstation", *used(c.desk, 48*time.Hour), time.Now()); err != nil {
				t.Fatal(err)
			}
			if why := k.s.PlanHeldAt(""); c.serverHeld != strings.Contains(why, "95% of the week") {
				t.Errorf("the server is held as %q", why)
			}
			if why := k.s.PlanHeldAt("workstation"); c.deskHeld != strings.Contains(why, "95% of the week") || c.deskHeld != k.s.holdingFor("workstation", device) {
				t.Errorf("the workstation is held as %q, and its worker held is %v", why, k.s.holdingFor("workstation", device))
			}
		})
	}
}

// With the account with the most room chosen, the folder the server had its tasks in is the one it said it ran them with:
// just updated, it takes that one as theirs, and not the user's; started anew, the one it starts with is the user's.
func TestTheServerTellsTheUsersFolderFromTheTasksOnlyAsItWasUpdated(t *testing.T) {
	for _, c := range []struct {
		name, chosen string
		updated      bool
		kept, want   string
	}{
		{"just updated, with the most room chosen", account.MostRoom, true, "", ".claude"},
		{"just updated, with none chosen", "", true, "", ".claude-work"},
		{"just updated from one that kept it", account.MostRoom, true, ".claude-mine", ".claude-mine"},
		{"started anew, with the most room chosen", account.MostRoom, false, "", ".claude-work"},
		{"started anew, with that one chosen", "~/.claude-work", false, ".claude", ".claude-work"},
	} {
		t.Run(c.name, func(t *testing.T) {
			k := setup(t)
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude-work"))
			t.Setenv("KAMAR_USER_CLAUDE_CONFIG_DIR", "")
			os.Unsetenv("KAMAR_USER_CLAUDE_CONFIG_DIR")
			if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte("{}"), 0o600); err != nil {
				t.Fatal(err)
			}
			k.serverTells("~/.claude-work", signedIn("~/.claude-work", "work@example.com", used(0.2, 48*time.Hour)))
			if err := k.s.Config.Update(func(cfg *config.Config) error { cfg.ClaudeConfig = c.chosen; return nil }); err != nil {
				t.Fatal(err)
			}
			kept := filepath.Join(k.s.Data, "user-claude-folder")
			if c.kept != "" {
				if err := os.WriteFile(kept, []byte(filepath.Join(home, c.kept)), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := k.s.KeepUserFolder(c.updated); err != nil {
				t.Fatal(err)
			}
			want := filepath.Join(home, c.want)
			if got := proc.UserClaudeConfig(); got != want {
				t.Errorf("the user's folder is %s, not %s", got, want)
			}
			if got, err := os.ReadFile(kept); err != nil || string(got) != want {
				t.Errorf("the server keeps %s for its next update (%v), not %s", got, err, want)
			}
		})
	}
}
