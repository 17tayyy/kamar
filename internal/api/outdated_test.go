package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
)

// testClock is a clock tests move by hand.
type testClock struct {
	mu sync.Mutex
	at time.Time
}

func (c *testClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *testClock) add(d time.Duration) {
	c.mu.Lock()
	c.at = c.at.Add(d)
	c.mu.Unlock()
}

// outdatedDesk is kamar's server at v2 with a clock of the test's and a computer, desk, whose token it gives.
func outdatedDesk(t *testing.T, hold string) (*kit, *testClock, string) {
	t.Helper()
	k := setup(t)
	k.s.Version = "v2"
	clock := &testClock{at: time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)}
	k.s.Now = clock.now
	k.s.Config.Update(func(c *config.Config) error { c.Update.MachineHold = hold; return nil })
	_, token, err := k.s.Store.AddDevice("desk (worker)")
	if err != nil {
		t.Fatal(err)
	}
	return k, clock, token
}

type claimAnswer struct {
	Tasks []struct {
		Task store.Task `json:"task"`
	} `json:"tasks"`
	Stop      []string `json:"stop"`
	Updating  bool     `json:"updating"`
	Platforms []string `json:"platforms"`
}

func (k *kit) claim(token, body string) claimAnswer {
	k.t.Helper()
	app := k.token
	k.token = token
	defer func() { k.token = app }()
	code, out := k.do("POST", "/api/worker/claim", body)
	if code != 200 {
		k.t.Fatalf("claim %s: %d %s", body, code, out)
	}
	var a claimAnswer
	if err := json.Unmarshal([]byte(out), &a); err != nil {
		k.t.Fatal(err)
	}
	return a
}

func deskAsks(version string, slots int, updates bool, running ...string) string {
	r, _ := json.Marshal(running)
	if running == nil {
		r = []byte("[]")
	}
	return fmt.Sprintf(`{"machine":"desk","version":%q,"platform":%q,"slots":%d,"capacity":%d,"updates":%t,"running":%s}`,
		version, platform, slots, slots, updates, r)
}

func TestAnOutdatedComputerGetsNoTaskOnItsFirstClaim(t *testing.T) {
	k, _, token := outdatedDesk(t, "")
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Waits", Machine: "desk"})
	got := k.claim(token, deskAsks("v1", 2, true))
	if len(got.Tasks) != 0 || !got.Updating {
		t.Fatalf("the first claim of a computer at v1 brought %d tasks, updating %v", len(got.Tasks), got.Updating)
	}
	if got, _ := k.s.Store.Get(task.ID); got.State != store.Queued {
		t.Errorf("the task is %s", got.State)
	}
	ms, _ := k.s.Store.Machines()
	if len(ms) != 1 || ms[0].Slots != 2 || !ms[0].Updating {
		t.Errorf("machines = %+v", ms)
	}
	// Once at the server's version, it gets its task and is no longer updating.
	got = k.claim(token, deskAsks("v2", 2, true))
	if len(got.Tasks) != 1 || got.Tasks[0].Task.ID != task.ID || got.Updating {
		t.Fatalf("at v2 the computer got %+v", got)
	}
	if ms, _ := k.s.Store.Machines(); ms[0].Updating {
		t.Errorf("updated, the computer is still updating: %+v", ms)
	}
	// A computer that does not update itself, as one of an older kamar, a dev build or another system, gets its tasks.
	for _, ask := range []string{
		deskAsks("v1", 2, false, task.ID),
		`{"machine":"desk","version":"v1","slots":2,"running":["` + task.ID + `"]}`,
		strings.Replace(deskAsks("v1", 2, true, task.ID), platform, "plan9/mips", 1),
	} {
		other, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Other", Machine: "desk"})
		got := k.claim(token, ask)
		if got.Updating || len(got.Tasks) != 1 {
			t.Errorf("%s: updating %v, %d tasks", ask, got.Updating, len(got.Tasks))
		}
		k.s.Store.Finish(other.ID, store.Done, nil, "")
	}
}

