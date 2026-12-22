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

func TestTheKeeperListsTheAccountsHereAndMovesTheTasksBetweenThem(t *testing.T) {
	home, bin := setup(t)
	write(t, filepath.Join(home, ".claude", "who"), "me@example.com")
	write(t, filepath.Join(home, ".claude", "used"), "5")
	write(t, filepath.Join(home, ".claude-work", "who"), "work@example.com")
	write(t, filepath.Join(home, ".claude-work", "used"), "30")
	write(t, filepath.Join(home, ".claude-work", ".claude.json"), "{}")
	// A folder of Claude Code's that no account is signed in to is none to choose.
	write(t, filepath.Join(home, ".claude-old", ".claude.json"), "{}")
	data := t.TempDir()
	kept := filepath.Join(data, "chat-folder.json")
	var said reports
	k := &account.Keeper{Bin: bin, Data: data, Kept: kept, Own: func() string { return "~/.claude" }, Tell: said.tell, Look: 5 * time.Millisecond}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); k.Run(ctx) }()
	t.Cleanup(func() { stop(); <-done })

	r := said.wait(t, "the accounts here", func(r account.Report) bool { return r.Accounts != nil && len(r.Accounts.Known) == 3 })
	emails := map[string]string{}
	used := map[string]float64{}
	for _, a := range r.Accounts.Known {
		emails[a.Folder] = a.Email
		if a.Usage != nil {
			used[a.Folder] = a.Usage.FiveHour.Utilization
		}
	}
	if r.Accounts.Tasks != "~/.claude-tasks" || emails["~/.claude"] != "me@example.com" || emails["~/.claude-work"] != "work@example.com" ||
		emails["~/.claude-tasks"] != "tasks@example.com" || used["~/.claude-work"] != 0.3 || used["~/.claude-tasks"] != 0.8 {
		t.Errorf("accounts here: %+v", r.Accounts)
	}

	work := "~/.claude-work"
	k.SettleTasks(&work)
	if got := os.Getenv("CLAUDE_CONFIG_DIR"); got != filepath.Join(home, ".claude-work") {
		t.Errorf("the tasks run with %q", got)
	}
	said.wait(t, "the tasks on the other account", func(r account.Report) bool { return r.Accounts != nil && r.Accounts.Tasks == "~/.claude-work" })
	// Which account runs the tasks changed, not how much of each plan is used: none was read again.
	for _, f := range []string{".claude", ".claude-work", ".claude-tasks"} {
		if asked, _ := os.ReadFile(filepath.Join(home, f, "asked")); strings.Count(string(asked), "\n") != 1 {
			t.Errorf("the plan of %s was read %d times", f, strings.Count(string(asked), "\n"))
		}
	}

	// The worker starts again with the account it was set up with: the tasks go back to the one chosen.
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude-tasks"))
	again := &account.Keeper{Bin: bin, Data: data, Kept: kept, Own: func() string { return "~/.claude" }}
	again.UseTasks()
	if got := os.Getenv("CLAUDE_CONFIG_DIR"); got != filepath.Join(home, ".claude-work") {
		t.Errorf("once started again the tasks run with %q", got)
	}

	// Claude Code's own folder goes without the variable, and none takes them back to the one it was set up with.
	own := "~/.claude"
	again.SettleTasks(&own)
	if got, set := os.LookupEnv("CLAUDE_CONFIG_DIR"); set {
		t.Errorf("with Claude Code's own folder the tasks run with %q", got)
	}
	again.SettleTasks(nil)
	if got := os.Getenv("CLAUDE_CONFIG_DIR"); got != filepath.Join(home, ".claude-tasks") {
		t.Errorf("with none chosen the tasks run with %q", got)
	}
	missing := "~/.claude-gone"
	again.SettleTasks(&missing)
	if got := os.Getenv("CLAUDE_CONFIG_DIR"); got != filepath.Join(home, ".claude-tasks") {
		t.Errorf("a folder that is not there sent the tasks to %q", got)
	}
}

