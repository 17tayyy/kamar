package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/plan"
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
	k.s.Tools.Pause = plan.Limits{FiveHour: 0.9, SevenDay: 0.9}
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
	k.s.Tools.Pause = plan.Limits{FiveHour: 0.9, SevenDay: 0.9}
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
