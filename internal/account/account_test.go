package account_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/account"
)

// fakeClaude is a claude whose accounts are the file who of each folder of configuration, and whose claude auth login
// takes the code good.
const fakeClaude = `#!/bin/sh
dir="${CLAUDE_CONFIG_DIR:-$HOME/.claude}"
case "$1 $2" in
"auth status")
	[ ! -f "$dir/busy" ] || { echo "timed out" >&2; exit 1; }
	[ -f "$dir/who" ] || { echo '{"loggedIn": false}'; exit 1; }
	echo "{\"loggedIn\": true, \"email\": \"$(cat "$dir/who")\", \"subscriptionType\": \"max\"}" ;;
"auth login")
	printf 'Opening browser to sign in\nIf the browser did not open, visit:\nhttps://claude.example.com/authorize?x=1\nPaste code here if prompted > '
	read -r code
	[ "$code" = good ] || { echo "That code was not accepted." >&2; exit 1; }
	echo chats@example.com > "$dir/who" ;;
*)
	read -r prompt
	echo "$prompt" >> "$dir/asked"
	[ ! -f "$dir/odd" ] || { echo '{"type":"result","subtype":"success","result":"Your plan is fine."}'; exit 0; }
	printf '{"type":"result","subtype":"success","result":"Current session: %s%% used\\nCurrent week (all models): 9%% used"}\n' "$(cat "$dir/used")" ;;
esac
`

func setup(t *testing.T) (home, bin string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude-tasks"))
	bin = filepath.Join(home, "claude")
	write(t, bin, fakeClaude)
	if err := os.Chmod(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(home, ".claude-tasks", "who"), "tasks@example.com")
	write(t, filepath.Join(home, ".claude-tasks", "used"), "80")
	return home, bin
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

type reports struct {
	mu  sync.Mutex
	all []account.Report
}

func (r *reports) tell(_ context.Context, got account.Report) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.all = append(r.all, got)
	return nil
}

// wait returns the next report that ok takes.
func (r *reports) wait(t *testing.T, what string, ok func(account.Report) bool) account.Report {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		r.mu.Lock()
		for i, got := range r.all {
			if ok(got) {
				r.all = r.all[i+1:]
				r.mu.Unlock()
				return got
			}
		}
		r.mu.Unlock()
	}
	t.Fatalf("no report of %s", what)
	return account.Report{}
}

func TestTheKeeperReadsThePlanOfEachAccount(t *testing.T) {
	home, bin := setup(t)
	write(t, filepath.Join(home, ".claude", "who"), "me@example.com")
	write(t, filepath.Join(home, ".claude", "used"), "5")
	var said reports
	k := &account.Keeper{Bin: bin, Data: t.TempDir(), Own: func() string { return "~/.claude" }, Tell: said.tell, Look: 5 * time.Millisecond}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); k.Run(ctx) }()
	t.Cleanup(func() { stop(); <-done })

	r := said.wait(t, "both accounts", func(r account.Report) bool { return r.State != nil && r.State.Folder != "" })
	if r.State.Chats.Email != "me@example.com" || r.State.Tasks.Email != "tasks@example.com" || r.State.Problem != "" {
		t.Errorf("accounts: %+v", r.State)
	}
	if r.ChatsUsage == nil || r.ChatsUsage.FiveHour.Utilization != 0.05 || r.TasksUsage == nil || r.TasksUsage.FiveHour.Utilization != 0.8 {
		t.Errorf("usage of the chats %+v, of the tasks %+v", r.ChatsUsage, r.TasksUsage)
	}

	// Settings win over the computer's own, and a folder that is not there never sends the chats to the other account.
	gone := "~/missing"
	k.Settle(&gone)
	if dir, err := k.Dir(); err == nil {
		t.Errorf("a folder that is not there gave %q", dir)
	}
	said.wait(t, "the folder that is not there", func(r account.Report) bool { return r.State != nil && strings.Contains(r.State.Problem, "missing") })
	same := ""
	k.Settle(&same)
	if dir, err := k.Dir(); err != nil || dir != "" {
		t.Errorf("with no folder: %q, %v", dir, err)
	}
	said.wait(t, "the account of the tasks", func(r account.Report) bool { return r.State != nil && r.State.Folder == "" })
}

