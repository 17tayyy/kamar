package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/store"
)

func (k *kit) computer(name string, slots int) store.Device {
	k.t.Helper()
	d, _, err := k.s.Store.AddDevice(name + " (worker)")
	if err != nil {
		k.t.Fatal(err)
	}
	if err := k.s.Store.SetMachine(d.ID, name, slots); err != nil {
		k.t.Fatal(err)
	}
	return d
}

func (v computersView) called(name string) computerView {
	for _, m := range v.Machines {
		if m.Name == name {
			return m
		}
	}
	return computerView{}
}

func (k *kit) post(path, body string) {
	k.t.Helper()
	if code, said := k.do("POST", path, body); code != http.StatusOK {
		k.t.Fatalf("%s with %s: %d %s", path, body, code, said)
	}
}

func TestTheWindowHasTheServerAndEachComputerWithWhatItIsDoing(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Slots = 4
	k.s.Memory = func() MemoryState { return MemoryState{Limit: "8G"} }
	desk := k.computer("desk", 2)
	sessions := k.computer("laptop", 0)
	for _, machine := range []string{"desk", "desk", ""} {
		if _, err := k.s.Store.Add(store.Task{Source: "/code/api", Text: "# Fix the cart\n\nIt loses things.", Machine: machine}); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := k.s.Store.ClaimFor("desk", "w"); err != nil {
		t.Fatal(err)
	}
	v, _ := k.window()
	c := v.Computers
	if c.Server.Slots != 4 || c.Server.Waiting != 1 || c.Server.Memory.Limit != "8G" || c.Server.Doing == nil {
		t.Errorf("the server = %+v", c.Server)
	}
	d := c.called("desk")
	if d.Device != desk.ID || d.Running != 1 || d.Waiting != 1 || len(d.Doing) != 1 || d.Doing[0].Task != "Fix the cart" {
		t.Errorf("desk = %+v", d)
	}
	// One connected only for the user's sessions is there, and takes no tasks.
	if l := c.called("laptop"); l.Device != sessions.ID || l.Slots != 0 || l.Doing == nil {
		t.Errorf("laptop = %+v", l)
	}
	if len(c.Places) != 2 {
		t.Errorf("the places = %+v", c.Places)
	}
}

func TestTheSlotsAndTheMemoryOfAComputerAreChangedApart(t *testing.T) {
	k := setup(t)
	k.pair()
	desk := k.computer("desk", 2)
	if _, err := k.s.Store.SetMachineMemory(desk.ID, `{"limit":"10G"}`); err != nil {
		t.Fatal(err)
	}
	set := func() *store.MachineSettings { v, _ := k.window(); return v.Computers.called("desk").Settings }
	if set() != nil {
		t.Fatalf("with nothing changed: %+v", set())
	}
	// Changing only how many at once leaves the memory as its file says, and says so.
	k.post("/api/machines/settings", `{"name":"desk","slots":5}`)
	if got := set(); got == nil || *got != (store.MachineSettings{Slots: 5, Memory: "10G", OwnMemory: true}) {
		t.Errorf("with only the slots: %+v", got)
	}
	k.post("/api/machines/settings", `{"name":"desk","memory":"6g"}`)
	if got := set(); got == nil || *got != (store.MachineSettings{Slots: 5, Memory: "6G"}) {
		t.Errorf("then the memory: %+v", got)
	}
	k.post("/api/machines/settings", `{"name":"desk","slots":3}`)
	if got := set(); got == nil || *got != (store.MachineSettings{Slots: 3, Memory: "6G"}) {
		t.Errorf("then the slots again: %+v", got)
	}
	// Empty is no limit, and not nothing said.
	k.post("/api/machines/settings", `{"name":"desk","memory":""}`)
	if got := set(); got == nil || *got != (store.MachineSettings{Slots: 3}) {
		t.Errorf("with no limit: %+v", got)
	}
	k.post("/api/machines/settings/forget", `{"name":"desk"}`)
	if set() != nil {
		t.Errorf("once forgotten: %+v", set())
	}
	k.post("/api/machines/settings", `{"name":"desk","memory":"4G"}`)
	if got := set(); got == nil || *got != (store.MachineSettings{Slots: 2, Memory: "4G", OwnSlots: true}) {
		t.Errorf("with only the memory: %+v", got)
	}
	for _, bad := range []string{`{"name":"desk"}`, `{"name":"desk","slots":33}`, `{"name":"desk","memory":"100M"}`} {
		if code, _ := k.do("POST", "/api/machines/settings", bad); code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, code)
		}
	}
}

