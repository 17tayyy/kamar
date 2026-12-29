package remote

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/api"
	"github.com/17tayyy/kamar/internal/disk"
	"github.com/17tayyy/kamar/internal/proc"
	"github.com/17tayyy/kamar/internal/store"
)

// machineOf is the computer called name as Settings › Computers lists it.
func machineOf(t *testing.T, c Client, name string) map[string]any {
	t.Helper()
	var ms []map[string]any
	if code, err := c.do(context.Background(), http.MethodGet, "/api/machines", "", nil, &ms); err != nil || code != http.StatusOK {
		t.Fatalf("/api/machines: %d %v", code, err)
	}
	for _, m := range ms {
		if m["name"] == name {
			return m
		}
	}
	return nil
}

// A computer whose systemd cannot hold its tasks to a memory limit says so, and Settings › Computers shows why, with
// whom to fix it for.
func TestSettingsShowWhyAComputerCannotLimitItsTasksMemory(t *testing.T) {
	_, _, url, token := server(t)
	c := Client{Server: url, Token: token}
	problem := &proc.Problem{Kind: proc.ProblemManager, Detail: "no systemd user manager listens in /run/user/1000", User: "someone"}
	w := &Worker{Client: c, Machine: "desk", Slots: 1, Wait: 50 * time.Millisecond, ReadyEvery: -1, Say: func(string) {},
		Memory:      "10G",
		MemoryState: func() api.MemoryState { return api.MemoryState{Limit: "10G", Problem: problem} }}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	defer func() {
		cancel()
		<-done
	}()
	var shown map[string]any
	waitFor(t, "the computer's memory in Settings", func() bool {
		m := machineOf(t, c, "desk")
		if m == nil || m["memory"] == nil {
			return false
		}
		shown = m["memory"].(map[string]any)
		return true
	})
	p, _ := shown["problem"].(map[string]any)
	if shown["limit"] != "10G" || p == nil || p["kind"] != proc.ProblemManager || p["user"] != "someone" || !strings.Contains(p["detail"].(string), "no systemd") {
		t.Errorf("Settings show the computer's memory as %v", shown)
	}
}

// The slots and the memory limit of a computer change from Settings while its kamar worker runs: it takes them the
// next time it asks for work, with no restart, and goes back to its own once Settings say nothing.
func TestAComputersSlotsAndMemoryChangeFromSettingsWithNoRestart(t *testing.T) {
	_, st, url, token := server(t)
	c := Client{Server: url, Token: token}
	var mu sync.Mutex
	var limits []string
	var said []string
	w := &Worker{Client: c, Machine: "desk", Slots: 2, Wait: 50 * time.Millisecond, ReadyEvery: -1,
		Say:    func(l string) { mu.Lock(); said = append(said, l); mu.Unlock() },
		Memory: "10G",
		Limit:  func(m string) { mu.Lock(); limits = append(limits, m); mu.Unlock() }}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	defer func() {
		cancel()
		<-done
	}()
	slots := func() float64 {
		m := machineOf(t, c, "desk")
		if m == nil {
			return -1
		}
		return m["slots"].(float64)
	}
	waitFor(t, "the computer with its own 2 slots", func() bool { return slots() == 2 })

	for _, bad := range []string{`{"name":"desk","slots":0,"memory":"4G"}`, `{"name":"desk","slots":3,"memory":"lots"}`,
		`{"name":"desk","slots":3,"memory":"100M"}`, `{"name":"nobody","slots":3,"memory":"4G"}`} {
		if code, _ := c.do(context.Background(), http.MethodPost, "/api/machines/settings", "application/json", []byte(bad), nil); code == http.StatusOK {
			t.Errorf("Settings took %s", bad)
		}
	}
	var saved map[string]any
	if code, err := c.do(context.Background(), http.MethodPost, "/api/machines/settings", "application/json",
		[]byte(`{"name":"desk","slots":5,"memory":" 6g "}`), &saved); err != nil || code != http.StatusOK {
		t.Fatalf("saving the computer's settings: %d %v", code, err)
	}
	if saved["slots"] != 5.0 || saved["memory"] != "6G" {
		t.Errorf("saved %v", saved)
	}
	waitFor(t, "the computer running 5 tasks at once", func() bool { return slots() == 5 })
	waitFor(t, "the computer's tasks held to 6G", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return slices.Equal(limits, []string{"6G"})
	})
	if m := machineOf(t, c, "desk"); m["settings"] == nil || m["settings"].(map[string]any)["memory"] != "6G" {
		t.Errorf("Settings show %v", m["settings"])
	}

	// No limit at all, from Settings, though worker.yaml says 10G.
	if code, err := c.do(context.Background(), http.MethodPost, "/api/machines/settings", "application/json",
		[]byte(`{"name":"desk","slots":5,"memory":""}`), nil); err != nil || code != http.StatusOK {
		t.Fatalf("saving no limit: %d %v", code, err)
	}
	waitFor(t, "the computer's tasks with no limit", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return slices.Equal(limits, []string{"6G", ""})
	})
	if ms, ok, err := st.MachineSettingsOf("desk"); err != nil || !ok || ms.Slots != 5 || ms.Memory != "" {
		t.Errorf("the store keeps %+v, %v, %v", ms, ok, err)
	}

	// Back to what its worker.yaml says: 2 at once and 10G.
	if code, err := c.do(context.Background(), http.MethodPost, "/api/machines/settings/forget", "application/json",
		[]byte(`{"name":"desk"}`), nil); err != nil || code != http.StatusOK {
		t.Fatalf("forgetting the computer's settings: %d %v", code, err)
	}
	waitFor(t, "the computer back to its own 2 slots", func() bool { return slots() == 2 })
	waitFor(t, "the computer's tasks back to its own 10G", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return slices.Equal(limits, []string{"6G", "", "10G"})
	})
	if m := machineOf(t, c, "desk"); m["settings"] != nil {
		t.Errorf("Settings still say %v", m["settings"])
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.ContainsFunc(said, func(l string) bool { return strings.Contains(l, "up to 5 at once, as kamar's Settings say") }) {
		t.Errorf("the worker did not say it runs 5 at once: %q", said)
	}
}

