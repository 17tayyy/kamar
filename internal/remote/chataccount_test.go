package remote

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/agent/chattest"
	"github.com/17tayyy/kamar/internal/chat"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/store"
)

// accounts stands before the claude of chattest, whose path follows it: it keeps the folder of configuration each run
// got, says whose account each is, signs in with the code good and answers /usage with what the folder's used says.
const accounts = `#!/bin/sh
here="$(dirname "$0")"
dir="${CLAUDE_CONFIG_DIR:-$HOME/.claude}"
case "$1 $2" in
"auth status")
	[ -f "$dir/who" ] || { echo '{"loggedIn": false}'; exit 1; }
	echo "{\"loggedIn\": true, \"email\": \"$(cat "$dir/who")\"}"
	exit 0 ;;
"auth login")
	printf 'visit:\nhttps://claude.example.com/authorize\nPaste code here if prompted > '
	read -r code
	[ "$code" = good ] || { echo "not accepted" >&2; exit 1; }
	echo chats@example.com > "$dir/who"; echo 7 > "$dir/used"
	exit 0 ;;
esac
case " $* " in
*" --permission-prompts host "*) echo "${CLAUDE_CONFIG_DIR-none}" >> "$here/chats-ran-in"; exec "$here/chat-claude" "$@" ;;
esac
read -r prompt
[ "$prompt" = /usage ] || echo "${CLAUDE_CONFIG_DIR-none}" >> "$here/agents-ran-in"
printf '{"type":"result","subtype":"success","result":"Current session: %s%% used\\nCurrent week (all models): 9%% used"}\n' "$(cat "$dir/used")"
`

