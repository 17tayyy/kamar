package api

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
)

func TestAFreeComputerGetsTheRepositoriesToKeepAWorktreeReadyFor(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Config.Update(func(c *config.Config) error {
		c.Repos = append(c.Repos, config.Repo{Source: "/code/web", Setup: "npm ci", Deps: []string{"web/package-lock.json"}},
			config.Repo{Source: "/code/off", Setup: "uv sync", Ready: new(false)})
		c.Repos[0].Setup = "uv sync"
		return nil
	})
	claim := func(body string) []factory.ReadyRepo {
		t.Helper()
		code, out := k.do("POST", "/api/worker/claim", body)
		var c struct {
			Ready []factory.ReadyRepo `json:"ready"`
		}
		if err := json.Unmarshal([]byte(out), &c); code != 200 || err != nil {
			t.Fatalf("claim: %d %s", code, out)
		}
		return c.Ready
	}
	if got := claim(`{"machine":"desk","slots":1}`); got != nil {
		t.Errorf("a claim that did not ask got %+v", got)
	}
	if got := claim(`{"machine":"desk","slots":1,"running":["x"],"ready":true}`); got != nil {
		t.Errorf("a busy computer got %+v", got)
	}
	got := claim(`{"machine":"desk","slots":1,"ready":true}`)
	if len(got) != 2 || got[0].Source != "/code/api" || got[0].Setup != "uv sync" || !slices.Equal(got[0].Deps, config.DefaultDeps) ||
		got[1].Source != "/code/web" || !slices.Equal(got[1].Deps, []string{"web/package-lock.json"}) {
		t.Errorf("a free computer got %+v", got)
	}

	k.do("POST", "/api/settings/repos/update", `{"source":"/code/web","setup":"npm ci","ready":false}`)
	if got := claim(`{"machine":"desk","slots":1,"ready":true}`); len(got) != 1 || got[0].Source != "/code/api" {
		t.Errorf("after turning it off for /code/web: %+v", got)
	}
	yaml, _ := os.ReadFile(k.s.Config.Path())
	if !strings.Contains(string(yaml), "ready: false") {
		t.Errorf("kamar.yaml does not say it:\n%s", yaml)
	}
	code, body := k.do("POST", "/api/settings/repos/update", `{"source":"/code/web","setup":"npm ci","ready":true,"deps":[" package-lock.json ",""]}`)
	var v settingsView
	json.Unmarshal([]byte(body), &v)
	if r := k.s.Config.Get().Repos[1]; code != 200 || !r.KeepsReady() || r.Ready != nil || !slices.Equal(r.Deps, []string{"package-lock.json"}) {
		t.Errorf("turning it on again: %d %+v", code, r)
	}
	if !slices.Equal(v.Deps, config.DefaultDeps) {
		t.Errorf("the default dependency files: %v", v.Deps)
	}
	k.do("POST", "/api/settings/repos/update", `{"source":"/code/web","setup":"npm ci"}`)
	if r := k.s.Config.Get().Repos[1]; !slices.Equal(r.Deps, []string{"package-lock.json"}) || !r.KeepsReady() {
		t.Errorf("an update without them changed them: %+v", r)
	}
}

func TestHowOftenWorktreesAreKeptReadyIsASetting(t *testing.T) {
	k := setup(t)
	k.pair()
	every := func() (int, string) {
		t.Helper()
		_, body := k.do("GET", "/api/settings", "")
		var v settingsView
		json.Unmarshal([]byte(body), &v)
		_, out := k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`)
		var c Claimed
		json.Unmarshal([]byte(out), &c)
		return v.ReadyEvery, c.ReadyEvery.String()
	}
	if m, claim := every(); m != 5 || claim != "5m0s" {
		t.Errorf("by default: %d minutes, a computer is told %s", m, claim)
	}
	if code, body := k.do("POST", "/api/settings", `{"ready_every":10}`); code != 200 {
		t.Fatalf("setting it: %d %s", code, body)
	}
	if m, claim := every(); m != 10 || claim != "10m0s" {
		t.Errorf("after setting it: %d minutes, a computer is told %s", m, claim)
	}
	yaml, _ := os.ReadFile(k.s.Config.Path())
	if !strings.Contains(string(yaml), "ready_every: 10m") {
		t.Errorf("kamar.yaml does not say it:\n%s", yaml)
	}
	if code, _ := k.do("POST", "/api/settings", `{"ready_every":0}`); code != 400 {
		t.Errorf("0 minutes was taken: %d", code)
	}
	k.do("POST", "/api/settings", `{"ready_every":5}`)
	if yaml, _ := os.ReadFile(k.s.Config.Path()); strings.Contains(string(yaml), "ready_every") {
		t.Errorf("the default is written down:\n%s", yaml)
	}
}