func TestAnOutdatedComputerTakesTasksAgainPastTheHold(t *testing.T) {
	k, clock, token := outdatedDesk(t, "1h")
	first, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "First", Machine: "desk", Start: store.Auto})
	second, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Second", Machine: "desk", Start: store.Auto})
	if got := k.claim(token, deskAsks("v1", 2, true)); len(got.Tasks) != 0 || !got.Updating {
		t.Fatalf("within the hold: %+v", got)
	}
	// Its update failed, so it does not offer to update for a while: it takes a task meanwhile.
	got := k.claim(token, deskAsks("v1", 1, false))
	if len(got.Tasks) != 1 || got.Tasks[0].Task.ID != first.ID || got.Updating {
		t.Fatalf("with its update failed the computer got %+v", got)
	}
	// It would update again, with a task running: within the hold it gets no more.
	clock.add(59 * time.Minute)
	if got := k.claim(token, deskAsks("v1", 2, true, first.ID)); len(got.Tasks) != 0 || !got.Updating {
		t.Fatalf("a minute before the hold ends the computer got %+v", got)
	}
	if got, _ := k.s.Store.Get(second.ID); got.State != store.Queued {
		t.Fatalf("the second task is %s", got.State)
	}
	// Past the hold it takes tasks again, while busy.
	clock.add(2 * time.Minute)
	got = k.claim(token, deskAsks("v1", 2, true, first.ID))
	if len(got.Tasks) != 1 || got.Tasks[0].Task.ID != second.ID || got.Updating {
		t.Fatalf("past the hold the computer got %+v", got)
	}
	// Once free, past the hold too, it gets none, for it to update then.
	k.s.Store.Finish(first.ID, store.Done, nil, "")
	k.s.Store.Finish(second.ID, store.Done, nil, "")
	third, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Third", Machine: "desk"})
	if got := k.claim(token, deskAsks("v1", 2, true)); len(got.Tasks) != 0 || !got.Updating {
		t.Fatalf("free past the hold the computer got %+v", got)
	}
	if got, _ := k.s.Store.Get(third.ID); got.State != store.Queued {
		t.Errorf("the third task is %s", got.State)
	}
	// A new kamar of its own, older than the server's still, starts a new hold.
	if got := k.claim(token, deskAsks("v1.5", 2, false)); len(got.Tasks) != 1 || got.Tasks[0].Task.ID != third.ID {
		t.Fatalf("with its update failed the computer got %+v", got)
	}
	k.s.Store.Add(store.Task{Source: "/code/api", Text: "Fourth", Machine: "desk"})
	if got := k.claim(token, deskAsks("v1.5", 2, true, third.ID)); len(got.Tasks) != 0 || !got.Updating {
		t.Errorf("at another old version the computer got %+v", got)
	}
}

// mcpCall calls a tool of kamar's through the server, as a Claude Code session does, and returns its text and whether
// it failed.
func (k *kit) mcpCall(name, args string) (string, bool) {
	k.t.Helper()
	_, body := k.do("POST", "/api/mcp", fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, name, args))
	var a struct {
		Result struct {
			Content []struct{ Text string }
			IsError bool
		}
	}
	if err := json.Unmarshal([]byte(body), &a); err != nil || len(a.Result.Content) != 1 {
		k.t.Fatalf("%s: %s", name, body)
	}
	return a.Result.Content[0].Text, a.Result.IsError
}