func TestWithNoAccountOfTheirOwnClaudeCodeIsAskedNothing(t *testing.T) {
	home, _ := setup(t)
	var said reports
	k := &account.Keeper{Bin: filepath.Join(home, "no-such-claude"), Data: t.TempDir(), Tell: said.tell, Look: 5 * time.Millisecond}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); k.Run(ctx) }()
	r := said.wait(t, "the only account", func(r account.Report) bool { return r.State != nil })
	stop()
	<-done
	if *r.State != (account.State{}) || r.ChatsUsage != nil || r.TasksUsage != nil {
		t.Errorf("said %+v", r)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude-tasks", "asked")); err == nil {
		t.Error("Claude Code was asked for the usage")
	}
}

func TestSigningInGoesByClaudesPageAndItsCode(t *testing.T) {
	home, bin := setup(t)
	var said reports
	readied := make(chan string, 1)
	k := &account.Keeper{Bin: bin, Data: t.TempDir(), Tell: said.tell, SignedIn: func(_ context.Context, dir string) { readied <- dir }}
	stage := func(want string) account.Login {
		t.Helper()
		return *said.wait(t, want, func(r account.Report) bool { return r.Login != nil && r.Login.Stage == want }).Login
	}
	ctx := context.Background()

	k.Do(ctx, account.Order{Do: "start"})
	if l := stage(account.Waiting); l.URL != "https://claude.example.com/authorize?x=1" || l.Folder != account.DefaultFolder {
		t.Errorf("waits for the code as %+v", l)
	}
	k.Do(ctx, account.Order{Do: "code", Code: "bad"})
	if l := stage(account.Failed); !strings.Contains(l.Error, "not accepted") {
		t.Errorf("a wrong code: %+v", l)
	}
	k.Do(ctx, account.Order{Do: "start"})
	stage(account.Waiting)
	k.Do(ctx, account.Order{Do: "code", Code: "good"})
	stage(account.Done)
	dir := filepath.Join(home, ".claude-chats")
	if got := <-readied; got != dir {
		t.Errorf("readied %s", got)
	}
	if who, err := account.Identify(ctx, bin, dir); err != nil || who.Email != "chats@example.com" {
		t.Errorf("the account: %+v, %v", who, err)
	}
	if who, err := account.Identify(ctx, bin, ""); err != nil || who.Email != "tasks@example.com" {
		t.Errorf("the account of the tasks: %+v, %v", who, err)
	}

	// Signing in never changes the account of the tasks.
	k.Do(ctx, account.Order{Do: "start", Folder: "~/.claude-tasks"})
	if l := stage(account.Failed); !strings.Contains(l.Error, "account of the tasks") {
		t.Errorf("signing in to the folder of the tasks: %+v", l)
	}

	// kamar stopping halfway says so, and not the signal it stopped Claude Code with.
	halfway, stop := context.WithCancel(ctx)
	k.Do(halfway, account.Order{Do: "start"})
	stage(account.Waiting)
	stop()
	if l := stage(account.Failed); !strings.Contains(l.Error, "kamar stopped") {
		t.Errorf("kamar stopped halfway: %+v", l)
	}
}