func TestTwoChangesOfTheOrderAndOfTheRepositoriesAreBothKept(t *testing.T) {
	k := setup(t)
	k.pair()
	k.computer("attic", 1)
	k.computer("desk", 2)
	order := func() (names []string) {
		v, _ := k.window()
		for _, p := range v.Computers.Places {
			names = append(names, p.Name)
		}
		return names
	}
	if got := order(); !slices.Equal(got, []string{"attic", "desk", "server"}) {
		t.Fatalf("as it comes: %v", got)
	}
	k.post("/api/machines/order", `{"move":"server","by":-1}`)
	k.post("/api/machines/order", `{"move":"server","by":-1}`)
	k.post("/api/machines/order", `{"move":"attic","by":1}`)
	if got := order(); !slices.Equal(got, []string{"server", "desk", "attic"}) {
		t.Errorf("after three moves: %v", got)
	}
	if code, _ := k.do("POST", "/api/machines/order", `{"move":"nobody","by":1}`); code != http.StatusNotFound {
		t.Errorf("moving one that is not there: %d", code)
	}

	v, _ := k.window()
	var sources []string
	for _, p := range v.Projects.Projects {
		for _, r := range p.Repos {
			sources = append(sources, r.Source)
		}
	}
	if len(sources) < 1 {
		t.Fatal("no repository to choose")
	}
	place := func(name string) placeView {
		v, _ := k.window()
		return v.Computers.Places[slices.IndexFunc(v.Computers.Places, func(p placeView) bool { return p.Name == name })]
	}
	// Nobody said it: a computer takes every one, and the server none of the others'.
	if p := place("desk"); p.Repos != nil || !p.Any {
		t.Errorf("desk as it comes: %+v", p)
	}
	if p := place("server"); p.Repos != nil || p.Any {
		t.Errorf("the server as it comes: %+v", p)
	}
	one, _ := json.Marshal(sources[:1])
	k.post("/api/machines/repos", `{"name":"desk","drop":`+string(one)+`}`)
	if p := place("desk"); p.Repos == nil || len(p.Repos) != len(sources)-1 {
		t.Errorf("without one: %+v", p)
	}
	k.post("/api/machines/repos", `{"name":"desk","add":`+string(one)+`}`)
	k.post("/api/machines/repos", `{"name":"server","add":`+string(one)+`}`)
	if p := place("desk"); len(p.Repos) != len(sources) {
		t.Errorf("with it again: %+v", p)
	}
	if p := place("server"); !slices.Equal(p.Repos, sources[:1]) || !p.Any {
		t.Errorf("the server with one: %+v", p)
	}
	if code, _ := k.do("POST", "/api/machines/repos", `{"name":"desk","add":["/code/nothing"]}`); code != http.StatusBadRequest {
		t.Errorf("adding one kamar has not: %d", code)
	}
}

func TestTheWindowFollowsASignInUntilItEnds(t *testing.T) {
	k := setup(t)
	k.pair()
	login := func() *account.Login { v, _ := k.window(); return v.Computers.Server.Accounts.Login }
	for _, stage := range []string{account.Opening, account.Waiting, account.Checking, account.Failed} {
		k.s.setAddLogin("", &account.Login{Stage: stage, Error: map[string]string{account.Failed: "the code is not right"}[stage], At: time.Now()})
		if l := login(); l == nil || l.Stage != stage || (stage == account.Failed) != strings.Contains(l.Error, "code") {
			t.Errorf("at %s: %+v", stage, l)
		}
	}
	k.s.setAddLogin("", &account.Login{Stage: account.Done, At: time.Now()})
	if l := login(); l != nil {
		t.Errorf("once done: %+v", l)
	}
	k.s.setAddLogin("", &account.Login{Stage: account.Waiting, At: time.Now().Add(-account.LoginLife - 2*time.Minute)})
	if l := login(); l != nil {
		t.Errorf("one nobody finished: %+v", l)
	}
}
