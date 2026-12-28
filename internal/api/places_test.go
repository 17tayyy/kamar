package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/store"
)

func TestTheAppsChangeWhatEachComputerTakesAndTheirOrder(t *testing.T) {
	k := setup(t)
	k.pair()
	st := k.s.Store
	for _, name := range []string{"desk", "laptop"} {
		d, _, err := st.AddDevice(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.SetMachine(d.ID, name, 1); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(method, path, body string, out any) int {
		t.Helper()
		code, got := k.do(method, path, body)
		if out != nil && code == http.StatusOK {
			if err := json.Unmarshal([]byte(got), out); err != nil {
				t.Fatalf("%s: %v in %s", path, err, got)
			}
		}
		return code
	}
	var places []placeView
	// Decoding over the places of before would keep what null says is gone.
	reset := func(p *[]placeView) *[]placeView { *p = nil; return p }
	if code := ask("GET", "/api/machines/places", "", reset(&places)); code != http.StatusOK || len(places) != 3 ||
		places[0].Name != "desk" || places[2].Name != "server" || places[2].Any || places[0].Repos != nil {
		t.Fatalf("as they come = %d %+v", code, places)
	}
	if code := ask("POST", "/api/machines/order", `{"names":["laptop","server","desk"]}`, reset(&places)); code != http.StatusOK ||
		places[0].Name != "laptop" || places[1].Name != "server" {
		t.Errorf("in another order = %d %+v", code, places)
	}
	if err := st.SetFlag(store.StaysWorker("laptop"), "v1.40.0"); err != nil {
		t.Fatal(err)
	}
	if code := ask("GET", "/api/machines/places", "", reset(&places)); code != http.StatusOK || !places[0].Stays || places[1].Stays || places[2].Stays {
		t.Errorf("with an old kamar on laptop = %d %+v", code, places)
	}
	if code := ask("POST", "/api/machines/repos", `{"name":"laptop","repos":["/code/api"]}`, reset(&places)); code != http.StatusOK ||
		!slices.Equal(places[0].Repos, []string{"/code/api"}) || len(places[0].Names) != 1 {
		t.Errorf("with a repository = %d %+v", code, places)
	}
	if code := ask("POST", "/api/machines/repos", `{"name":"laptop","repos":null}`, reset(&places)); code != http.StatusOK || places[0].Repos != nil {
		t.Errorf("with every one again = %d %+v", code, places)
	}
	for body, want := range map[string]bool{`{"name":"server","repos":null,"any":true}`: true, `{"name":"server","repos":null}`: false} {
		if code := ask("POST", "/api/machines/repos", body, reset(&places)); code != http.StatusOK || places[1].Repos != nil || places[1].Any != want {
			t.Errorf("the server with %s = %d %+v", body, code, places)
		}
	}
	for path, body := range map[string]string{
		"/api/machines/order": `{"names":["desk","desk"]}`,
		"/api/machines/repos": `{"name":"desk","repos":["/src/unknown"]}`,
	} {
		if code := ask("POST", path, body, nil); code < 400 {
			t.Errorf("%s %s = %d", path, body, code)
		}
	}

	task, _ := st.Add(store.Task{Source: "/code/api", Text: "One", Machine: "desk"})
	if code := ask("POST", "/api/tasks/"+task.ID+"/machine", `{"machine":"any"}`, nil); code != http.StatusOK {
		t.Errorf("changing a task's computer = %d", code)
	}
	if got, _ := st.Get(task.ID); got.Machine != store.AnyMachine {
		t.Errorf("it is on %q", got.Machine)
	}
	for _, name := range []string{"any", "Server"} {
		if err := checkMachineName(name); err == nil || !strings.Contains(err.Error(), "cannot be called") {
			t.Errorf("a computer called %s: %v", name, err)
		}
	}
}

func TestTheAppPausesAComputerAndTheListSaysSo(t *testing.T) {
	k := setup(t)
	k.pair()
	st := k.s.Store
	for _, name := range []string{"desk", "laptop"} {
		d, _, err := st.AddDevice(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.SetMachine(d.ID, name, 1); err != nil {
			t.Fatal(err)
		}
	}
	list := func() map[string]*store.MachinePause {
		t.Helper()
		code, got := k.do("GET", "/api/machines", "")
		var ms []machineView
		if err := json.Unmarshal([]byte(got), &ms); err != nil || code != http.StatusOK {
			t.Fatalf("the computers = %d %s", code, got)
		}
		out := map[string]*store.MachinePause{}
		for _, m := range ms {
			out[m.Name] = m.Paused
		}
		return out
	}
	if code, got := k.do("POST", "/api/machines/pause", `{"machine":"desk","stop":true,"for":"1h"}`); code != http.StatusOK {
		t.Fatalf("pausing = %d %s", code, got)
	}
	if ms := list(); ms["desk"] == nil || !ms["desk"].Stop || ms["desk"].Until.IsZero() || ms["laptop"] != nil {
		t.Errorf("paused, the computers say %+v", ms)
	}
	if code, got := k.do("POST", "/api/machines/resume", `{"machine":"desk"}`); code != http.StatusOK {
		t.Fatalf("resuming = %d %s", code, got)
	}
	if ms := list(); ms["desk"] != nil {
		t.Errorf("resumed, the desk says %+v", ms["desk"])
	}
}

// Nothing is written as the time of a pause is over, and the apps hear of it all the same.
func TestTheAppsHearThatAPauseEndedByItself(t *testing.T) {
	k := setup(t)
	k.pair()
	d, _, err := k.s.Store.AddDevice("desk")
	if err != nil {
		t.Fatal(err)
	}
	if err := k.s.Store.SetMachine(d.ID, "desk", 1); err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(1500 * time.Millisecond)
	if _, err := k.s.Store.PauseMachine("desk", store.MachinePause{Until: until}); err != nil {
		t.Fatal(err)
	}
	next := k.openStream("/api/events")
	go k.s.watch(k.s.ctx, 20*time.Millisecond)
	next(func(e Event) bool { return e.Type == "changed" && !time.Now().Before(until) })
	if _, list := k.do("GET", "/api/machines", ""); strings.Contains(list, `"paused"`) {
		t.Errorf("the computers are %s", list)
	}
}