func TestASessionGoesToTheFolderTheConversationNowRunsWith(t *testing.T) {
	home, _ := setup(t)
	data := t.TempDir()
	old := filepath.Join(home, ".claude-tasks", "projects", "-repo", "s-1.jsonl")
	write(t, old, "old")
	chats := filepath.Join(home, ".claude-chats")
	if err := account.CarrySession(data, chats, "s-1"); err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(chats, "projects", "-repo", "s-1.jsonl")
	if got, _ := os.ReadFile(moved); string(got) != "old" {
		t.Errorf("the session there says %q", got)
	}
	// Back with the account of the tasks, it goes on where it was left.
	write(t, moved, "new")
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(moved, later, later); err != nil {
		t.Fatal(err)
	}
	if err := account.CarrySession(data, "", "s-1"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(old); string(got) != "new" {
		t.Errorf("back with the tasks' account the session says %q", got)
	}
	if err := account.CarrySession(data, chats, "unknown"); err != nil {
		t.Errorf("a session no folder has: %v", err)
	}
}

// The conversations may have run with any folder the user named, not only those kamar knows by name.
func TestASessionIsFoundInEveryFolderTheConversationsRanWith(t *testing.T) {
	home, _ := setup(t)
	data := t.TempDir()
	in := func(folder, session string) string {
		return filepath.Join(home, folder, "projects", "-repo", session+".jsonl")
	}
	carry := func(folder, session string) {
		t.Helper()
		dir := ""
		if folder != "" {
			dir = filepath.Join(home, folder)
		}
		if err := account.CarrySession(data, dir, session); err != nil {
			t.Fatal(err)
		}
	}
	// One starts with the account of the tasks and goes on in another folder; a second one is born there.
	carry("", "")
	write(t, in(".claude-tasks", "s-1"), "first turns")
	carry(".claude-work", "s-1")
	later := time.Now().Add(time.Minute)
	for session, text := range map[string]string{"s-1": "first turns, and the last", "s-2": "born there"} {
		write(t, in(".claude-work", session), text)
		if err := os.Chtimes(in(".claude-work", session), later, later); err != nil {
			t.Fatal(err)
		}
	}
	for _, folder := range []string{".claude-other", ""} {
		carry(folder, "s-1")
		carry(folder, "s-2")
		if folder == "" {
			folder = ".claude-tasks"
		}
		for session, want := range map[string]string{"s-1": "first turns, and the last", "s-2": "born there"} {
			if got, _ := os.ReadFile(in(folder, session)); string(got) != want {
				t.Errorf("in %s %s says %q, not %q", folder, session, got, want)
			}
		}
	}
}

func TestAPlanClaudeCodeSaysNothingOfIsSaidOnce(t *testing.T) {
	home, bin := setup(t)
	write(t, filepath.Join(home, ".claude", "who"), "me@example.com")
	write(t, filepath.Join(home, ".claude", "odd"), "")
	var said reports
	var mu sync.Mutex
	var lines []string
	k := &account.Keeper{Bin: bin, Data: t.TempDir(), Own: func() string { return "~/.claude" }, Tell: said.tell, Every: time.Millisecond, Look: time.Millisecond,
		Say: func(line string) { mu.Lock(); defer mu.Unlock(); lines = append(lines, line) }}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); k.Run(ctx) }()
	for range 3 {
		r := said.wait(t, "the account", func(r account.Report) bool { return r.State != nil })
		if r.State.Chats.Email != "me@example.com" || r.ChatsUsage != nil || r.TasksUsage == nil {
			t.Errorf("said %+v", r)
		}
	}
	stop()
	<-done
	if len(lines) != 1 || !strings.Contains(lines[0], "/usage") || !strings.Contains(lines[0], filepath.Join(home, ".claude")) {
		t.Errorf("its log says %q", lines)
	}
}

func TestWhatSettingsSaidLastHoldsFromTheStart(t *testing.T) {
	home, bin := setup(t)
	kept := filepath.Join(home, "data", "chat-folder.json")
	own := func() string { return "" }
	chats := "~/.claude-chats"
	write(t, filepath.Join(home, ".claude-chats", "who"), "chats@example.com")
	write(t, filepath.Join(home, ".claude-chats", "used"), "5")
	first := &account.Keeper{Bin: bin, Data: t.TempDir(), Own: own, Kept: kept, Tell: (&reports{}).tell}
	first.Settle(&chats)

	// The next time kamar worker starts, before kamar's server answers, it goes by what Settings said.
	var said reports
	next := &account.Keeper{Bin: bin, Data: t.TempDir(), Own: own, Kept: kept, Tell: said.tell, Look: 10 * time.Millisecond}
	if got := next.Folder(); got != chats {
		t.Errorf("before Settings speak, the folder is %q, not %q", got, chats)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); next.Run(ctx) }()
	r := said.wait(t, "the first report", func(r account.Report) bool { return r.State != nil })
	cancel()
	<-done
	if r.State.Folder != chats || r.ChatsUsage == nil {
		t.Errorf("the first report says folder %q, usage of the chats %v", r.State.Folder, r.ChatsUsage)
	}

	// Leaving it to the computer is kept too.
	next.Settle(nil)
	if got := (&account.Keeper{Own: own, Kept: kept}).Folder(); got != "" {
		t.Errorf("left to the computer, the next start has %q", got)
	}
	// What a computer of before had, with no such file, is as it was.
	if got := (&account.Keeper{Own: own, Kept: filepath.Join(home, "none.json")}).Folder(); got != "" {
		t.Errorf("with nothing kept, the folder is %q", got)
	}
}