func TestTheConversationsOfAComputerRunWithTheAccountConnectedInSettings(t *testing.T) {
	s, st, url, token := server(t)
	s.Config = config.Fixed(config.Config{})
	s.Tools = &mcp.Server{Store: st, Config: s.Config, Pause: func() plan.Limits { return plan.Limits{FiveHour: 0.9, SevenDay: 0.9} }}
	d, err := st.DeviceByToken(token)
	if err != nil {
		t.Fatal(err)
	}
	st.SetMachine(d.ID, "desk", 8)
	home := t.TempDir()
	tasks := filepath.Join(home, ".claude-tasks")
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", tasks)
	for path, text := range map[string]string{filepath.Join(tasks, "who"): "tasks@example.com", filepath.Join(tasks, "used"): "80"} {
		os.MkdirAll(filepath.Dir(path), 0o700)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	real, dir := chattest.Claude(t)
	if err := os.Symlink(real, filepath.Join(dir, "chat-claude")); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "claude-accounts")
	if err := os.WriteFile(bin, []byte(accounts), 0o755); err != nil {
		t.Fatal(err)
	}

	client := Client{Server: url, Token: token}
	tell := func(ctx context.Context, r account.Report) error {
		_, err := client.TellAccount(ctx, r)
		return err
	}
	k := &account.Keeper{Bin: bin, Data: t.TempDir(), Tell: tell, Look: 10 * time.Millisecond, Say: func(l string) { t.Log(l) }}
	c := &Chats{Client: client, Host: &chat.Host{Binary: bin, Data: t.TempDir(), Account: k.Dir}, Account: k, Wait: time.Second, Every: 10 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	ran, kept := make(chan struct{}), make(chan struct{})
	go func() { defer close(ran); c.Run(ctx) }()
	go func() { defer close(kept); k.Run(ctx) }()
	defer func() { cancel(); <-ran; <-kept }()

	type view struct {
		Named  *string
		Folder string
		Email  string
		Takes  bool
		Login  *account.Login
	}
	desk := func() view {
		_, body := call(t, url, token, "GET", "/api/machines", "")
		var ms []struct{ Chats view }
		if err := json.Unmarshal([]byte(body), &ms); err != nil || len(ms) != 1 {
			t.Fatalf("machines: %v %s", err, body)
		}
		return ms[0].Chats
	}
	talk := func() string {
		t.Helper()
		code, body := call(t, url, token, "POST", "/api/chats", `{"text":"hi"}`)
		var got store.ClaudeChat
		if code != http.StatusCreated || json.Unmarshal([]byte(body), &got) != nil {
			t.Fatalf("create = %d %s", code, body)
		}
		chattest.Eventually(t, "the answer", func() bool {
			now, _ := st.GetChat(got.ID)
			return now.State == store.ChatIdle && now.Session != ""
		})
		lines := strings.Fields(chattest.Read(t, dir, "chats-ran-in"))
		return lines[len(lines)-1]
	}

	// With nothing set, everything goes on with the one account.
	chattest.Eventually(t, "the computer to take accounts", func() bool { return desk().Takes })
	if got := talk(); got != tasks {
		t.Errorf("with no account of their own the conversation ran in %s", got)
	}
	if v := desk(); v.Folder != "" || v.Named != nil {
		t.Errorf("with no account of their own the computer shows %+v", v)
	}

	// The button of Settings signs in, and from then on the conversations run with that account.
	login := func(body string) {
		t.Helper()
		if code, got := call(t, url, token, "POST", "/api/machines/chats/login", body); code != http.StatusOK {
			t.Fatalf("login %s = %d %s", body, code, got)
		}
	}
	login(`{"name":"desk","do":"start"}`)
	chattest.Eventually(t, "Claude's page", func() bool { l := desk().Login; return l != nil && l.URL == "https://claude.example.com/authorize" })
	login(`{"name":"desk","do":"code","code":"good"}`)
	chattest.Eventually(t, "the account", func() bool { return desk().Email == "chats@example.com" })
	if v := desk(); v.Login != nil || v.Named == nil || *v.Named != "~/.claude-chats" {
		t.Errorf("connected, the computer shows %+v", v)
	}
	if got, want := talk(), filepath.Join(home, ".claude-chats"); got != want {
		t.Errorf("the conversation ran in %s, not %s", got, want)
	} else {
		t.Logf("CLAUDE_CONFIG_DIR of the conversation: %s", got)
	}
	if _, err := (agent.Runner{Binary: bin}).Run(ctx, agent.Spec{Dir: home, Prompt: "work"}); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(chattest.Read(t, dir, "agents-ran-in")); got != tasks {
		t.Errorf("the agent of a task ran in %s, not %s", got, tasks)
	} else {
		t.Logf("CLAUDE_CONFIG_DIR of the agent of a task: %s", got)
	}

	// Each account shows its usage by its name, and only that of the tasks has where it pauses.
	status := func() (v struct {
		Plan      map[string]any   `json:"plan"`
		ChatPlans []map[string]any `json:"chat_plans"`
	}) {
		_, body := call(t, url, token, "GET", "/api/status", "")
		if err := json.Unmarshal([]byte(body), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	chattest.Eventually(t, "the usage of both", func() bool { v := status(); return v.Plan != nil && len(v.ChatPlans) == 1 })
	v := status()
	if v.Plan["account"] != "tasks@example.com" || v.Plan["five_hour_used_percent"] != 80.0 || v.Plan["week_pause_percent"] != 90.0 {
		t.Errorf("the plan of the tasks: %v", v.Plan)
	}
	if p := v.ChatPlans[0]; p["account"] != "chats@example.com" || p["five_hour_used_percent"] != 7.0 || p["week_pause_percent"] != nil {
		t.Errorf("the plan of the chats: %v", p)
	}

	// A folder Settings name that is not there stops the conversation rather than sending it to the other account.
	if code, body := call(t, url, token, "POST", "/api/machines/chats", `{"name":"desk","folder":"~/missing"}`); code != http.StatusOK {
		t.Fatalf("naming a folder = %d %s", code, body)
	}
	chattest.Eventually(t, "the problem", func() bool { _, err := k.Dir(); return err != nil })
	before := len(strings.Fields(chattest.Read(t, dir, "chats-ran-in")))
	code, body := call(t, url, token, "POST", "/api/chats", `{"text":"hi"}`)
	if code != http.StatusCreated {
		t.Fatalf("create = %d %s", code, body)
	}
	var failed store.ClaudeChat
	json.Unmarshal([]byte(body), &failed)
	chattest.Eventually(t, "the conversation to fail", func() bool { now, _ := st.GetChat(failed.ID); return !now.Running })
	if after := len(strings.Fields(chattest.Read(t, dir, "chats-ran-in"))); after != before {
		t.Error("a conversation ran with the account of the tasks though its own is missing")
	}

	// Left to its worker.yaml, which names none, it is back with the account of the tasks.
	if code, body := call(t, url, token, "POST", "/api/machines/chats", `{"name":"desk","folder":null}`); code != http.StatusOK {
		t.Fatalf("leaving it to worker.yaml = %d %s", code, body)
	}
	chattest.Eventually(t, "the account of the tasks", func() bool { return desk().Folder == "" && len(status().ChatPlans) == 0 })
	if got := talk(); got != tasks {
		t.Errorf("back with one account the conversation ran in %s", got)
	}
}

func TestThePlanOfTheChatsNeverHoldsTheTasks(t *testing.T) {
	s, st, _, token := server(t)
	s.Config = config.Fixed(config.Config{})
	limits := plan.Limits{FiveHour: 0.9, SevenDay: 0.9}
	d, _ := st.DeviceByToken(token)
	st.SetMachine(d.ID, "desk", 2)
	full := agent.Usage{Status: "allowed", FiveHour: agent.Window{Utilization: 1, ResetsAt: time.Now().Add(time.Hour)}}
	free := agent.Usage{Status: "allowed", FiveHour: agent.Window{Utilization: 0.1, ResetsAt: time.Now().Add(time.Hour)}}
	if err := s.KeepAccount("desk", account.Report{State: &account.State{Folder: "~/.claude-chats"}, ChatsUsage: &full, TasksUsage: &free}); err != nil {
		t.Fatal(err)
	}
	u, _, err := st.Usage()
	if err != nil {
		t.Fatal(err)
	}
	if until, why := limits.Wait(u, time.Now()); !until.IsZero() {
		t.Errorf("the chats' plan holds the queue: %s", why)
	}
	as, err := st.ChatAccounts()
	if err != nil || len(as) != 1 || as[0].Usage.FiveHour.Utilization != 1 {
		t.Errorf("the plan of the chats: %+v, %v", as, err)
	}
}

func TestAPlanOfTheChatsNobodyCouldReadShowsItsAccountWithNoData(t *testing.T) {
	s, st, url, token := server(t)
	s.Config = config.Fixed(config.Config{})
	s.Tools = &mcp.Server{Store: st, Config: s.Config}
	d, _ := st.DeviceByToken(token)
	st.SetMachine(d.ID, "desk", 2)
	tell := func(chats account.Identity) string {
		t.Helper()
		if err := s.KeepAccount("desk", account.Report{State: &account.State{Folder: "~/.claude-chats", Chats: chats}}); err != nil {
			t.Fatal(err)
		}
		_, body := call(t, url, token, "GET", "/api/status", "")
		var v struct {
			ChatPlans json.RawMessage `json:"chat_plans"`
		}
		if err := json.Unmarshal([]byte(body), &v); err != nil {
			t.Fatal(err)
		}
		return string(v.ChatPlans)
	}
	if got := tell(account.Identity{SignedIn: true, Email: "chats@example.com"}); !strings.Contains(got, "chats@example.com") || !strings.Contains(got, `"no_data":true`) {
		t.Errorf("signed in with no usage read, chat_plans = %s", got)
	}
	if got := tell(account.Identity{}); got != "" {
		t.Errorf("with nobody signed in, chat_plans = %s", got)
	}
	s.Tools.Config = config.Fixed(config.Config{ClaudeAccounts: []account.Paid{{Folder: "~/.claude-chats", Kind: account.Bedrock, Region: "us-east-1"}}})
	if got := tell(account.Identity{SignedIn: true}); got != "" {
		t.Errorf("with an account paid by use, which has no plan, chat_plans = %s", got)
	}
}

func TestOnlyTheAccountThatRunsTheTasksSetsTheirPlan(t *testing.T) {
	s, st, url, token := server(t)
	s.Config = config.Fixed(config.Config{})
	s.Tools = &mcp.Server{Store: st, Config: s.Config}
	d, _ := st.DeviceByToken(token)
	st.SetMachine(d.ID, "desk", 2)
	at := func(used float64) *agent.Usage {
		return &agent.Usage{Status: "allowed", FiveHour: agent.Window{Utilization: used, ResetsAt: time.Now().Add(time.Hour)}}
	}
	tell := func(tasks string, used float64) {
		t.Helper()
		r := account.Report{State: &account.State{Folder: "~/.claude-chats", Chats: account.Identity{SignedIn: true, Email: "chats@example.com"},
			Tasks: account.Identity{SignedIn: true, Email: tasks}}, ChatsUsage: at(0.05), TasksUsage: at(used)}
		if err := s.KeepAccount("desk", r); err != nil {
			t.Fatal(err)
		}
	}
	plan := func() (who string, used float64) {
		t.Helper()
		_, body := call(t, url, token, "GET", "/api/status", "")
		var v struct {
			Plan struct {
				Account  string  `json:"account"`
				FiveHour float64 `json:"five_hour_used_percent"`
			} `json:"plan"`
		}
		if err := json.Unmarshal([]byte(body), &v); err != nil {
			t.Fatal(err)
		}
		return v.Plan.Account, v.Plan.FiveHour
	}

	// Before any task, the computer's reading is the plan of the tasks, by its name.
	tell("desk@example.com", 0.3)
	if who, used := plan(); who != "desk@example.com" || used != 30 {
		t.Errorf("before any task the plan is %q at %v", who, used)
	}
	// Once kamar's server runs them, with an account kamar does not know by name, the computer's says nothing of it,
	// also while the reading kamar has is still the computer's, as when the server's tasks told none.
	task, _ := st.Add(store.Task{Source: t.TempDir(), Text: "On the server"})
	if got, ok, err := st.Claim(); err != nil || !ok || got.ID != task.ID {
		t.Fatalf("claim = %v %v", ok, err)
	}
	tell("desk@example.com", 0.95)
	if who, used := plan(); who != "desk@example.com" || used != 30 {
		t.Errorf("a computer that runs no task set the plan to %q at %v", who, used)
	}
	if err := st.SetUsageAt(*at(0.6), time.Now()); err != nil {
		t.Fatal(err)
	}
	tell("desk@example.com", 0.95)
	if who, used := plan(); who != "" || used != 60 {
		t.Errorf("a computer that runs no task set the plan to %q at %v", who, used)
	}
	if u, _, _ := st.Usage(); u.FiveHour.Utilization != 0.6 {
		t.Errorf("the plan that holds the queue is at %v", u.FiveHour.Utilization)
	}
	// The same account on kamar's server, as it says once its conversations have one of their own, is the computer's.
	if err := s.KeepAccount("", account.Report{State: &account.State{Folder: "~/.claude-chats", Tasks: account.Identity{SignedIn: true, Email: "desk@example.com"}}}); err != nil {
		t.Fatal(err)
	}
	tell("desk@example.com", 0.5)
	if who, used := plan(); who != "desk@example.com" || used != 50 {
		t.Errorf("the same account on another computer is %q at %v", who, used)
	}
	// A task of the computer's makes its account the one the tasks spend.
	if err := s.KeepAccount("desk", account.Report{State: &account.State{Folder: "~/.claude-chats", Tasks: account.Identity{SignedIn: true, Email: "desk@example.com"}}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetUsageOf("desk", *at(0.4), time.Now()); err != nil {
		t.Fatal(err)
	}
	if who, used := plan(); who != "desk@example.com" || used != 40 {
		t.Errorf("a task's reading on the computer is %q at %v", who, used)
	}
}
