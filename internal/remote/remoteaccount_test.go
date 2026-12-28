package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/store"
)

// accounts stands for Claude Code: it keeps the folder of configuration each run got, those of Remote Control and those of
// the agents apart, says whose account each is, signs in with the code good and answers /usage with what the folder's
// used says.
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
"remote-control ")
	echo "${CLAUDE_CONFIG_DIR-none}" >> "$here/remote-ran-in"
	exit 0 ;;
esac
read -r prompt
[ "$prompt" = /usage ] || echo "${CLAUDE_CONFIG_DIR-none}" >> "$here/agents-ran-in"
printf '{"type":"result","subtype":"success","result":"Current session: %s%% used\\nCurrent week (all models): 9%% used"}\n' "$(cat "$dir/used")"
`

// atOnce is the most an order of Settings may take to reach a computer: far less than its polls wait for one.
const atOnce = 5 * time.Second

// accountsDesk is a computer called desk, connected to a server.
type accountsDesk struct {
	t          *testing.T
	k          *account.Keeper
	url, token string
	// home is its home, tasks the folder of the account its tasks started with, and bin its Claude Code.
	home, tasks, bin string
}

// deskWithAccounts connects a computer that listens to its server, whose home has a Claude account in each folder of
// signedIn, besides that of its tasks, tasks@example.com.
func deskWithAccounts(t *testing.T, signedIn map[string]string) *accountsDesk {
	t.Helper()
	s, st, url, token := server(t)
	s.Config = config.Fixed(config.Config{})
	s.Tools = &mcp.Server{Store: st, Config: s.Config, Pause: func() plan.Limits { return plan.Limits{FiveHour: 0.9, SevenDay: 0.9} }}
	d, err := st.DeviceByToken(token)
	if err != nil {
		t.Fatal(err)
	}
	st.SetMachine(d.ID, "desk", 8)
	desk := &accountsDesk{t: t, url: url, token: token, home: t.TempDir()}
	desk.tasks, desk.bin = filepath.Join(desk.home, ".claude-tasks"), filepath.Join(t.TempDir(), "claude")
	t.Setenv("HOME", desk.home)
	t.Setenv("CLAUDE_CONFIG_DIR", desk.tasks)
	write := func(path, text string, mode os.FileMode) {
		os.MkdirAll(filepath.Dir(path), 0o700)
		if err := os.WriteFile(path, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(desk.bin, accounts, 0o755)
	write(filepath.Join(desk.tasks, "who"), "tasks@example.com", 0o600)
	write(filepath.Join(desk.tasks, "used"), "80", 0o600)
	write(filepath.Join(desk.tasks, ".claude.json"), "{}", 0o600)
	for folder, who := range signedIn {
		write(filepath.Join(desk.home, folder, "who"), who, 0o600)
		write(filepath.Join(desk.home, folder, "used"), "20", 0o600)
		write(filepath.Join(desk.home, folder, ".claude.json"), "{}", 0o600)
	}

	client := Client{Server: url, Token: token}
	tell := func(ctx context.Context, r account.Report) error {
		_, err := client.TellAccount(ctx, r)
		return err
	}
	desk.k = &account.Keeper{Bin: desk.bin, Data: t.TempDir(), Tell: tell, Look: 10 * time.Millisecond, Say: func(l string) { t.Log(l) }}
	// It waits for as long as a kamar worker does, so that what comes sooner is what the server woke it for.
	l := &Listener{Client: client, Account: desk.k, Say: func(l string) { t.Log(l) }}
	ctx, cancel := context.WithCancel(context.Background())
	ran, kept := make(chan struct{}), make(chan struct{})
	go func() { defer close(ran); l.Run(ctx) }()
	go func() { defer close(kept); desk.k.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-ran; <-kept })
	return desk
}

// view is what Settings show of the computer: the account of its Remote Control, and those of its tasks.
func (d *accountsDesk) view() (v struct {
	Chats struct {
		Named  *string
		Folder string
		Email  string
		Takes  bool
		Login  *account.Login
	}
	Accounts struct {
		InUse string `json:"in_use"`
		Takes bool
		Login *account.Login
		Known []account.Known
	}
}) {
	d.t.Helper()
	_, body := call(d.t, d.url, d.token, "GET", "/api/machines", "")
	var ms []json.RawMessage
	if err := json.Unmarshal([]byte(body), &ms); err != nil || len(ms) != 1 {
		d.t.Fatalf("machines: %v %s", err, body)
	}
	if err := json.Unmarshal(ms[0], &v); err != nil {
		d.t.Fatal(err)
	}
	return v
}

// post does what a button of Settings does.
func (d *accountsDesk) post(path, body string) {
	d.t.Helper()
	if code, got := call(d.t, d.url, d.token, "POST", path, body); code != http.StatusOK {
		d.t.Fatalf("%s %s = %d %s", path, body, code, got)
	}
}

// soon waits for what the server was just told to reach the computer, at once.
func (d *accountsDesk) soon(what string, ok func() bool) {
	d.t.Helper()
	from := time.Now()
	waitFor(d.t, what, ok)
	if took := time.Since(from); took > atOnce {
		d.t.Errorf("%s took %s to reach the computer", what, took)
	}
}

func (d *accountsDesk) ranIn(file string) []string {
	data, _ := os.ReadFile(filepath.Join(filepath.Dir(d.bin), file))
	return strings.Fields(string(data))
}

// remoteControl runs Remote Control as kamar worker does, with the folder the account says, and gives the one it ran in.
func (d *accountsDesk) remoteControl() string {
	d.t.Helper()
	dir, err := d.k.Dir()
	if err != nil {
		d.t.Fatal(err)
	}
	cmd := exec.Command(d.bin, "remote-control")
	if cmd.Env = os.Environ(); dir != "" {
		cmd.Env = append(cmd.Env, "CLAUDE_CONFIG_DIR="+dir)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		d.t.Fatalf("%v: %s", err, out)
	}
	ran := d.ranIn("remote-ran-in")
	return ran[len(ran)-1]
}

// agent runs the agent of a task, and gives the folder it ran in.
func (d *accountsDesk) agent() string {
	d.t.Helper()
	if _, err := (agent.Runner{Binary: d.bin}).Run(d.t.Context(), agent.Spec{Dir: d.home, Prompt: "work"}); err != nil {
		d.t.Fatal(err)
	}
	ran := d.ranIn("agents-ran-in")
	return ran[len(ran)-1]
}

func TestRemoteControlRunsWithTheAccountConnectedInSettings(t *testing.T) {
	d := deskWithAccounts(t, nil)

	// With nothing set, everything goes on with the one account.
	waitFor(t, "the computer to take accounts", func() bool { return d.view().Chats.Takes })
	if got := d.remoteControl(); got != d.tasks {
		t.Errorf("with no account of its own Remote Control ran in %s", got)
	}
	if v := d.view().Chats; v.Folder != "" || v.Named != nil {
		t.Errorf("with no account of its own the computer shows %+v", v)
	}

	// The button of Settings signs in, and from then on Remote Control runs with that account.
	d.post("/api/machines/chats/login", `{"name":"desk","do":"start"}`)
	d.soon("Claude's page", func() bool {
		l := d.view().Chats.Login
		return l != nil && l.URL == "https://claude.example.com/authorize"
	})
	d.post("/api/machines/chats/login", `{"name":"desk","do":"code","code":"good"}`)
	d.soon("the account", func() bool { return d.view().Chats.Email == "chats@example.com" })
	if v := d.view().Chats; v.Login != nil || v.Named == nil || *v.Named != "~/.claude-chats" {
		t.Errorf("connected, the computer shows %+v", v)
	}
	if got, want := d.remoteControl(), filepath.Join(d.home, ".claude-chats"); got != want {
		t.Errorf("Remote Control ran in %s, not %s", got, want)
	} else {
		t.Logf("CLAUDE_CONFIG_DIR of Remote Control: %s", got)
	}
	if got := d.agent(); got != d.tasks {
		t.Errorf("the agent of a task ran in %s, not %s", got, d.tasks)
	} else {
		t.Logf("CLAUDE_CONFIG_DIR of the agent of a task: %s", got)
	}

	// Each account shows its usage by its name, and only that of the tasks has where it pauses.
	status := func() (v struct {
		Plan      map[string]any   `json:"plan"`
		ChatPlans []map[string]any `json:"chat_plans"`
	}) {
		_, body := call(t, d.url, d.token, "GET", "/api/status", "")
		if err := json.Unmarshal([]byte(body), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	waitFor(t, "the usage of both", func() bool { v := status(); return v.Plan != nil && len(v.ChatPlans) == 1 })
	v := status()
	if v.Plan["account"] != "tasks@example.com" || v.Plan["five_hour_used_percent"] != 80.0 || v.Plan["week_pause_percent"] != 90.0 {
		t.Errorf("the plan of the tasks: %v", v.Plan)
	}
	if p := v.ChatPlans[0]; p["account"] != "chats@example.com" || p["five_hour_used_percent"] != 7.0 || p["week_pause_percent"] != nil {
		t.Errorf("the plan of Remote Control: %v", p)
	}

	// A folder Settings name that is not there stops Remote Control rather than sending it to the other account.
	d.post("/api/machines/chats", `{"name":"desk","folder":"~/missing"}`)
	d.soon("the problem", func() bool { _, err := d.k.Dir(); return err != nil })
	if dir, err := d.k.Dir(); dir != "" || !strings.Contains(err.Error(), "missing is not a folder") {
		t.Errorf("with its own account missing, Remote Control has %q, %v", dir, err)
	}

	// Left to its worker.yaml, which names none, it is back with the account of the tasks.
	d.post("/api/machines/chats", `{"name":"desk","folder":null}`)
	d.soon("the account of the tasks", func() bool { return d.view().Chats.Folder == "" && len(status().ChatPlans) == 0 })
	if got := d.remoteControl(); got != d.tasks {
		t.Errorf("back with one account Remote Control ran in %s", got)
	}
}

func TestTheTasksOfAComputerMoveToTheAccountPickedInSettings(t *testing.T) {
	d := deskWithAccounts(t, map[string]string{".claude-more": "more@example.com"})
	knows := func(folder string) bool {
		return slices.ContainsFunc(d.view().Accounts.Known, func(k account.Known) bool { return k.Folder == folder && k.SignedIn })
	}
	waitFor(t, "the computer to tell of its accounts", func() bool { return d.view().Accounts.Takes && knows("~/.claude-more") })
	if got := d.agent(); got != d.tasks {
		t.Errorf("before any account is picked the agent of a task ran in %s", got)
	}

	d.post("/api/machines/accounts", `{"name":"desk","tasks":"~/.claude-more"}`)
	d.soon("the account picked for the tasks", func() bool { return d.view().Accounts.InUse == "~/.claude-more" })
	if got, want := d.agent(), filepath.Join(d.home, ".claude-more"); got != want {
		t.Errorf("the agent of a task ran in %s, not %s", got, want)
	}

	// Signing in to one more changes nothing of what runs, until the user picks it.
	d.post("/api/machines/accounts/login", `{"name":"desk","do":"start","folder":"~/.claude-new"}`)
	d.soon("Claude's page", func() bool { l := d.view().Accounts.Login; return l != nil && l.URL != "" })
	d.post("/api/machines/accounts/login", `{"name":"desk","do":"code","code":"good"}`)
	d.soon("the account just signed in to", func() bool { return knows("~/.claude-new") })
	if got, want := d.agent(), filepath.Join(d.home, ".claude-more"); got != want {
		t.Errorf("signed in to one more, the agent of a task ran in %s, not %s", got, want)
	}

	d.post("/api/machines/accounts", `{"name":"desk","tasks":""}`)
	d.soon("the account the tasks started with", func() bool { return d.view().Accounts.InUse == "~/.claude-tasks" })
	if got := d.agent(); got != d.tasks {
		t.Errorf("left to the computer the agent of a task ran in %s", got)
	}
}

func TestAComputerThatCannotHearItsAccountsStaysWithThem(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude-tasks"))
	os.MkdirAll(filepath.Join(home, ".claude-more"), 0o700)
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if asked.Add(1) > 1 {
			http.Error(w, `{"error":"the database is locked"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"commands":null,"account_folder":"~/.claude-more","account_orders":null,"tasks_folder":"~/.claude-more"}`))
	}))
	defer srv.Close()
	k := &account.Keeper{Tell: func(context.Context, account.Report) error { return nil }}
	l := &Listener{Client: Client{Server: srv.URL, Token: "x"}, Account: k}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); l.Run(ctx) }()
	waitFor(t, "the server to fail", func() bool { return asked.Load() > 2 })
	cancel()
	<-done
	if got := os.Getenv("CLAUDE_CONFIG_DIR"); got != filepath.Join(home, ".claude-more") || k.Folder() != "~/.claude-more" {
		t.Errorf("the tasks run in %s and Remote Control in %s", got, k.Folder())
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

func call(t *testing.T, url, token, method, path, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, url+path, bytes.NewReader([]byte(body)))
	req.Header.Set("Authorization", "Bearer "+token)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(data)
}