// TestTheKeeperKeepsWhetherTheTasksAccountIsPaidByUse is for another process here, as kamar doctor, which is not given the
// accounts paid by use: it says so of the tasks' one, without its key, also of a file a kamar before left.
func TestTheKeeperKeepsWhetherTheTasksAccountIsPaidByUse(t *testing.T) {
	home, bin := setup(t)
	write(t, filepath.Join(home, ".claude-work", ".claude.json"), "{}")
	t.Cleanup(func() { account.UsePaid(nil) })
	if err := account.UsePaid([]account.Paid{{Folder: "~/.claude-api", Kind: account.APIKey, Secrets: map[string]string{account.AnthropicKey: "sk-test-1"}}}); err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(t.TempDir(), "chat-folder.json")
	write(t, kept, `{"folder":null,"tasks":"~/.claude-api"}`)
	k := &account.Keeper{Bin: bin, Data: t.TempDir(), Kept: kept, Own: func() string { return "" }, Say: func(string) {}}
	for _, c := range []struct {
		folder string
		byUse  bool
	}{{"~/.claude-api", true}, {"~/.claude-work", false}, {"~/.claude-api", true}} {
		k.SettleTasks(&c.folder)
		if folder, byUse := account.KeptTasks(kept); folder != c.folder || byUse != c.byUse {
			t.Errorf("with %s chosen, %s is kept, paid by use = %v", c.folder, folder, byUse)
		}
	}
	if raw, err := os.ReadFile(kept); err != nil || strings.Contains(string(raw), "sk-test-1") {
		t.Errorf("the file has the key: %s, %v", raw, err)
	}
	k.SettleTasks(nil)
	if folder, byUse := account.KeptTasks(kept); folder != "" || byUse {
		t.Errorf("with none chosen, %q is kept, paid by use = %v", folder, byUse)
	}
}

func TestSigningInToAnotherAccountKeepsItApartAndKnowsIt(t *testing.T) {
	home, bin := setup(t)
	write(t, filepath.Join(home, ".claude", "who"), "me@example.com")
	write(t, filepath.Join(home, ".claude", "used"), "5")
	data := t.TempDir()
	var said reports
	k := &account.Keeper{Bin: bin, Data: data, Kept: filepath.Join(data, "chat-folder.json"), Own: func() string { return "~/.claude" }, Tell: said.tell,
		Look: 5 * time.Millisecond}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); k.Run(ctx) }()
	t.Cleanup(func() { stop(); <-done })
	stage := func(want string) account.Login {
		t.Helper()
		return *said.wait(t, want, func(r account.Report) bool { return r.Login != nil && r.Login.Stage == want }).Login
	}
	signIn := func() string {
		t.Helper()
		k.Do(ctx, account.Order{Do: "start", For: account.AddAccount})
		l := stage(account.Waiting)
		if l.For != account.AddAccount {
			t.Errorf("signing in to another account says it is for %q", l.For)
		}
		k.Do(ctx, account.Order{Do: "code", For: account.AddAccount, Code: "good"})
		return stage(account.Done).Folder
	}

	// Claude Code here keeps its login out of the folder, as on macOS: the folders signed in to are known all the same,
	// and the second login never goes to the folder of the first.
	first, second := signIn(), signIn()
	if first != "~/.claude-2" || second != "~/.claude-3" {
		t.Errorf("signed in to %s and then %s", first, second)
	}
	r := said.wait(t, "both new accounts", func(r account.Report) bool {
		if r.Accounts == nil {
			return false
		}
		n := 0
		for _, a := range r.Accounts.Known {
			if (a.Folder == first || a.Folder == second) && a.Email == "chats@example.com" {
				n++
			}
		}
		return n == 2
	})
	if r.State.Folder != "~/.claude" || r.Accounts.Tasks != "~/.claude-tasks" {
		t.Errorf("signing in to another account moved the chats to %q and the tasks to %q", r.State.Folder, r.Accounts.Tasks)
	}

	k.Do(ctx, account.Order{Do: "start", For: account.AddAccount, Folder: "~/.claude-tasks"})
	if l := stage(account.Failed); !strings.Contains(l.Error, "the account the tasks use") {
		t.Errorf("signing in to the folder of the tasks: %+v", l)
	}

	// kamar started again still knows them.
	again := &account.Keeper{Bin: bin, Data: data, Kept: filepath.Join(data, "chat-folder.json"), Own: func() string { return "~/.claude" }}
	var said2 reports
	again.Tell, again.Look = said2.tell, 5*time.Millisecond
	ctx2, stop2 := context.WithCancel(context.Background())
	done2 := make(chan struct{})
	go func() { defer close(done2); again.Run(ctx2) }()
	t.Cleanup(func() { stop2(); <-done2 })
	said2.wait(t, "the new accounts once started again", func(r account.Report) bool { return r.Accounts != nil && len(r.Accounts.Known) == 4 })
}

