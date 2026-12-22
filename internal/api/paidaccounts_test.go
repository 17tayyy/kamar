package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/proc"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/vault"
)

// withPaid gives kamar a vault and an account with an API key in ~/.claude-api, in a home folder of the test's own.
func (k *kit) withPaid() {
	k.t.Helper()
	k.t.Setenv("HOME", k.t.TempDir())
	k.t.Cleanup(func() { account.UsePaid(nil) })
	k.s.Vault = &vault.Vault{DB: k.s.Store.DB(), KeyFile: filepath.Join(k.t.TempDir(), "vault.key")}
	if code, body := k.do("POST", "/api/machines/accounts/paid",
		`{"folder":"~/.claude-api","kind":"api_key","secrets":{"ANTHROPIC_API_KEY":"sk-test-1"}}`); code != http.StatusOK {
		k.t.Fatalf("adding the API key: %d %s", code, body)
	}
}

// subscribed is signedIn with the plan Claude Code names.
func subscribed(folder, email string, u *agent.Usage) account.Known {
	k := signedIn(folder, email, u)
	k.Plan = "max"
	return k
}

// pollPaid polls as a kamar worker that runs with accounts paid by use, and gives the folder of its tasks and what it
// is given of those accounts.
func (w *worker) pollPaid(sum string) (string, []account.Paid, string) {
	w.k.t.Helper()
	code, body := w.do("POST", "/api/worker/chats/poll", `{"running":[],"takes":["account","tasks","paid"],"paid_sum":"`+sum+`"}`)
	var out struct {
		Tasks *string        `json:"tasks_folder"`
		Paid  []account.Paid `json:"paid_accounts"`
		Sum   string         `json:"paid_sum"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(body), &out) != nil {
		w.k.t.Fatalf("poll = %d %s", code, body)
	}
	if out.Tasks == nil {
		return "", out.Paid, out.Sum
	}
	return *out.Tasks, out.Paid, out.Sum
}

// TestTheTasksGoToASubscriptionBeforeAnAPIKey has a computer with a subscription and an API key choose on its own: the
// subscription takes the tasks while it is there, even at its limit, and the key only once there is none.
func TestTheTasksGoToASubscriptionBeforeAnAPIKey(t *testing.T) {
	k := setup(t)
	k.pair()
	k.withPaid()
	k.s.Tools.Pause = func() plan.Limits { return plan.Limits{FiveHour: 0.9, SevenDay: 0.9} }
	desk := k.worker("workstation", 1)
	desk.pollPaid("")
	key := account.Known{Folder: "~/.claude-api", Identity: account.Identity{SignedIn: true}, Kind: account.APIKey}
	desk.tell("~/.claude", subscribed("~/.claude", "me@example.com", used(0.43, 20*time.Hour)), key)
	if code, body := k.do("POST", "/api/machines/accounts", `{"name":"workstation","tasks":"auto"}`); code != http.StatusOK {
		t.Fatalf("choosing auto: %d %s", code, body)
	}
	if tasks, paid, _ := desk.pollPaid(""); tasks != "~/.claude" || len(paid) != 0 {
		t.Errorf("with room in the subscription the tasks went to %q, and the computer got %d keys", tasks, len(paid))
	}
	a, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "a", Machine: "workstation"})
	desk.tell("~/.claude", subscribed("~/.claude", "me@example.com", used(0.95, 20*time.Hour)), key)
	if tasks, _, _ := desk.pollPaid(""); tasks != "~/.claude" {
		t.Errorf("with the subscription at its limit the tasks went to %q, which spends money nobody chose to", tasks)
	}
	if body := desk.claim("workstation", 1, nil); strings.Contains(body, a.ID) {
		t.Errorf("a task started with the subscription at its limit: %s", body)
	}
	// A subscription that could not be read is one still.
	desk.tell("~/.claude", account.Known{Folder: "~/.claude", Problem: "claude did not answer"}, key)
	if tasks, _, _ := desk.pollPaid(""); tasks == "~/.claude-api" {
		t.Error("the tasks went to the API key as the subscription could not be read")
	}

	desk.tell("~/.claude", account.Known{Folder: "~/.claude"}, key)
	tasks, paid, sum := desk.pollPaid("")
	if tasks != "~/.claude-api" || len(paid) != 1 || paid[0].Secrets["ANTHROPIC_API_KEY"] != "sk-test-1" || sum == "" {
		t.Errorf("with no subscription the tasks went to %q, with %d keys", tasks, len(paid))
	}
	// The plan the subscription had left holds nothing now.
	if body := desk.claim("workstation", 1, nil); !strings.Contains(body, a.ID) || !strings.Contains(body, "sk-test-1") {
		t.Errorf("the task does not start with the API key: %s", body)
	}
}

func TestAnAPIKeyTheUserChoosesReachesOnlyItsComputerAndIsNeverShown(t *testing.T) {
	k := setup(t)
	k.pair()
	k.withPaid()
	desk, lap := k.worker("workstation", 1), k.worker("laptop", 1)
	desk.pollPaid("")
	desk.tell("~/.claude", subscribed("~/.claude", "me@example.com", used(0.10, 20*time.Hour)))
	if code, body := k.do("POST", "/api/machines/accounts", `{"name":"laptop","tasks":"~/.claude-api"}`); code != http.StatusBadRequest || !strings.Contains(body, "update kamar") {
		t.Errorf("a computer whose kamar takes no key: %d %s", code, body)
	}
	lap.pollPaid("")
	code, body := k.do("POST", "/api/machines/accounts", `{"name":"workstation","tasks":"~/.claude-api"}`)
	if code != http.StatusOK || !strings.Contains(body, `"next":"~/.claude-api"`) || !strings.Contains(body, `"kind":"api_key"`) {
		t.Fatalf("choosing the key: %d %s", code, body)
	}
	_, machines := k.do("GET", "/api/machines", "")
	_, settings := k.do("GET", "/api/settings", "")
	if strings.Contains(body+machines+settings, "sk-test-1") {
		t.Error("the app was given the key")
	}
	if raw, err := os.ReadFile(k.s.Config.Path()); err != nil || strings.Contains(string(raw), "sk-test-1") || !strings.Contains(string(raw), "claude_accounts") {
		t.Errorf("kamar.yaml: %v\n%s", err, raw)
	}
	if tasks, paid, _ := desk.pollPaid(""); tasks != "~/.claude-api" || len(paid) != 1 {
		t.Errorf("the workstation got %q and %d keys", tasks, len(paid))
	}
	if _, paid, _ := lap.pollPaid(""); len(paid) != 0 {
		t.Errorf("the laptop, which runs with no key, got %d", len(paid))
	}

	// What it spent there is told also once the computer runs with another account.
	data, _ := json.Marshal(account.Report{Accounts: &account.Accounts{Tasks: "~/.claude",
		Known: []account.Known{subscribed("~/.claude", "me@example.com", used(0.10, 20*time.Hour))},
		Spent: map[string]account.Spent{"~/.claude-api": {MonthUSD: 1.25, TotalUSD: 3.5}}}})
	desk.do("POST", "/api/worker/account", string(data))
	if _, machines := k.do("GET", "/api/machines", ""); !strings.Contains(machines, `"month_usd":1.25,"total_usd":3.5`) {
		t.Errorf("what the key spent is not told: %s", machines)
	}

	// In use it is not forgotten; a new key takes the place of the one before.
	if code, _ := k.do("POST", "/api/machines/accounts/paid", `{"folder":"~/.claude-api","delete":true}`); code != http.StatusBadRequest {
		t.Errorf("forgetting the key the tasks run with: %d", code)
	}
	k.do("POST", "/api/machines/accounts/paid", `{"folder":"~/.claude-api","kind":"api_key","secrets":{"ANTHROPIC_API_KEY":"sk-test-2"}}`)
	if _, paid, _ := desk.pollPaid(""); len(paid) != 1 || paid[0].Secrets["ANTHROPIC_API_KEY"] != "sk-test-2" {
		t.Error("the workstation did not get the new key")
	}
	k.do("POST", "/api/machines/accounts", `{"name":"workstation","tasks":"~/.claude"}`)
	if code, body := k.do("POST", "/api/machines/accounts/paid", `{"folder":"~/.claude-api","delete":true}`); code != http.StatusOK {
		t.Errorf("forgetting the key: %d %s", code, body)
	}
	if env, _ := k.s.Vault.Env(paidScope("~/.claude-api")); len(env) != 0 || len(k.s.Config.Get().ClaudeAccounts) != 0 {
		t.Error("the key was kept")
	}
}

// TestKamarMCPChoosesAnAPIKeyForAComputer has another process of kamar's server, which no computer calls, choose the key:
// it knows by what the computer told whether it can run with one.
func TestKamarMCPChoosesAnAPIKeyForAComputer(t *testing.T) {
	k := setup(t)
	k.pair()
	k.withPaid()
	desk := k.worker("workstation", 1)
	desk.tell("~/.claude", subscribed("~/.claude", "me@example.com", used(0.10, 20*time.Hour)))
	apart := &Server{Store: k.s.Store, Config: k.s.Config, Vault: k.s.Vault}
	key := "~/.claude-api"
	if _, err := apart.ChooseAccounts("workstation", &key, nil); err == nil || !strings.Contains(err.Error(), "update kamar") {
		t.Errorf("a computer whose kamar takes no key: %v", err)
	}
	data, _ := json.Marshal(account.Report{Accounts: &account.Accounts{Tasks: "~/.claude", TakesPaid: true}})
	desk.do("POST", "/api/worker/account", string(data))
	if _, err := apart.ChooseAccounts("workstation", &key, nil); err != nil {
		t.Errorf("choosing the key: %v", err)
	}
	if tasks, paid, _ := desk.pollPaid(""); tasks != key || len(paid) != 1 {
		t.Errorf("the workstation got %q and %d keys", tasks, len(paid))
	}
}

func TestAnAccountPaidByUseIsRefusedWhenItCannotWork(t *testing.T) {
	k := setup(t)
	k.pair()
	k.withPaid()
	desk := k.worker("workstation", 1)
	desk.tell("~/.claude-work", subscribed("~/.claude-work", "work@example.com", nil))
	for body, says := range map[string]string{
		`{"folder":"~/.claude-x","kind":"api_key"}`:                                                                      "API key",
		`{"folder":"~/.claude-x","kind":"bedrock","region":"us-east-1"}`:                                                 "AWS",
		`{"folder":"~/.claude-x","kind":"vertex","region":"global"}`:                                                     "project",
		`{"folder":"~/.claude-x","kind":"api_key","secrets":{"PATH":"/tmp"}}`:                                            "no secret",
		`{"folder":"~/.claude-work","kind":"api_key","secrets":{"ANTHROPIC_API_KEY":"k"}}`:                               "subscription of work@example.com",
		`{"folder":"~/.claude-x","kind":"vertex","region":"g","project":"p","secrets":{"GOOGLE_CREDENTIALS_JSON":"no"}}`: "JSON",
	} {
		if code, got := k.do("POST", "/api/machines/accounts/paid", body); code != http.StatusBadRequest || !strings.Contains(got, says) {
			t.Errorf("%s: %d %s", body, code, got)
		}
	}
}

// TestTheTasksWaitWhileClaudeDoesNotReadTheSubscription has a computer say claude -p no longer reads its subscription:
// its tasks wait with one alert, instead of failing one by one, until it reads it again or the user picks another.
func TestTheTasksWaitWhileClaudeDoesNotReadTheSubscription(t *testing.T) {
	k := setup(t)
	k.pair()
	k.withPaid()
	desk := k.worker("workstation", 1)
	desk.pollPaid("")
	sub := subscribed("~/.claude", "me@example.com", used(0.10, 20*time.Hour))
	unread := subscribed("~/.claude", "me@example.com", nil)
	unread.Unread = true
	desk.tell("~/.claude", unread)
	a, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "a", Machine: "workstation"})
	if body := desk.claim("workstation", 1, nil); strings.Contains(body, a.ID) {
		t.Errorf("a task started that cannot run: %s", body)
	}
	desk.tell("~/.claude", unread)
	alerts, err := k.s.Store.Alerts()
	if err != nil || len(alerts) != 1 || alerts[0].Kind != store.AlertPlanUnread || alerts[0].Machine != "workstation" || alerts[0].Why != account.PlanUnread {
		t.Fatalf("alerts = %+v, %v", alerts, err)
	}
	desk.tell("~/.claude", sub)
	if alerts, _ := k.s.Store.Alerts(); len(alerts) != 0 {
		t.Errorf("it still warns once claude reads the subscription: %+v", alerts)
	}
	if body := desk.claim("workstation", 1, nil); !strings.Contains(body, a.ID) {
		t.Errorf("the task still waits: %s", body)
	}
}

func TestARunOutsideKamarServeGoesWithTheAccountPaidByUseOfKamarYAML(t *testing.T) {
	k := setup(t)
	k.pair()
	k.withPaid()
	home, _ := os.UserHomeDir()
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude-work"))
	if err := k.s.RunPaid(); err != nil || account.Tasks() != filepath.Join(home, ".claude-work") {
		t.Errorf("with no claude_config the run goes with %s, %v", account.Tasks(), err)
	}
	k.s.Config.Update(func(c *config.Config) error { c.ClaudeConfig = "~/.claude-api"; return nil })
	if err := k.s.RunPaid(); err != nil || account.Tasks() != filepath.Join(home, ".claude-api") {
		t.Errorf("the run goes with %s, %v", account.Tasks(), err)
	}
	if !slices.Contains(proc.ClaudeEnv(), "ANTHROPIC_API_KEY=sk-test-1") {
		t.Error("the run has no API key")
	}

	// The key of the account the conversations of kamar serve run with here stays.
	if code, body := k.do("POST", "/api/machines/accounts/paid",
		`{"folder":"~/.claude-vertex","kind":"vertex","region":"global","project":"p","secrets":{"GOOGLE_CREDENTIALS_JSON":"{\"type\":\"service_account\"}"}}`); code != http.StatusOK {
		t.Fatalf("adding Vertex: %d %s", code, body)
	}
	key := filepath.Join(home, ".claude-vertex", "kamar-vertex-key.json")
	if _, err := os.Stat(key); err == nil {
		t.Error("kamar's server wrote the key of an account it does not run with")
	}
	k.s.Accounts = &account.Keeper{Data: t.TempDir(), Own: func() string { return "" }, Say: func(string) {}}
	if code, body := k.do("POST", "/api/machines/accounts", `{"chats":"~/.claude-vertex"}`); code != http.StatusOK {
		t.Fatalf("choosing Vertex for the conversations: %d %s", code, body)
	}
	if err := k.s.RunPaid(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(key); err != nil {
		t.Errorf("the run took the key of another account: %v", err)
	}
	if code, body := k.do("POST", "/api/machines/accounts", `{"chats":""}`); code != http.StatusOK {
		t.Fatalf("leaving Vertex: %d %s", code, body)
	}
	if _, err := os.Stat(key); err == nil {
		t.Error("the key stayed in a file once the server left the account")
	}
	if code, body := k.do("POST", "/api/machines/accounts/paid", `{"folder":"~/.claude-vertex","delete":true}`); code != http.StatusOK {
		t.Fatalf("removing Vertex: %d %s", code, body)
	}
	if _, err := os.Stat(key); err == nil {
		t.Error("the key of the account removed stayed on kamar's server")
	}
}

// TestAnAccountSavedAgainLeavesTheKeyItNoLongerSignsInWith saves an account again in its folder: with nothing said of its
// key it keeps it, and with a profile, or with the key given empty, kamar forgets it.
func TestAnAccountSavedAgainLeavesTheKeyItNoLongerSignsInWith(t *testing.T) {
	k := setup(t)
	k.pair()
	k.withPaid()
	save := func(body string, want int) {
		t.Helper()
		if code, got := k.do("POST", "/api/machines/accounts/paid", body); code != want {
			t.Fatalf("saving %s: %d %s", body, code, got)
		}
	}
	kept := func(folder string) int {
		t.Helper()
		env, err := k.s.Vault.Env(paidScope(folder))
		if err != nil {
			t.Fatal(err)
		}
		return len(env)
	}
	save(`{"folder":"~/.claude-bedrock","kind":"bedrock","region":"us-east-1","secrets":{"AWS_BEARER_TOKEN_BEDROCK":"bedrock-key"}}`, http.StatusOK)
	save(`{"folder":"~/.claude-bedrock","kind":"bedrock","region":"eu-west-1"}`, http.StatusOK)
	if kept("~/.claude-bedrock") != 1 {
		t.Error("another region took the key away")
	}
	save(`{"folder":"~/.claude-bedrock","kind":"bedrock","region":"eu-west-1","profile":"claude","secrets":{"AWS_BEARER_TOKEN_BEDROCK":"other-key"}}`, http.StatusBadRequest)
	save(`{"folder":"~/.claude-bedrock","kind":"bedrock","region":"eu-west-1","profile":"claude"}`, http.StatusOK)
	if p := k.s.paidNamed("~/.claude-bedrock"); kept("~/.claude-bedrock") != 0 || p == nil || p.Profile != "claude" || len(p.Secrets) != 0 {
		t.Error("with a profile the account keeps the key it had")
	}

	save(`{"folder":"~/.claude-vertex","kind":"vertex","region":"global","project":"p","secrets":{"GOOGLE_CREDENTIALS_JSON":"{\"type\":\"service_account\"}"}}`, http.StatusOK)
	save(`{"folder":"~/.claude-vertex","kind":"vertex","region":"global","project":"q"}`, http.StatusOK)
	if kept("~/.claude-vertex") != 1 {
		t.Error("another project took the key away")
	}
	save(`{"folder":"~/.claude-vertex","kind":"vertex","region":"global","project":"q","secrets":{"GOOGLE_CREDENTIALS_JSON":""}}`, http.StatusOK)
	if p := k.s.paidNamed("~/.claude-vertex"); kept("~/.claude-vertex") != 0 || p == nil || len(p.Secrets) != 0 {
		t.Error("with its key given empty the account keeps the one it had")
	}
	save(`{"folder":"~/.claude-api","kind":"api_key","secrets":{"ANTHROPIC_API_KEY":""}}`, http.StatusBadRequest)
	if kept("~/.claude-api") != 1 {
		t.Error("an API key given empty was taken away")
	}
}

// TestTheServersAgentsGoWithAnAccountPaidByUse: another process, such as kamar mcp, names an API key for the server's
// tasks, whose subscription is over its limit. No plan holds the server's own agents then, and one that starts has the
// key; with a subscription claude -p does not read, none starts.
func TestTheServersAgentsGoWithAnAccountPaidByUse(t *testing.T) {
	k := setup(t)
	k.pair()
	k.withPaid()
	k.s.Tools.Pause = func() plan.Limits { return plan.Limits{FiveHour: 0.9, SevenDay: 0.9} }
	home := os.Getenv("HOME")
	own := filepath.Join(home, ".claude-own")
	if err := os.Mkdir(own, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", own)
	k.s.Accounts = &account.Keeper{Data: t.TempDir(), Own: func() string { return "" }, Say: func(string) {}}

	k.serverTells("~/.claude-own", subscribed("~/.claude-own", "server@example.com", used(0.95, 48*time.Hour)))
	if why := k.s.OwnHeld(); !strings.Contains(why, "95% of the week") {
		t.Errorf("with the subscription over its limit: held, as %q", why)
	}
	unread := subscribed("~/.claude-own", "server@example.com", nil)
	unread.Unread = true
	k.serverTells("~/.claude-own", unread)
	if why := k.s.OwnHeld(); why != account.PlanUnread {
		t.Errorf("with a subscription claude -p does not read: held, as %q", why)
	}

	key := "~/.claude-api"
	if _, err := (&Server{Store: k.s.Store, Config: k.s.Config, Vault: k.s.Vault}).ChooseAccounts("", &key, nil); err != nil {
		t.Fatal(err)
	}
	// That process knows the key; this one does not yet.
	account.UsePaid(nil)
	if why, with := k.s.OwnHeld(), os.Getenv("CLAUDE_CONFIG_DIR"); why != "" || with != filepath.Join(home, ".claude-api") {
		t.Errorf("with the API key: held, as %q, and an agent that starts runs with %s", why, with)
	}
	if !slices.Contains(proc.ClaudeEnv(), "ANTHROPIC_API_KEY=sk-test-1") {
		t.Error("an agent that starts has no key")
	}
}

// TestTheKeyOfVertexStaysSealedOnTheServerWhenOnlyAComputerUsesIt has the key reach the computer whose tasks run with
// it, and no file of kamar's server.
func TestTheKeyOfVertexStaysSealedOnTheServerWhenOnlyAComputerUsesIt(t *testing.T) {
	k := setup(t)
	k.pair()
	k.withPaid()
	home, _ := os.UserHomeDir()
	desk := k.worker("workstation", 1)
	desk.pollPaid("")
	if code, body := k.do("POST", "/api/machines/accounts/paid",
		`{"folder":"~/.claude-vertex","kind":"vertex","region":"global","project":"p","secrets":{"GOOGLE_CREDENTIALS_JSON":"{\"type\":\"service_account\"}"}}`); code != http.StatusOK {
		t.Fatalf("adding Vertex: %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/machines/accounts", `{"name":"workstation","tasks":"~/.claude-vertex"}`); code != http.StatusOK {
		t.Fatalf("choosing Vertex: %d %s", code, body)
	}
	if err := k.s.SettlePaid(); err != nil {
		t.Fatal(err)
	}
	if _, paid, _ := desk.pollPaid(""); len(paid) != 1 || paid[0].Secrets[account.VertexKey] == "" {
		t.Errorf("the computer got %d accounts", len(paid))
	}
	if left, _ := filepath.Glob(filepath.Join(home, ".claude-*", "*")); len(left) != 0 {
		t.Errorf("kamar's server has %q", left)
	}
}

// TestAComputerThatSaysNobodyIsSignedInGetsNoTaskUntilItReadsItsAccount covers the claim that waits for work while the
// computer finds out, which would take what is queued meanwhile.
func TestAComputerThatSaysNobodyIsSignedInGetsNoTaskUntilItReadsItsAccount(t *testing.T) {
	k := setup(t)
	k.pair()
	desk := k.worker("workstation", 2)
	sub := subscribed("~/.claude", "me@example.com", used(0.10, 20*time.Hour))
	desk.tell("~/.claude", sub)
	a, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "a", Machine: "workstation"})
	if body := desk.claim("workstation", 2, nil); !strings.Contains(body, a.ID) {
		t.Fatalf("the task did not start: %s", body)
	}
	end, _ := json.Marshal(map[string]any{"state": store.NeedsHuman, "report": map[string]any{}, "failure": agent.ErrSignedOut.Error()})
	if code, body := desk.do("POST", "/api/worker/tasks/"+a.ID+"/finish", string(end)); code != http.StatusOK {
		t.Fatalf("finishing: %d %s", code, body)
	}
	b, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "b", Machine: "workstation"})
	if body := desk.claim("workstation", 2, nil); strings.Contains(body, b.ID) {
		t.Errorf("a task started before the computer read its account: %s", body)
	}
	desk.tell("~/.claude", sub)
	if body := desk.claim("workstation", 2, nil); !strings.Contains(body, b.ID) {
		t.Errorf("the task still waits: %s", body)
	}
}

func TestTheAlertOfAComputerGoesWithIt(t *testing.T) {
	k := setup(t)
	k.pair()
	desk := k.worker("workstation", 1)
	unread := subscribed("~/.claude", "me@example.com", nil)
	unread.Unread = true
	desk.tell("~/.claude", unread)
	if alerts, _ := k.s.Store.Alerts(); len(alerts) != 1 {
		t.Fatalf("alerts = %+v", alerts)
	}
	ms, _ := k.s.Store.Machines()
	if err := k.s.Store.RemoveDevice(ms[0].Device); err != nil {
		t.Fatal(err)
	}
	if alerts, err := k.s.Store.Alerts(); err != nil || len(alerts) != 0 {
		t.Errorf("the alert of a computer kamar no longer knows stays: %+v, %v", alerts, err)
	}
}

// TestATaskSaysItsAccount has each task a computer is handed carry the account Settings name for it then, for one chosen
// a moment before, and none when they leave it to the computer.
func TestATaskSaysItsAccount(t *testing.T) {
	k := setup(t)
	k.pair()
	k.withPaid()
	desk := k.worker("workstation", 2)
	desk.pollPaid("")
	desk.tell("~/.claude", subscribed("~/.claude", "me@example.com", used(0.10, 20*time.Hour)))
	k.s.Store.Add(store.Task{Source: "/code/api", Text: "a", Machine: "workstation"})
	if body := desk.claim("workstation", 1, nil); !strings.Contains(body, `"account":{"folder":null}`) {
		t.Errorf("with nothing named: %s", body)
	}
	if code, body := k.do("POST", "/api/machines/accounts", `{"name":"workstation","tasks":"~/.claude-api"}`); code != http.StatusOK {
		t.Fatalf("choosing the key: %d %s", code, body)
	}
	k.s.Store.Add(store.Task{Source: "/code/api", Text: "b", Machine: "workstation"})
	if body := desk.claim("workstation", 2, nil); !strings.Contains(body, `"account":{"folder":"~/.claude-api"}`) || !strings.Contains(body, "sk-test-1") {
		t.Errorf("with the API key chosen: %s", body)
	}
}

// TestTheTaskThatFindsTheSubscriptionUnreadWaitsWithTheOthers has the first task end as Claude Code said that nobody is
// signed in, before and after the computer read its account: once kamar knows it is the subscription, the task waits in
// the queue, and goes on when claude -p reads it again. One of an account nobody is signed in to waits for the user.
func TestTheTaskThatFindsTheSubscriptionUnreadWaitsWithTheOthers(t *testing.T) {
	for _, readFirst := range []bool{false, true} {
		k := setup(t)
		k.pair()
		desk := k.worker("workstation", 1)
		sub, unread := subscribed("~/.claude", "me@example.com", used(0.10, 20*time.Hour)), subscribed("~/.claude", "me@example.com", nil)
		unread.Unread = true
		desk.tell("~/.claude", sub)
		a, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "a", Machine: "workstation"})
		end := func() {
			t.Helper()
			if body := desk.claim("workstation", 1, nil); !strings.Contains(body, a.ID) {
				t.Fatalf("the task did not start: %s", body)
			}
			if readFirst {
				desk.tell("~/.claude", unread)
			}
			body, _ := json.Marshal(map[string]any{"state": store.NeedsHuman, "failure": agent.ErrSignedOut.Error(),
				"report": map[string]any{"ID": a.ID, "NeedsHuman": true, "Why": agent.ErrSignedOut.Error()}})
			if code, body := desk.do("POST", "/api/worker/tasks/"+a.ID+"/finish", string(body)); code != http.StatusOK {
				t.Fatalf("finishing: %d %s", code, body)
			}
		}
		end()
		if !readFirst {
			if got, _ := k.s.Store.Get(a.ID); got.State != store.NeedsHuman {
				t.Errorf("before the account is read the task is %s", got.State)
			}
			desk.tell("~/.claude", unread)
		}
		if got, _ := k.s.Store.Get(a.ID); got.State != store.Queued || got.Error != "" {
			t.Errorf("read first %v: the task is %s, %q", readFirst, got.State, got.Error)
		}
		if body := desk.claim("workstation", 1, nil); strings.Contains(body, a.ID) {
			t.Errorf("it started with a subscription claude -p does not read: %s", body)
		}
		desk.tell("~/.claude", sub)
		readFirst = false
		end()
		desk.tell("~/.claude", account.Known{Folder: "~/.claude"})
		if got, _ := k.s.Store.Get(a.ID); got.State != store.NeedsHuman {
			t.Errorf("with nobody signed in the task is %s, and only the user can sign in", got.State)
		}
	}
}

// TestKamarMCPLeavesTheKeysToKamarServe has another process than kamar serve choose an account for the server: it runs
// nothing with it, so it writes no key and removes none.
func TestKamarMCPLeavesTheKeysToKamarServe(t *testing.T) {
	k := setup(t)
	k.pair()
	k.withPaid()
	k.s.Accounts = &account.Keeper{Data: t.TempDir(), Own: func() string { return "" }, Say: func(string) {}}
	home, _ := os.UserHomeDir()
	if code, body := k.do("POST", "/api/machines/accounts/paid",
		`{"folder":"~/.claude-vertex","kind":"vertex","region":"global","project":"p","secrets":{"GOOGLE_CREDENTIALS_JSON":"{\"type\":\"service_account\"}"}}`); code != http.StatusOK {
		t.Fatalf("adding Vertex: %d %s", code, body)
	}
	key := filepath.Join(home, ".claude-vertex", "kamar-vertex-key.json")
	vertex, api := "~/.claude-vertex", "~/.claude-api"
	other := &Server{Store: k.s.Store, Config: k.s.Config, Vault: k.s.Vault}
	if _, err := other.SetAccounts("", &vertex, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(key); err == nil {
		t.Error("kamar mcp wrote the key")
	}
	if err := k.s.SettlePaid(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(key); err != nil {
		t.Fatalf("kamar serve did not write the key: %v", err)
	}
	if _, err := other.SetAccounts("", &api, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(key); err != nil {
		t.Errorf("kamar mcp removed the key: %v", err)
	}
}

// TestATaskOfTheServerThatFindsTheSubscriptionUnreadWaits is the same on kamar's server, whose queue asks for it as each
// task ends; a task that ended for something else, or long before, is left as it is.
func TestATaskOfTheServerThatFindsTheSubscriptionUnreadWaits(t *testing.T) {
	k := setup(t)
	end := func(text, why string) string {
		t.Helper()
		a, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: text})
		if err := k.s.Store.Start(a.ID); err != nil {
			t.Fatal(err)
		}
		report, _ := json.Marshal(map[string]any{"ID": a.ID, "NeedsHuman": true, "Why": why})
		if err := k.s.Store.Finish(a.ID, store.NeedsHuman, report, why); err != nil {
			t.Fatal(err)
		}
		return a.ID
	}
	state := func(id string) store.State {
		got, _ := k.s.Store.Get(id)
		return got.State
	}
	old := end("old", agent.ErrSignedOut.Error())
	if _, err := k.s.Store.DB().Exec(`UPDATE tasks SET finished_at = ? WHERE id = ?`, time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano), old); err != nil {
		t.Fatal(err)
	}
	first, other := end("first", agent.ErrSignedOut.Error()), end("other", "the gates still fail")
	unread := subscribed("~/.claude", "me@example.com", nil)
	unread.Unread = true
	if err := k.s.KeepAccount("", account.Report{Accounts: &account.Accounts{Tasks: "~/.claude", Known: []account.Known{unread}}}); err != nil {
		t.Fatal(err)
	}
	late := end("late", agent.ErrSignedOut.Error())
	k.s.RequeueUnread("")
	if state(first) != store.Queued || state(late) != store.Queued {
		t.Errorf("the tasks that found out are %s and %s", state(first), state(late))
	}
	if state(other) != store.NeedsHuman || state(old) != store.NeedsHuman {
		t.Errorf("one that ended for its gates is %s, and one of an hour ago %s", state(other), state(old))
	}
}

// TestTheServersTasksLeaveTheSubscriptionClaudeDoesNotReadBeforeAnyStartsAgain has claude -p stop reading one of the two
// subscriptions of kamar's server: once the queue may start a task, the one that found out is in it, and what starts runs
// with the other.
func TestTheServersTasksLeaveTheSubscriptionClaudeDoesNotReadBeforeAnyStartsAgain(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	for _, folder := range []string{".claude", ".claude-work"} {
		if err := os.MkdirAll(filepath.Join(home, folder), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	k := setup(t)
	if err := k.s.Config.Update(func(c *config.Config) error { c.ClaudeConfig = account.MostRoom; return nil }); err != nil {
		t.Fatal(err)
	}
	k.s.Accounts = &account.Keeper{Data: t.TempDir(), Bin: "/nonexistent/claude", Own: func() string { return "" }, Say: func(string) {}}
	first, work := subscribed("~/.claude", "me@example.com", used(0.10, 48*time.Hour)), subscribed("~/.claude-work", "work@example.com", used(0.60, 20*time.Hour))
	reads := func(known ...account.Known) {
		t.Helper()
		if err := k.s.KeepAccount("", account.Report{Accounts: &account.Accounts{Tasks: account.TasksFolder(), Known: known}}); err != nil {
			t.Fatal(err)
		}
	}
	reads(first, work)
	if got := account.TasksFolder(); got != "~/.claude" {
		t.Fatalf("with both read the tasks run with %s", got)
	}
	a, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "a"})
	k.s.Store.Start(a.ID)
	if err := k.s.Store.Finish(a.ID, store.NeedsHuman, json.RawMessage(`{"NeedsHuman":true}`), agent.ErrSignedOut.Error()); err != nil {
		t.Fatal(err)
	}
	first.Usage, first.Unread = nil, true
	reads(first, work)
	if got := account.TasksFolder(); got != "~/.claude-work" || k.s.PlanUnread("") != "" {
		t.Errorf("the tasks run with %s; %q", got, k.s.PlanUnread(""))
	}
	if got := mustTask(t, k, a.ID); got.State != store.Queued {
		t.Errorf("the task that found it out is %s, %q", got.State, got.Error)
	}
}

// TestATaskOfTheServerRunsWithTheKeyChosenAsItsSubscriptionWasNotRead has another process, such as kamar mcp, choose an
// account paid by use, an API key or a sign-in with no plan, for the server's tasks, which wait as claude -p does not read
// their subscription: the queue goes on only with the tasks moved to it, and one that was still running with the
// subscription goes on with it too.
func TestATaskOfTheServerRunsWithTheKeyChosenAsItsSubscriptionWasNotRead(t *testing.T) {
	for name, chosen := range map[string]account.Known{
		"an API key":             {Folder: "~/.claude-api", Identity: account.Identity{SignedIn: true}, Kind: account.APIKey},
		"a sign-in with no plan": {Folder: "~/.claude-console", Identity: account.Identity{SignedIn: true, Email: "console@example.com"}},
	} {
		t.Run(name, func(t *testing.T) {
			k := setup(t)
			k.pair()
			k.withPaid()
			own := filepath.Join(os.Getenv("HOME"), ".claude-own")
			for _, dir := range []string{own, filepath.Join(os.Getenv("HOME"), ".claude-console")} {
				if err := os.Mkdir(dir, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("CLAUDE_CONFIG_DIR", own)
			k.s.Accounts = &account.Keeper{Data: t.TempDir(), Own: func() string { return "" }, Say: func(string) {}}
			unread := subscribed("~/.claude-own", "server@example.com", nil)
			unread.Unread = true
			k.serverTells("~/.claude-own", unread, chosen)
			if why := k.s.TasksHeld(); why != account.PlanUnread {
				t.Errorf("with a subscription claude -p does not read: held, as %q", why)
			}
			running, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "a"})
			k.s.Store.Start(running.ID)

			if _, err := (&Server{Store: k.s.Store, Config: k.s.Config, Vault: k.s.Vault}).ChooseAccounts("", &chosen.Folder, nil); err != nil {
				t.Fatal(err)
			}
			if why, with := k.s.TasksHeld(), account.TasksFolder(); why != "" || with != chosen.Folder {
				t.Errorf("with it chosen: held, as %q, and a task that starts runs with %s", why, with)
			}
			if err := k.s.Store.Finish(running.ID, store.NeedsHuman, json.RawMessage(`{"NeedsHuman":true}`), agent.ErrSignedOut.Error()); err != nil {
				t.Fatal(err)
			}
			k.serverTells(chosen.Folder, unread, chosen)
			if got := mustTask(t, k, running.ID); got.State != store.Queued {
				t.Errorf("the task that was running with the subscription is %s, %q", got.State, got.Error)
			}
		})
	}
}

// TestAFolderOfKamarYAMLIsItsAccountHoweverItIsWritten has kamar.yaml name the accounts in full and with a slash at the
// end, where the server tells of them with ~.
func TestAFolderOfKamarYAMLIsItsAccountHoweverItIsWritten(t *testing.T) {
	for name, written := range map[string]func(folder string) string{
		"in full":                 func(folder string) string { return filepath.Join(os.Getenv("HOME"), folder) },
		"with a slash at the end": func(folder string) string { return "~/" + folder + "/" },
	} {
		t.Run(name, func(t *testing.T) {
			k := setup(t)
			k.pair()
			k.withPaid()
			k.s.Tools.Pause = func() plan.Limits { return plan.Limits{FiveHour: 0.9, SevenDay: 0.9} }
			if err := k.s.Config.Update(func(c *config.Config) error {
				c.ClaudeConfig, c.Chat.ClaudeConfig = written(".claude-work"), written(".claude-api")
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			work := subscribed("~/.claude-work", "work@example.com", used(0.95, 48*time.Hour))
			k.serverTells("~/.claude", work)
			if why := k.s.OwnHeld(); !strings.Contains(why, "95% of the week") {
				t.Errorf("over the limit of its plan, held as %q", why)
			}
			if v := k.s.accountsOf("", ""); *v.Tasks != "~/.claude-work" || v.Next != "~/.claude-work" || v.Chats != "~/.claude-api" {
				t.Errorf("Settings know no account in %q, %q and %q", *v.Tasks, v.Next, v.Chats)
			}

			work.Usage, work.Unread = nil, true
			k.serverTells("~/.claude-work", work)
			if why := k.s.PlanUnread(""); why != account.PlanUnread {
				t.Errorf("with a subscription claude -p does not read, the tasks wait for %q", why)
			}
			if alerts, err := k.s.Store.Alerts(); err != nil || len(alerts) != 1 || alerts[0].Kind != store.AlertPlanUnread {
				t.Errorf("alerts = %+v, %v", alerts, err)
			}
			unread := subscribed("~/.claude", "me@example.com", nil)
			unread.Unread, work.Unread = true, false
			k.serverTells("~/.claude-work", work, unread)
			if !k.s.leftUnread("") {
				t.Error("the tasks that left the subscription not read do not go on with this one")
			}

			if code, body := k.do("POST", "/api/machines/accounts/paid", `{"folder":"~/.claude-api","delete":true}`); code == http.StatusOK || !strings.Contains(body, "runs with it") {
				t.Errorf("the key of the conversations' account was removed: %d %s", code, body)
			}
		})
	}
}

// TestAnAccountPaidByUseWithNoKeyLiftsNoLimit has kamar.yaml name an account whose key is not in the vault: its tasks
// may go on with the subscription, so its plan holds them, and kamar serve hears what the account lacks.
func TestAnAccountPaidByUseWithNoKeyLiftsNoLimit(t *testing.T) {
	k := setup(t)
	k.pair()
	k.withPaid()
	k.s.Tools.Pause = func() plan.Limits { return plan.Limits{FiveHour: 0.9, SevenDay: 0.9} }
	name := func(folder string) {
		t.Helper()
		if err := k.s.Config.Update(func(c *config.Config) error {
			c.ClaudeAccounts = []account.Paid{{Folder: "~/.claude-api", Kind: account.APIKey}, {Folder: "~/.claude-bare", Kind: account.APIKey}}
			c.ClaudeConfig = folder
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	full := used(0.95, 48*time.Hour)
	k.serverTells("~/.claude", subscribed("~/.claude", "me@example.com", full))
	if err := k.s.Store.SetUsage(*full); err != nil {
		t.Fatal(err)
	}
	name("~/.claude-api")
	if err := k.s.SettlePaid(); err != nil {
		t.Fatal(err)
	}
	if u, _, err := k.s.TasksUsage(); err != nil || u.SevenDay.Utilization != 0 {
		t.Errorf("with its key the tasks wait for a plan: %+v, %v", u, err)
	}

	name("~/.claude-bare")
	if err := k.s.SettlePaid(); err == nil || !strings.Contains(err.Error(), "~/.claude-bare: it has not its API key") {
		t.Errorf("kamar serve hears %v", err)
	}
	for what, usage := range map[string]func() (agent.Usage, time.Time, error){
		"the queue": k.s.TasksUsage, "what makes tasks": func() (agent.Usage, time.Time, error) { return k.s.PlanUsage("") },
	} {
		if u, _, err := usage(); err != nil || u.SevenDay.Utilization != 0.95 {
			t.Errorf("without its key %s goes by %+v, %v; want the plan of the subscription", what, u, err)
		}
	}
	if err := k.s.RunPaid(); err == nil || !strings.Contains(err.Error(), "it has not its API key") {
		t.Errorf("kamar run goes on: %v", err)
	}
}

// TestASignInWithNoPlanSaysWhatItSpent has a computer tell what each of its accounts spent: those paid by use say it, the
// one kamar.yaml does not have too, and a subscription does not.
func TestASignInWithNoPlanSaysWhatItSpent(t *testing.T) {
	k := setup(t)
	k.pair()
	k.withPaid()
	k.serverTells("~/.claude", subscribed("~/.claude", "me@example.com", used(0.2, 48*time.Hour)))
	spent := map[string]account.Spent{
		"~/.claude": {Month: "2026-12", MonthUSD: 40, TotalUSD: 90}, "~/.claude-console": {Month: "2026-12", MonthUSD: 1.5, TotalUSD: 4},
	}
	console := account.Known{Folder: "~/.claude-console", Identity: account.Identity{SignedIn: true, Email: "me@example.com"}}
	idle := account.Known{Folder: "~/.claude-idle", Identity: account.Identity{SignedIn: true, Email: "idle@example.com"}}
	if err := k.s.KeepAccount("", account.Report{Accounts: &account.Accounts{Tasks: "~/.claude", Spent: spent,
		Known: []account.Known{subscribed("~/.claude", "me@example.com", nil), console, idle, {Folder: "~/.claude-out"}}}}); err != nil {
		t.Fatal(err)
	}
	said := map[string]*account.Spent{}
	for _, v := range k.s.accountsOf("", "").Known {
		said[v.Folder] = v.Spent
		if plan := v.Folder == "~/.claude"; plan != (v.Usage != nil) {
			t.Errorf("%s says of a plan: %+v", v.Folder, v.Usage)
		}
	}
	for folder, want := range map[string]*account.Spent{"~/.claude": nil, "~/.claude-out": nil, "~/.claude-idle": {}, "~/.claude-api": {},
		"~/.claude-console": {Month: "2026-12", MonthUSD: 1.5, TotalUSD: 4}} {
		if got := said[folder]; (got == nil) != (want == nil) || got != nil && *got != *want {
			t.Errorf("%s spent %+v; want %+v", folder, got, want)
		}
	}
}

// TestAnAccountPaidByUseIsOneFolderHoweverItIsWritten has claude_accounts name its folder in full and with a slash at the
// end: with auto and no subscription, Settings, the server and a computer all call it the same.
func TestAnAccountPaidByUseIsOneFolderHoweverItIsWritten(t *testing.T) {
	for name, written := range map[string]func(folder string) string{
		"in full":                 func(folder string) string { return filepath.Join(os.Getenv("HOME"), folder) },
		"with a slash at the end": func(folder string) string { return "~/" + folder + "/" },
	} {
		t.Run(name, func(t *testing.T) {
			k := setup(t)
			k.pair()
			k.withPaid()
			folder := written(".claude-key")
			if err := k.s.Vault.Set(paidScope(folder), account.AnthropicKey, "sk-test-2"); err != nil {
				t.Fatal(err)
			}
			if err := k.s.Config.Update(func(c *config.Config) error {
				c.ClaudeAccounts = []account.Paid{{Folder: folder, Kind: account.APIKey}}
				c.ClaudeConfig, c.Chat.ClaudeConfig = account.MostRoom, folder
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			k.serverTells("~/.claude", account.Known{Folder: "~/.claude"})
			v := k.s.accountsOf("", "")
			if i := slices.IndexFunc(v.Known, func(k knownView) bool { return k.Kind != "" }); i < 0 || v.Next != v.Known[i].Folder || v.Chats != v.Known[i].Folder {
				t.Errorf("Settings mark no account as that of the tasks, %q, and the conversations, %q: %+v", v.Next, v.Chats, v.Known)
			}

			desk := k.worker("workstation", 1)
			desk.pollPaid("")
			desk.tell("~/.claude", account.Known{Folder: "~/.claude"})
			for _, choice := range []string{account.MostRoom, folder} {
				if code, body := k.do("POST", "/api/machines/accounts", `{"name":"workstation","tasks":"`+choice+`"}`); code != http.StatusOK || !strings.Contains(body, `"next":"~/.claude-key"`) {
					t.Fatalf("choosing %s: %d %s", choice, code, body)
				}
				// The home folder of the computer may be another.
				if tasks, paid, _ := desk.pollPaid(""); tasks != "~/.claude-key" || len(paid) != 1 || paid[0].Folder != "~/.claude-key" || paid[0].Secrets[account.AnthropicKey] != "sk-test-2" {
					t.Errorf("with %s the computer runs with %q, and has the key of %d accounts", choice, tasks, len(paid))
				}
			}
		})
	}
}

// TestNoPlanHoldsASignInWithNoPlan has the user choose a sign-in with no plan once the subscription is at its limit: its
// tasks are paid by use, so they start, also with the email of the subscription.
func TestNoPlanHoldsASignInWithNoPlan(t *testing.T) {
	console := func(email string) account.Known {
		return account.Known{Folder: "~/.claude-console", Identity: account.Identity{SignedIn: true, Email: email}}
	}
	full := used(0.95, 48*time.Hour)
	sub := subscribed("~/.claude", "me@example.com", full)
	silent := account.Known{Folder: "~/.claude-console", Problem: "claude did not answer"}
	limits := func() plan.Limits { return plan.Limits{FiveHour: 0.9, SevenDay: 0.9} }

	t.Run("on kamar's server, with the subscription's email", func(t *testing.T) {
		k := setup(t)
		k.pair()
		k.s.Tools.Pause = limits
		k.serverTells("~/.claude", sub, console("me@example.com"))
		if err := k.s.Store.SetUsage(*full); err != nil {
			t.Fatal(err)
		}
		if why := k.s.OwnHeld(); !strings.Contains(why, "95% of the week") {
			t.Fatalf("with the subscription at its limit, held as %q", why)
		}
		folder := "~/.claude-console"
		if _, err := k.s.SetAccounts("", &folder, nil); err != nil {
			t.Fatal(err)
		}
		if why := k.s.OwnHeld(); why != "" {
			t.Errorf("with the sign-in with no plan, held as %q", why)
		}
		for what, usage := range map[string]func() (agent.Usage, time.Time, error){
			"the queue": k.s.TasksUsage, "what makes tasks": func() (agent.Usage, time.Time, error) { return k.s.PlanUsage("") },
		} {
			if u, _, err := usage(); err != nil || u.SevenDay.Utilization != 0 {
				t.Errorf("%s goes by a plan: %+v, %v", what, u, err)
			}
		}
	})
	for _, email := range []string{"me@example.com", "dev@example.com"} {
		t.Run("on a connected computer, as "+email, func(t *testing.T) {
			k := setup(t)
			k.pair()
			k.s.Tools.Pause = limits
			// The last usage kamar kept of the tasks says to wait.
			k.s.Holding = func() bool { return true }
			desk := k.worker("workstation", 1)
			desk.pollAccounts()
			desk.tell("~/.claude", sub, console(email))
			a, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "a", Machine: "workstation"})
			if body := desk.claim("workstation", 1, nil); strings.Contains(body, a.ID) {
				t.Fatalf("a task started with the subscription at its limit: %s", body)
			}
			if code, body := k.do("POST", "/api/machines/accounts", `{"name":"workstation","tasks":"~/.claude-console"}`); code != http.StatusOK {
				t.Fatalf("choosing the sign-in with no plan: %d %s", code, body)
			}
			// One Claude Code does not say whose it is for once is what it was.
			desk.tell("~/.claude-console", sub, silent)
			desk.tell("~/.claude-console", sub, silent)
			if body := desk.claim("workstation", 1, nil); !strings.Contains(body, a.ID) || !strings.Contains(body, `"account":{"folder":"~/.claude-console"}`) {
				t.Errorf("the task waits for a plan it does not spend: %s", body)
			}
		})
	}
}

// TestASubscriptionWithNoPlanNamedWaitsForItsPlan has Claude Code name no plan of an account whose plan's usage /usage
// gave: nothing configured, its tasks wait for that plan as they always did, also while it is not read again.
func TestASubscriptionWithNoPlanNamedWaitsForItsPlan(t *testing.T) {
	full := used(0.95, 48*time.Hour)
	me, later := signedIn("~/.claude", "me@example.com", full), signedIn("~/.claude", "me@example.com", nil)
	silent := account.Known{Folder: "~/.claude", Problem: "claude did not answer"}
	// A computer tells its accounts again without the usage, may fail to read it, and a kamar of before marks nothing.
	says := []account.Known{me, later, silent, silent, later}
	limits := func() plan.Limits { return plan.Limits{FiveHour: 0.9, SevenDay: 0.9} }

	t.Run("on kamar's server", func(t *testing.T) {
		k := setup(t)
		k.pair()
		k.s.Tools.Pause = limits
		if err := k.s.Store.SetUsage(*full); err != nil {
			t.Fatal(err)
		}
		for i, known := range says {
			k.serverTells("~/.claude", known)
			if why := k.s.OwnHeld(); !strings.Contains(why, "95% of the week") {
				t.Errorf("%d: held as %q", i, why)
			}
			for what, usage := range map[string]func() (agent.Usage, time.Time, error){
				"the queue": k.s.TasksUsage, "what makes tasks": func() (agent.Usage, time.Time, error) { return k.s.PlanUsage("") },
			} {
				if u, _, err := usage(); err != nil || u.SevenDay.Utilization != 0.95 {
					t.Errorf("%d: %s goes by %+v, %v", i, what, u, err)
				}
			}
			if v := k.s.accountsOf("", "").Known[0]; v.Spent != nil || known.SignedIn && v.Usage == nil {
				t.Errorf("%d: Settings say it is paid by use: %+v", i, v)
			}
		}
		// Signed in there to an account with no plan, it is that one.
		k.serverTells("~/.claude", signedIn("~/.claude", "dev@example.com", nil))
		if u, _, err := k.s.TasksUsage(); err != nil || u.SevenDay.Utilization != 0 || k.s.accountsOf("", "").Known[0].Spent == nil {
			t.Errorf("another account there goes by the plan of the one before: %+v, %v", u, err)
		}
	})
	t.Run("on a connected computer", func(t *testing.T) {
		k := setup(t)
		k.pair()
		k.s.Tools.Pause = limits
		desk := k.worker("workstation", 1)
		desk.pollAccounts()
		a, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "a", Machine: "workstation"})
		for i, known := range says {
			desk.tell("~/.claude", known)
			k.s.Holding = func() bool { return !known.SignedIn }
			if body := desk.claim("workstation", 1, nil); strings.Contains(body, a.ID) {
				t.Fatalf("%d: a task started with the plan at its limit: %s", i, body)
			}
		}
	})
	t.Run("with auto, beside one whose plan is named", func(t *testing.T) {
		k := setup(t)
		k.pair()
		k.withPaid()
		k.s.Tools.Pause = limits
		desk := k.worker("workstation", 1)
		desk.pollPaid("")
		desk.tell("~/.claude", subscribed("~/.claude", "me@example.com", full), signedIn("~/.claude-work", "work@example.com", used(0.2, 48*time.Hour)))
		if code, body := k.do("POST", "/api/machines/accounts", `{"name":"workstation","tasks":"auto"}`); code != http.StatusOK {
			t.Fatalf("choosing auto: %d %s", code, body)
		}
		if tasks, _, _ := desk.pollPaid(""); tasks != "~/.claude-work" {
			t.Errorf("the tasks went to %q, not to the subscription with room", tasks)
		}
	})
}
