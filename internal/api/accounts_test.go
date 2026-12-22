package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/store"
)

// tell has the worker tell the server of its accounts, as its kamar worker does: its tasks run with the account in
// tasks, and it knows those of known.
func (w *worker) tell(tasks string, known ...account.Known) {
	w.k.t.Helper()
	data, _ := json.Marshal(account.Report{Accounts: &account.Accounts{Tasks: tasks, Known: known}})
	if code, body := w.do("POST", "/api/worker/account", string(data)); code != http.StatusOK {
		w.k.t.Fatalf("telling the accounts: %d %s", code, body)
	}
}

// pollAccounts polls as a kamar worker that moves its tasks to another account, and says the folder Settings name for
// them and what it is to do about signing in.
func (w *worker) pollAccounts() (*string, []account.Order) {
	w.k.t.Helper()
	code, body := w.do("POST", "/api/worker/chats/poll", `{"running":[],"takes":["account","tasks"]}`)
	var out struct {
		Tasks  *string         `json:"tasks_folder"`
		Orders []account.Order `json:"account_orders"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(body), &out) != nil {
		w.k.t.Fatalf("poll = %d %s", code, body)
	}
	return out.Tasks, out.Orders
}

func used(week float64, resets time.Duration) *agent.Usage {
	now := time.Now()
	return &agent.Usage{Status: "allowed", FiveHour: agent.Window{Utilization: 0.1, ResetsAt: now.Add(time.Hour)},
		SevenDay: agent.Window{Utilization: week, ResetsAt: now.Add(resets)}}
}

func signedIn(folder, email string, u *agent.Usage) account.Known {
	return account.Known{Folder: folder, Identity: account.Identity{SignedIn: true, Email: email}, Usage: u}
}

func TestEachComputerWaitsForThePlanOfTheAccountItsTasksSpend(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Tools.Pause = func() plan.Limits { return plan.Limits{FiveHour: 0.9, SevenDay: 0.9} }
	// The plan of the tasks as a whole, as kamar kept it before, says to wait: each computer goes by its own account.
	k.s.Holding = func() bool { return true }
	desk, lap := k.worker("workstation", 1), k.worker("laptop", 1)
	desk.pollAccounts()
	desk.tell("~/.claude-work", signedIn("~/.claude-work", "work@example.com", used(0.95, 48*time.Hour)),
		signedIn("~/.claude", "me@example.com", used(0.43, 20*time.Hour)))
	// The laptop's account is the same as one of the workstation's: what the workstation read of it counts there too.
	lap.tell("~/.claude", signedIn("~/.claude", "me@example.com", nil))
	a, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "a", Machine: "workstation"})
	b, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "b", Machine: "laptop"})

	if body := desk.claim("workstation", 1, nil); strings.Contains(body, a.ID) {
		t.Errorf("the workstation started a task with its account at 95%% of its week: %s", body)
	}
	if body := lap.claim("laptop", 1, nil); !strings.Contains(body, b.ID) {
		t.Errorf("the laptop waited for the plan of another account: %s", body)
	}

	// The user moves the workstation's tasks to the account with room left: its next task goes, with no restart.
	code, body := k.do("POST", "/api/machines/accounts", `{"name":"workstation","tasks":"~/.claude"}`)
	if code != http.StatusOK || !strings.Contains(body, `"next":"~/.claude"`) {
		t.Fatalf("moving the tasks: %d %s", code, body)
	}
	if tasks, _ := desk.pollAccounts(); tasks == nil || *tasks != "~/.claude" {
		t.Errorf("the workstation was told its tasks go to %v", tasks)
	}
	if body := desk.claim("workstation", 1, nil); !strings.Contains(body, a.ID) {
		t.Errorf("the workstation still waits once its tasks go to an account with room: %s", body)
	}
}

func TestATaskAccountMustBeOneTheComputerHasSignedIn(t *testing.T) {
	k := setup(t)
	k.pair()
	desk := k.worker("workstation", 1)
	desk.pollAccounts()
	desk.tell("~/.claude", signedIn("~/.claude", "me@example.com", nil), account.Known{Folder: "~/.claude-old"})
	for _, folder := range []string{"~/.claude-none", "~/.claude-old"} {
		if code, body := k.do("POST", "/api/machines/accounts", `{"name":"workstation","tasks":"`+folder+`"}`); code != http.StatusBadRequest {
			t.Errorf("tasks to %s: %d %s", folder, code, body)
		}
	}
	k.worker("laptop", 1)
	if code, body := k.do("POST", "/api/machines/accounts", `{"name":"laptop","tasks":"~/.claude"}`); code != http.StatusBadRequest ||
		!strings.Contains(body, "update kamar") {
		t.Errorf("a computer whose kamar cannot move its tasks: %d %s", code, body)
	}
}

func TestTheAccountWithTheMostRoomTakesTheTasksOnItsOwn(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Tools.Pause = func() plan.Limits { return plan.Limits{FiveHour: 0.9, SevenDay: 0.9} }
	desk := k.worker("workstation", 1)
	desk.pollAccounts()
	desk.tell("~/.claude-work", signedIn("~/.claude-work", "work@example.com", used(0.76, 48*time.Hour)),
		signedIn("~/.claude", "me@example.com", used(0.43, 20*time.Hour)))
	if tasks, _ := desk.pollAccounts(); tasks != nil {
		t.Fatalf("with nothing chosen the tasks were sent to %s", *tasks)
	}
	if code, body := k.do("POST", "/api/machines/accounts", `{"name":"workstation","tasks":"auto"}`); code != http.StatusOK {
		t.Fatalf("choosing the one with the most room: %d %s", code, body)
	}
	if tasks, _ := desk.pollAccounts(); tasks == nil || *tasks != "~/.claude" {
		t.Errorf("the tasks went to %v, not to the account at 43%%", tasks)
	}
	// Once the other has more room, they go there.
	desk.tell("~/.claude", signedIn("~/.claude-work", "work@example.com", used(0.10, 40*time.Hour)),
		signedIn("~/.claude", "me@example.com", used(0.60, 20*time.Hour)))
	if tasks, _ := desk.pollAccounts(); tasks == nil || *tasks != "~/.claude-work" {
		t.Errorf("the tasks went to %v, not to the account at 10%%", tasks)
	}
	_, body := k.do("GET", "/api/machines", "")
	var ms []machineView
	if err := json.Unmarshal([]byte(body), &ms); err != nil || len(ms) != 1 || ms[0].Accounts == nil {
		t.Fatalf("machines = %s", body)
	}
	got := ms[0].Accounts
	if got.Tasks == nil || *got.Tasks != account.MostRoom || got.Next != "~/.claude-work" || got.InUse != "~/.claude" || len(got.Known) != 2 ||
		got.Known[0].Usage == nil || got.Known[0].Usage.Week != 10 || got.Known[0].Usage.WeekPause != 90 {
		t.Errorf("the accounts of the workstation: %+v", got)
	}
}

// TestASubscriptionClaudeDoesNotReadTakesNoTaskWhileAnotherCan has claude -p stop reading one of the two subscriptions
// of a computer whose tasks go to the one with the most room: they go to the other, with what is left of its plan, even
// once the windows of the first are over and it looks empty. With neither read they wait, and no money is spent.
func TestASubscriptionClaudeDoesNotReadTakesNoTaskWhileAnotherCan(t *testing.T) {
	gone := func(folder, email string) account.Known {
		k := subscribed(folder, email, nil)
		k.Unread = true
		return k
	}
	key := account.Known{Folder: "~/.claude-api", Identity: account.Identity{SignedIn: true}, Kind: account.APIKey}
	for name, second := range map[string]*agent.Usage{"the other with a reading": used(0.60, 20*time.Hour), "the other not read yet": nil} {
		t.Run(name, func(t *testing.T) {
			k := setup(t)
			k.pair()
			k.withPaid()
			clock := &testClock{at: time.Now()}
			k.s.Now = clock.now
			k.s.Tools.Pause = func() plan.Limits { return plan.Limits{FiveHour: 0.9, SevenDay: 0.9} }
			desk := k.worker("workstation", 1)
			desk.pollPaid("")
			desk.tell("~/.claude", subscribed("~/.claude", "me@example.com", used(0.10, 48*time.Hour)), subscribed("~/.claude-work", "work@example.com", second), key)
			if code, body := k.do("POST", "/api/machines/accounts", `{"name":"workstation","tasks":"auto"}`); code != http.StatusOK {
				t.Fatalf("choosing auto: %d %s", code, body)
			}
			goes := func(when, folder string) {
				t.Helper()
				if tasks, paid, _ := desk.pollPaid(""); tasks != folder || len(paid) != 0 {
					t.Errorf("%s the tasks went to %q, not to %s, with %d keys", when, tasks, folder, len(paid))
				}
			}
			goes("with both read", "~/.claude")
			a, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "a", Machine: "workstation"})
			ends := func() {
				t.Helper()
				if body := desk.claim("workstation", 1, nil); !strings.Contains(body, a.ID) {
					t.Fatalf("the task did not start: %s", body)
				}
				end, _ := json.Marshal(map[string]any{"state": store.NeedsHuman, "failure": agent.ErrSignedOut.Error(),
					"report": map[string]any{"ID": a.ID, "NeedsHuman": true, "Why": agent.ErrSignedOut.Error()}})
				if code, body := desk.do("POST", "/api/worker/tasks/"+a.ID+"/finish", string(end)); code != http.StatusOK {
					t.Fatalf("finishing: %d %s", code, body)
				}
			}
			ends()

			// The task that found out goes on with the other, and it is the only one that knew.
			desk.tell("~/.claude", gone("~/.claude", "me@example.com"), subscribed("~/.claude-work", "work@example.com", second), key)
			goes("with the first not read", "~/.claude-work")
			if got := mustTask(t, k, a.ID); got.State != store.Queued {
				t.Errorf("the task that found it out is %s, %q", got.State, got.Error)
			}
			if al, err := k.s.Store.AlertOf(store.AlertPlanUnread + ":workstation"); err != nil || al != nil {
				t.Errorf("the user is told that no task can run: %+v, %v", al, err)
			}
			if body := desk.claim("workstation", 1, nil); !strings.Contains(body, a.ID) || !strings.Contains(body, `"account":{"folder":"~/.claude-work"}`) {
				t.Errorf("the task does not go on with the other: %s", body)
			}
			// One that ends so again is the user's to see to.
			end, _ := json.Marshal(map[string]any{"state": store.NeedsHuman, "failure": agent.ErrSignedOut.Error(), "report": map[string]any{"ID": a.ID}})
			desk.do("POST", "/api/worker/tasks/"+a.ID+"/finish", string(end))
			desk.tell("~/.claude-work", gone("~/.claude", "me@example.com"), subscribed("~/.claude-work", "work@example.com", second), key)
			if got := mustTask(t, k, a.ID); got.State != store.NeedsHuman {
				t.Errorf("the task that ended so with the other too is %s", got.State)
			}

			clock.add(72 * time.Hour)
			goes("with the windows of the first over", "~/.claude-work")
			desk.tell("~/.claude-work", gone("~/.claude", "me@example.com"), gone("~/.claude-work", "work@example.com"), key)
			if tasks, paid, _ := desk.pollPaid(""); tasks == "~/.claude-api" || len(paid) != 0 {
				t.Errorf("with none read the tasks went to %q, which spends money nobody chose to", tasks)
			}
			b, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "b", Machine: "workstation"})
			if body := desk.claim("workstation", 1, nil); strings.Contains(body, b.ID) {
				t.Errorf("with none read a task started: %s", body)
			}
			if al, err := k.s.Store.AlertOf(store.AlertPlanUnread + ":workstation"); err != nil || al == nil {
				t.Errorf("with none read the user is told nothing: %v", err)
			}
		})
	}
}

// TestASignInWithNoPlanTakesNoTaskFromASubscription has a computer signed in to a subscription and, in another folder, to
// an account with no plan, which is paid by use as one of the Anthropic Console is. With auto the tasks wait for the
// subscription claude -p stops reading, the one that found it out too, whatever account the computer was set up with, and
// go with it, never with the other, while Claude Code does not say whose it is.
func TestASignInWithNoPlanTakesNoTaskFromASubscription(t *testing.T) {
	byUse := subscribed("~/.claude-console", "me@example.com", nil)
	byUse.Plan = ""
	unread := subscribed("~/.claude", "me@example.com", nil)
	unread.Unread = true
	silent := account.Known{Folder: "~/.claude", Problem: "claude did not answer"}
	silentToo := account.Known{Folder: "~/.claude-console", Problem: "claude did not answer"}
	for name, had := range map[string]*agent.Usage{"the subscription with a reading, of the same email": used(0.10, 48*time.Hour), "the subscription not read yet": nil} {
		t.Run(name, func(t *testing.T) {
			k := setup(t)
			k.pair()
			k.s.Tools.Pause = func() plan.Limits { return plan.Limits{FiveHour: 0.9, SevenDay: 0.9} }
			desk := k.worker("workstation", 1)
			desk.pollAccounts()
			desk.tell("~/.claude-console", byUse, subscribed("~/.claude", "me@example.com", had))
			if code, body := k.do("POST", "/api/machines/accounts", `{"name":"workstation","tasks":"auto"}`); code != http.StatusOK {
				t.Fatalf("choosing auto: %d %s", code, body)
			}
			goes := func(when string) {
				t.Helper()
				if tasks, _ := desk.pollAccounts(); tasks == nil || *tasks != "~/.claude" {
					t.Errorf("%s the tasks went to %v, not to the subscription", when, tasks)
				}
			}
			goes("with the subscription read")
			for _, on := range []string{"~/.claude", "~/.claude-console"} {
				desk.tell(on, byUse, silent)
				goes("with Claude Code not saying whose the subscription is")
				desk.tell(on, silentToo, silent)
				goes("with Claude Code not saying whose either is")
			}
			desk.tell("~/.claude", byUse, subscribed("~/.claude", "me@example.com", had))
			a, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "a", Machine: "workstation"})
			if body := desk.claim("workstation", 1, nil); !strings.Contains(body, a.ID) {
				t.Fatalf("the task did not start: %s", body)
			}
			end, _ := json.Marshal(map[string]any{"state": store.NeedsHuman, "failure": agent.ErrSignedOut.Error(), "report": map[string]any{"ID": a.ID, "NeedsHuman": true}})
			if code, body := desk.do("POST", "/api/worker/tasks/"+a.ID+"/finish", string(end)); code != http.StatusOK {
				t.Fatalf("finishing: %d %s", code, body)
			}

			// Also with the tasks still on the account with no plan, as before the computer heard of auto.
			for _, on := range []string{"~/.claude", "~/.claude-console"} {
				// What Claude Code does not say of it twice changes nothing.
				for _, sub := range []account.Known{unread, silent, silent} {
					desk.tell(on, byUse, sub)
					goes("with the subscription not read")
					if got := mustTask(t, k, a.ID); got.State != store.Queued {
						t.Errorf("the task that found it out is %s, %q", got.State, got.Error)
					}
					if body := desk.claim("workstation", 1, nil); strings.Contains(body, a.ID) {
						t.Errorf("a task started, which spends money nobody chose to: %s", body)
					}
					if al, err := k.s.Store.AlertOf(store.AlertPlanUnread + ":workstation"); err != nil || al == nil {
						t.Errorf("the user is told nothing: %v", err)
					}
				}
			}

			// Once the user chooses it, they go with it.
			if code, body := k.do("POST", "/api/machines/accounts", `{"name":"workstation","tasks":"~/.claude-console"}`); code != http.StatusOK {
				t.Fatalf("choosing the account with no plan: %d %s", code, body)
			}
			if body := desk.claim("workstation", 1, nil); !strings.Contains(body, a.ID) || !strings.Contains(body, `"account":{"folder":"~/.claude-console"}`) {
				t.Errorf("the task does not start with the account the user chose: %s", body)
			}
		})
	}
}

// TestWithNoSubscriptionTheTasksGoToAnAccountPaidByUseThatWorks has the tasks of a computer with no subscription go, with
// auto, to an account paid by use, and never stay with one nobody is signed in to. They stay there while Claude Code does
// not say whose a folder is that was no subscription when it last said.
func TestWithNoSubscriptionTheTasksGoToAnAccountPaidByUseThatWorks(t *testing.T) {
	byUse := func(folder string) account.Known {
		return account.Known{Folder: folder, Identity: account.Identity{SignedIn: true, Email: "me@example.com"}}
	}
	silent := func(folder string) account.Known {
		return account.Known{Folder: folder, Problem: "claude did not answer"}
	}
	out := account.Known{Folder: "~/.claude"}
	for name, c := range map[string]struct {
		on    string
		known []account.Known
		// then is what it says next, twice, when it is not the same.
		then []account.Known
		want string
	}{
		"its own signed out, and a sign-in with no plan":          {"~/.claude", []account.Known{out, byUse("~/.claude-console")}, nil, "~/.claude-console"},
		"the sign-in with no plan in use":                         {"~/.claude-other", []account.Known{out, byUse("~/.claude-console"), byUse("~/.claude-other")}, nil, "~/.claude-other"},
		"nobody signed in anywhere":                               {"~/.claude", []account.Known{out}, nil, "~/.claude-api"},
		"its own signed out, and a subscription not read yet too": {"~/.claude", []account.Known{out, byUse("~/.claude-console"), subscribed("~/.claude-work", "work@example.com", nil)}, nil, "~/.claude-work"},
		"the one signed out does not say": {"~/.claude", []account.Known{out, byUse("~/.claude-console")},
			[]account.Known{silent("~/.claude"), byUse("~/.claude-console")}, "~/.claude-console"},
		"the one signed out, which it left out, does not say": {"~/.claude-console", []account.Known{byUse("~/.claude-console")},
			[]account.Known{silent("~/.claude"), byUse("~/.claude-console")}, "~/.claude-console"},
		"none says": {"~/.claude-console", []account.Known{byUse("~/.claude-console")},
			[]account.Known{silent("~/.claude"), silent("~/.claude-console")}, "~/.claude-console"},
		"nobody signed in anywhere, and none says": {"~/.claude-api", []account.Known{out}, []account.Known{silent("~/.claude")}, "~/.claude-api"},
		"one never said": {"~/.claude-console", []account.Known{silent("~/.claude"), byUse("~/.claude-console")}, nil, "~/.claude"},
	} {
		t.Run(name, func(t *testing.T) {
			k := setup(t)
			k.pair()
			k.withPaid()
			desk := k.worker("workstation", 1)
			desk.pollPaid("")
			desk.tell(c.on, c.known...)
			if c.then != nil {
				desk.tell(c.on, c.then...)
				desk.tell(c.on, c.then...)
			}
			if code, body := k.do("POST", "/api/machines/accounts", `{"name":"workstation","tasks":"auto"}`); code != http.StatusOK {
				t.Fatalf("choosing auto: %d %s", code, body)
			}
			if tasks, _, _ := desk.pollPaid(""); tasks != c.want {
				t.Errorf("the tasks went to %q; want %s", tasks, c.want)
			}
			a, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "a", Machine: "workstation"})
			if body := desk.claim("workstation", 1, nil); !strings.Contains(body, a.ID) || !strings.Contains(body, `"account":{"folder":"`+c.want+`"}`) {
				t.Errorf("the task does not start with it: %s", body)
			}
		})
	}
}

func TestSigningInToAnotherAccountNamesItForNothing(t *testing.T) {
	k := setup(t)
	k.pair()
	desk := k.worker("workstation", 1)
	desk.pollAccounts()
	desk.tell("~/.claude", signedIn("~/.claude", "me@example.com", nil))
	if code, body := k.do("POST", "/api/machines/accounts/login", `{"name":"workstation","do":"start","folder":"~/.claude-2"}`); code != http.StatusOK {
		t.Fatalf("start: %d %s", code, body)
	}
	_, orders := desk.pollAccounts()
	if len(orders) != 1 || orders[0].Do != "start" || orders[0].For != account.AddAccount || orders[0].Folder != "~/.claude-2" {
		t.Fatalf("the workstation was told %+v", orders)
	}
	for _, l := range []account.Login{{Stage: account.Waiting, For: account.AddAccount, Folder: "~/.claude-2", URL: "https://claude.example.com/x"},
		{Stage: account.Done, For: account.AddAccount, Folder: "~/.claude-2"}} {
		data, _ := json.Marshal(account.Report{Login: &l})
		if code, body := desk.do("POST", "/api/worker/account", string(data)); code != http.StatusOK {
			t.Fatalf("telling how it goes: %d %s", code, body)
		}
	}
	if a, err := k.s.Store.ChatAccountOf("workstation"); err != nil || a.Folder != nil {
		t.Errorf("the new account went to the conversations: %+v", a)
	}
	if a, err := k.s.Store.MachineAccountsOf("workstation"); err != nil || a.Tasks != nil {
		t.Errorf("the new account went to the tasks: %+v", a)
	}
}

func TestThePlanOfTheTasksIsTheNewAccountsOnceTheyMove(t *testing.T) {
	k := setup(t)
	k.pair()
	// The plan holds the queue: a reading of the same account waits for its own, one of another account does not.
	k.s.Holding = func() bool { return true }
	desk := k.worker("workstation", 1)
	desk.pollAccounts()
	full, roomy := used(0.95, 48*time.Hour), used(0.20, 48*time.Hour)
	tell := func(tasks string, u *agent.Usage) {
		t.Helper()
		data, _ := json.Marshal(account.Report{TasksUsage: u, Accounts: &account.Accounts{Tasks: tasks,
			Known: []account.Known{signedIn("~/.claude-work", "work@example.com", full), signedIn("~/.claude", "me@example.com", roomy)}}})
		if code, body := desk.do("POST", "/api/worker/account", string(data)); code != http.StatusOK {
			t.Fatalf("telling the accounts: %d %s", code, body)
		}
	}
	week := func() float64 {
		u, _, err := k.s.Store.Usage()
		if err != nil {
			t.Fatal(err)
		}
		return u.SevenDay.Utilization
	}
	tell("~/.claude-work", full)
	if got := week(); got != 0.95 {
		t.Fatalf("the plan of the tasks is at %v", got)
	}
	tell("~/.claude", roomy)
	if whose, _ := k.s.Store.UsageAccount(); week() != 0.20 || whose != "me@example.com" {
		t.Errorf("once the tasks moved, their plan is %s's at %v", whose, week())
	}
	tell("~/.claude", used(0.30, 48*time.Hour))
	if got := week(); got != 0.20 {
		t.Errorf("a reading of the same account while the plan holds the queue changed it to %v", got)
	}
}

func TestKamarMCPOnTheServersComputerChoosesTheAccountOfAComputer(t *testing.T) {
	k := setup(t)
	k.pair()
	desk := k.worker("workstation", 1)
	desk.pollAccounts()
	desk.tell("~/.claude", signedIn("~/.claude", "me@example.com", nil), signedIn("~/.claude-work", "work@example.com", nil))
	// kamar mcp there opens the same store and kamar.yaml, with none of what kamar serve keeps in memory.
	local := &Server{Store: k.s.Store, Config: k.s.Config}
	work := "~/.claude-work"
	if _, err := local.ChooseAccounts("workstation", &work, nil); err != nil {
		t.Fatal(err)
	}
	if tasks, _ := desk.pollAccounts(); tasks == nil || *tasks != work {
		t.Errorf("kamar serve sent the tasks of the workstation to %v", tasks)
	}
	auto := account.MostRoom
	if _, err := local.ChooseAccounts("", &auto, nil); err != nil || k.s.Config.Get().ClaudeConfig != account.MostRoom {
		t.Errorf("the server's tasks: %v, kamar.yaml says %q", err, k.s.Config.Get().ClaudeConfig)
	}
}

// TestALimitReachedWithTheAccountTheTasksLeftIsThatAccounts: a computer's tasks run with ~/.claude-work, near its
// plan's limit, and the user moves them to ~/.claude, which the computer says at once. The round that was running goes
// on with ~/.claude-work and hits its limit: the computer goes on taking tasks with ~/.claude, and the one with the
// most room does not send them back to the account at its limit.
func TestALimitReachedWithTheAccountTheTasksLeftIsThatAccounts(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Tools.Pause = func() plan.Limits { return plan.Limits{FiveHour: 0.9, SevenDay: 0.9} }
	desk := k.worker("workstation", 1)
	desk.pollAccounts()
	desk.tell("~/.claude-work", signedIn("~/.claude-work", "work@example.com", used(0.85, 48*time.Hour)),
		signedIn("~/.claude", "me@example.com", used(0.30, 20*time.Hour)))
	if code, body := k.do("POST", "/api/machines/accounts", `{"name":"workstation","tasks":"~/.claude"}`); code != http.StatusOK {
		t.Fatalf("moving the tasks: %d %s", code, body)
	}
	desk.pollAccounts()
	desk.tell("~/.claude", signedIn("~/.claude-work", "work@example.com", nil), signedIn("~/.claude", "me@example.com", nil))

	full, _ := json.Marshal(agent.Usage{Status: "rejected", Folder: "~/.claude-work",
		FiveHour: agent.Window{Utilization: 1, ResetsAt: time.Now().Add(2 * time.Hour), Status: "rejected"}})
	if code, body := desk.do("POST", "/api/worker/usage", string(full)); code != http.StatusOK {
		t.Fatalf("the usage of the round: %d %s", code, body)
	}
	if u, _, _ := k.s.Store.AccountUsage("work@example.com"); u.Status != "rejected" || u.SevenDay.Utilization != 0.85 {
		t.Errorf("the plan of the account the round ran with: %+v", u)
	}
	if u, _, _ := k.s.Store.AccountUsage("me@example.com"); u.Status != "allowed" || u.SevenDay.Utilization != 0.30 {
		t.Errorf("the account the tasks moved to took the limit of the other: %+v", u)
	}
	a, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "a", Machine: "workstation"})
	if body := desk.claim("workstation", 1, nil); !strings.Contains(body, a.ID) {
		t.Errorf("the workstation waits for the limit of the account its tasks left: %s", body)
	}
	if code, body := k.do("POST", "/api/machines/accounts", `{"name":"workstation","tasks":"auto"}`); code != http.StatusOK {
		t.Fatalf("choosing the one with the most room: %d %s", code, body)
	}
	if tasks, _ := desk.pollAccounts(); tasks == nil || *tasks != "~/.claude" {
		t.Errorf("the one with the most room sent the tasks to %v", tasks)
	}

	// A kamar worker of before says no folder: what it reports is of the account of its tasks.
	old, _ := json.Marshal(agent.Usage{Status: "allowed", FiveHour: agent.Window{Utilization: 0.5, ResetsAt: time.Now().Add(time.Hour)},
		SevenDay: agent.Window{Utilization: 0.35, ResetsAt: time.Now().Add(20 * time.Hour)}})
	desk.do("POST", "/api/worker/usage", string(old))
	if u, _, _ := k.s.Store.AccountUsage("me@example.com"); u.SevenDay.Utilization != 0.35 {
		t.Errorf("the usage of a worker of before: %+v", u)
	}
}