// Neither the tasks nor the settings name the folder, and only its Problem says there may be an account in it.
func TestAnAccountClaudeCodeDidNotIdentifyIsToldWithItsProblem(t *testing.T) {
	home, bin := setup(t)
	write(t, filepath.Join(home, ".claude-work", ".claude.json"), "{}")
	write(t, filepath.Join(home, ".claude-work", "busy"), "")
	write(t, filepath.Join(home, ".claude-old", ".claude.json"), "{}")
	var said reports
	k := &account.Keeper{Bin: bin, Data: t.TempDir(), Tell: said.tell, Look: 5 * time.Millisecond}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); k.Run(ctx) }()
	t.Cleanup(func() { stop(); <-done })
	r := said.wait(t, "the accounts here", func(r account.Report) bool { return r.Accounts != nil })
	problems := map[string]string{}
	for _, a := range r.Accounts.Known {
		problems[a.Folder] = a.Problem
	}
	if _, old := problems["~/.claude-old"]; old || !strings.Contains(problems["~/.claude-work"], "whose account it is") {
		t.Errorf("accounts here: %+v", r.Accounts.Known)
	}
}

// TestTheKeeperSaysWhichSignInsHaveAPlan has Claude Code name no plan: one whose usage /usage gives has one all the same.
// Another account signed in to in that folder, with the same email, is asked again.
func TestTheKeeperSaysWhichSignInsHaveAPlan(t *testing.T) {
	home, bin := setup(t)
	write(t, bin, strings.NewReplacer(`\"subscriptionType\": \"max\"`, `\"subscriptionType\": \"$(cat "$dir/plan" 2>/dev/null)\"`, `read -r prompt`,
		`[ ! -f "$dir/console" ] || { cat "`+bareUsage(t)+`"; exit 0; }
	read -r prompt`).Replace(fakeClaude))
	dir := filepath.Join(home, ".claude-tasks")
	write(t, filepath.Join(dir, "plan"), "max")
	var r reports
	k := &account.Keeper{Bin: bin, Data: filepath.Join(home, "data"), Tell: r.tell, Say: func(string) {}, Look: 5 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); k.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	reads := func(what, plan string, planned bool) {
		t.Helper()
		r.wait(t, what, func(r account.Report) bool {
			return r.Accounts != nil && len(r.Accounts.Known) == 1 && r.Accounts.Known[0].Plan == plan && r.Accounts.Known[0].Planned == planned &&
				(r.Accounts.Known[0].Usage != nil) == planned
		})
	}
	reads("a plan Claude Code names", "max", true)
	write(t, filepath.Join(dir, "console"), "")
	if err := os.Remove(filepath.Join(dir, "plan")); err != nil {
		t.Fatal(err)
	}
	k.Wake()
	reads("an account with no plan, with the same email", "", false)
	if err := os.Remove(filepath.Join(dir, "console")); err != nil {
		t.Fatal(err)
	}
	k.Wake()
	reads("a plan /usage gives and nothing names", "", true)
}