func TestTheWorkerGoesBackToItsOwnSettingsWhenSettingsSayNothing(t *testing.T) {
	var limits []string
	w := &Worker{Slots: 2, Say: func(string) {}, Limit: func(m string) { limits = append(limits, m) }}
	own := settingsOf(2, "10G")
	set := w.settle(nil, own, own)
	if set != own || w.Slots != 2 || len(limits) != 0 {
		t.Errorf("with nothing from Settings: %+v, %d slots, limits %q", set, w.Slots, limits)
	}
	from := settingsOf(40, "4G")
	set = w.settle(&from, own, set)
	if w.Slots != 32 || set.Memory != "4G" || !slices.Equal(limits, []string{"4G"}) {
		t.Errorf("from Settings: %+v, %d slots, limits %q", set, w.Slots, limits)
	}
	set = w.settle(nil, own, set)
	if set != own || w.Slots != 2 || !slices.Equal(limits, []string{"4G", "10G"}) {
		t.Errorf("back to its own: %+v, %d slots, limits %q", set, w.Slots, limits)
	}
}

// What Settings say nothing of goes by its own file, whatever the server fills it with: it may be what was forgotten.
func TestTheWorkerGoesByItsOwnFileInWhatSettingsDoNotSay(t *testing.T) {
	var limits []string
	w := &Worker{Slots: 5, Say: func(string) {}, Limit: func(m string) { limits = append(limits, m) }}
	own, forgotten := settingsOf(1, "10G"), settingsOf(5, "6G")
	set := w.settle(&store.MachineSettings{Slots: 3, Memory: "6G", OwnMemory: true}, own, forgotten)
	if w.Slots != 3 || set != settingsOf(3, "10G") || !slices.Equal(limits, []string{"10G"}) {
		t.Errorf("with only the slots set: %+v, %d slots, limits %q", set, w.Slots, limits)
	}
	set = w.settle(&store.MachineSettings{Slots: 3, Memory: "4G", OwnSlots: true}, own, set)
	if w.Slots != 1 || set != settingsOf(1, "4G") || !slices.Equal(limits, []string{"10G", "4G"}) {
		t.Errorf("with only the memory set: %+v, %d slots, limits %q", set, w.Slots, limits)
	}
}

// Going back to its own file and setting only one of the two at once, before the computer asks again, brings back the
// other.
func TestAComputerForgottenAndSetAgainAtOnceGoesBackInTheRest(t *testing.T) {
	_, st, url, token := server(t)
	c := Client{Server: url, Token: token}
	var mu sync.Mutex
	limit := "10G"
	w := &Worker{Client: c, Machine: "desk", Slots: 1, Wait: 50 * time.Millisecond, ReadyEvery: -1, Say: func(string) {}, Memory: "10G",
		Limit:       func(m string) { mu.Lock(); limit = m; mu.Unlock() },
		MemoryState: func() api.MemoryState { mu.Lock(); defer mu.Unlock(); return api.MemoryState{Limit: limit} }}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	defer func() {
		cancel()
		<-done
	}()
	runs := func(slots float64, memory string) func() bool {
		return func() bool {
			m := machineOf(t, c, "desk")
			if m == nil || m["slots"] != slots || m["going_back"] != nil {
				return false
			}
			held, _ := m["memory"].(map[string]any)
			return held["limit"] == memory
		}
	}
	waitFor(t, "the computer by its own file", runs(1, "10G"))
	five, six, three := 5, "6G", 3
	if err := st.ChangeMachineSettings("desk", &five, &six); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the computer as Settings say", runs(5, "6G"))
	// The worker says its memory as it asks, so that it does not ask while this is held, once the one it was at ends.
	mu.Lock()
	time.Sleep(200 * time.Millisecond)
	forgot, set := st.ForgetMachineSettings("desk"), st.ChangeMachineSettings("desk", &three, nil)
	mu.Unlock()
	if forgot != nil || set != nil {
		t.Fatal(forgot, set)
	}
	waitFor(t, "3 at once with the memory of its own file", runs(3, "10G"))
}

func settingsOf(slots int, memory string) store.MachineSettings {
	return store.MachineSettings{Slots: slots, Memory: memory}
}

func TestAComputerSaysItsDiskAsItAsksForWork(t *testing.T) {
	_, _, url, token := server(t)
	c := Client{Server: url, Token: token}
	w := &Worker{Client: c, Machine: "desk", Slots: 1, Wait: 50 * time.Millisecond, ReadyEvery: -1, Say: func(string) {},
		Disk: func() *disk.Space { return &disk.Space{Total: 147 << 30, Free: 12 << 30} }}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	defer func() {
		cancel()
		<-done
	}()
	var shown map[string]any
	waitFor(t, "the computer's disk in Settings", func() bool {
		if m := machineOf(t, c, "desk"); m != nil {
			shown, _ = m["disk"].(map[string]any)
		}
		return shown != nil
	})
	if shown["total"] != float64(147<<30) || shown["free"] != float64(12<<30) || shown["low"] != true {
		t.Errorf("Settings show the computer's disk as %v", shown)
	}
}
