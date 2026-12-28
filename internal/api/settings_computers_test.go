package api

import (
	"encoding/json"
	"fmt"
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

// A computer goes back to its own file even when one of the two is set again before it asks for work: it is told that
// first, also one whose kamar is of before own_memory and takes the two it is given. What it ran with until then is not
// given as its own.
func TestAComputerGoesBackToItsOwnFileBeforeWhatIsSetAgain(t *testing.T) {
	k := setup(t)
	k.pair()
	_, token, err := k.s.Store.AddDevice("desk (worker)")
	if err != nil {
		t.Fatal(err)
	}
	asks := func(slots int, memory string) (got struct {
		Settings *store.MachineSettings `json:"settings"`
	}) {
		t.Helper()
		app := k.token
		k.token = token
		defer func() { k.token = app }()
		code, said := k.do("POST", "/api/worker/claim", fmt.Sprintf(`{"machine":"desk","slots":%d,"memory":{"limit":%q}}`, slots, memory))
		if err := json.Unmarshal([]byte(said), &got); code != http.StatusOK || err != nil {
			t.Fatalf("asking for work: %d %s", code, said)
		}
		return got
	}
	desk := func() computerView { v, _ := k.window(); return v.Computers.called("desk") }
	asks(1, "10G")
	if desk().GoingBack {
		t.Error("it goes back with nothing forgotten")
	}
	k.post("/api/machines/settings/forget", `{"name":"desk"}`)
	if desk().GoingBack {
		t.Error("it goes back though Settings said nothing of it")
	}
	k.post("/api/machines/settings", `{"name":"desk","slots":5,"memory":"6G"}`)
	asks(1, "10G")
	asks(5, "6G")
	k.post("/api/machines/settings/forget", `{"name":"desk"}`)
	k.post("/api/machines/settings", `{"name":"desk","slots":3}`)
	if d := desk(); !d.GoingBack || d.Settings == nil || d.Settings.Slots != 3 || !d.Settings.OwnMemory {
		t.Errorf("before it asks: %+v, %+v", d.GoingBack, d.Settings)
	}
	if got := asks(5, "6G"); got.Settings != nil {
		t.Errorf("it is given %+v before it goes back", *got.Settings)
	}
	if !desk().GoingBack {
		t.Error("it went back before it said how it runs")
	}
	if got := asks(1, "10G"); got.Settings == nil || *got.Settings != (store.MachineSettings{Slots: 3, Memory: "10G", OwnMemory: true}) {
		t.Errorf("once it went back it is given %+v", got.Settings)
	}
	if d := desk(); d.GoingBack || d.Settings.Memory != "10G" {
		t.Errorf("once it said how it runs: %+v, %+v", d.GoingBack, d.Settings)
	}
	// The same with only the memory set again.
	k.post("/api/machines/settings/forget", `{"name":"desk"}`)
	k.post("/api/machines/settings", `{"name":"desk","memory":"4G"}`)
	asks(3, "10G")
	if got := asks(1, "10G"); got.Settings == nil || *got.Settings != (store.MachineSettings{Slots: 1, Memory: "4G", OwnSlots: true}) {
		t.Errorf("with only the memory it is given %+v", got.Settings)
	}
}

// What a computer does is said by the start of its first line, as on the board.
func TestWhatAComputerDoesIsSaidShort(t *testing.T) {
	k := setup(t)
	k.pair()
	k.computer("desk", 2)
	if _, err := k.s.Store.Add(store.Task{Source: "/code/api", Text: "# " + strings.Repeat("All in one paragraph. ", 40), Machine: "desk"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := k.s.Store.ClaimFor("desk", "w"); err != nil {
		t.Fatal(err)
	}
	v, _ := k.window()
	if d := v.Computers.called("desk").Doing; len(d) != 1 || !strings.HasPrefix(d[0].Task, "All in one") || len([]rune(d[0].Task)) > 121 {
		t.Errorf("it does %+v", d)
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
	well := func() *time.Time { v, _ := k.window(); return v.Computers.Server.Accounts.SignedInAt }
	for _, stage := range []string{account.Opening, account.Waiting, account.Checking, account.Failed} {
		k.s.setAddLogin("", &account.Login{Stage: stage, Error: map[string]string{account.Failed: "the code is not right"}[stage], At: time.Now()})
		if l := login(); l == nil || l.Stage != stage || (stage == account.Failed) != strings.Contains(l.Error, "code") {
			t.Errorf("at %s: %+v", stage, l)
		}
		if at := well(); at != nil {
			t.Errorf("at %s it says it signed in at %v", stage, at)
		}
	}
	ended := time.Now()
	k.s.setAddLogin("", &account.Login{Stage: account.Done, At: ended})
	if l, at := login(), well(); l != nil || at == nil || !at.Equal(ended) {
		t.Errorf("once done: %+v, signed in at %v", l, at)
	}
	k.s.setAddLogin("", &account.Login{Stage: account.Waiting, At: time.Now().Add(-account.LoginLife - 2*time.Minute)})
	if l := login(); l != nil {
		t.Errorf("one nobody finished: %+v", l)
	}
	// Cancelled, or lost as kamar started again.
	k.s.setAddLogin("", nil)
	if l, at := login(), well(); l != nil || at != nil {
		t.Errorf("with none: %+v, signed in at %v", l, at)
	}
}
