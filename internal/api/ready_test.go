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