func TestTasksForAComputerThatDrainsWaitInItsQueue(t *testing.T) {
	k, _, token := outdatedDesk(t, "")
	k.s.Version = ""
	k.pair()
	// The desktop app has the worker drain before it updates kamar: it offers no slots, of the 3 it has.
	got := k.claim(token, `{"machine":"desk","version":"v1","slots":0,"capacity":3,"draining":true,"running":[]}`)
	if !got.Updating || len(got.Tasks) != 0 {
		t.Fatalf("draining: %+v", got)
	}
	_, body := k.do("GET", "/api/machines", "")
	var ms []machineView
	json.Unmarshal([]byte(body), &ms)
	if len(ms) != 1 || ms[0].Slots != 3 || !ms[0].Updating || !ms[0].Worker {
		t.Fatalf("machines = %s", body)
	}

	text, failed := k.mcpCall("add_task", `{"repo":"api","task":"Add a pager","machine":"desk","start":true}`)
	var added struct{ ID, State, Note string }
	json.Unmarshal([]byte(text), &added)
	if failed || added.State != string(store.Queued) || !strings.Contains(added.Note, "desk is updating kamar") {
		t.Fatalf("add_task for the draining desk: %s", text)
	}
	if task, _ := k.s.Store.Get(added.ID); task.Machine != "desk" {
		t.Errorf("the task added is for %q", task.Machine)
	}
	later, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Later", State: store.Backlog})
	text, failed = k.mcpCall("start_task", fmt.Sprintf(`{"id":%q,"machine":"desk"}`, later.ID))
	var started struct{ State, Machine, Note string }
	json.Unmarshal([]byte(text), &started)
	if failed || started.State != string(store.Queued) || started.Machine != "desk" || !strings.Contains(started.Note, "desk is updating kamar") {
		t.Fatalf("start_task on the draining desk: %s", text)
	}
	if got := k.claim(token, `{"machine":"desk","version":"v1","slots":0,"capacity":3,"draining":true,"running":[]}`); len(got.Tasks) != 0 {
		t.Errorf("the draining desk got %d tasks", len(got.Tasks))
	}
	if _, err := k.s.placeChat("desk"); err == nil || !strings.Contains(err.Error(), "updating kamar") {
		t.Errorf("a conversation on the draining desk: %v", err)
	}

	// Back with its slots, it is no longer updating, and its tasks start there, one with each answer.
	got = k.claim(token, `{"machine":"desk","version":"v1","slots":3,"capacity":3,"running":[]}`)
	if got.Updating || len(got.Tasks) != 1 {
		t.Fatalf("back, the desk got %+v", got)
	}
	first := got.Tasks[0].Task.ID
	got = k.claim(token, fmt.Sprintf(`{"machine":"desk","version":"v1","slots":3,"capacity":3,"running":[%q]}`, first))
	if got.Updating || len(got.Tasks) != 1 || got.Tasks[0].Task.ID == first {
		t.Errorf("running one, the desk got %+v", got)
	}
	text, _ = k.mcpCall("add_task", `{"repo":"api","task":"Another","machine":"desk","start":true}`)
	if strings.Contains(text, "updating") {
		t.Errorf("add_task once the desk is back: %s", text)
	}
}

func TestAComputerOnlyForSessionsTakesNoTasks(t *testing.T) {
	k := setup(t)
	k.pair()
	d, _, err := k.s.Store.AddDevice("laptop (worker)")
	if err != nil {
		t.Fatal(err)
	}
	if err := k.s.Store.SetMachine(d.ID, "laptop", 0); err != nil {
		t.Fatal(err)
	}
	later, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Later", State: store.Backlog})
	for name, args := range map[string]string{
		"start_task": fmt.Sprintf(`{"id":%q,"machine":"laptop"}`, later.ID),
		"add_task":   `{"repo":"api","task":"Add a pager","machine":"laptop","start":true}`,
	} {
		text, failed := k.mcpCall(name, args)
		if !failed || text != "laptop takes no tasks: it is connected for Claude Code's sessions, and runs no kamar worker" {
			t.Errorf("%s on a computer only for sessions: %v %s", name, failed, text)
		}
	}
	_, body := k.do("GET", "/api/machines", "")
	var ms []machineView
	json.Unmarshal([]byte(body), &ms)
	if len(ms) != 1 || ms[0].Worker || ms[0].Updating {
		t.Errorf("machines = %s", body)
	}
	if _, err := k.s.placeChat("laptop"); err == nil || !strings.Contains(err.Error(), "runs no kamar worker") {
		t.Errorf("a conversation on the laptop: %v", err)
	}
}

func TestAFreeOutdatedComputerIsToldAtOnce(t *testing.T) {
	k, _, token := outdatedDesk(t, "")
	start := time.Now()
	got := k.claim(token, strings.Replace(deskAsks("v1", 2, true), `"running"`, `"wait":25,"running"`, 1))
	if !got.Updating || time.Since(start) > 5*time.Second {
		t.Errorf("a free outdated computer waited %s for its answer, updating %v", time.Since(start), got.Updating)
	}
}
