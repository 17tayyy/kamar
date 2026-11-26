package api

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/upgrade"
)

func TestTheUserHoldsTheNextReleaseFromTheApp(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Config.Update(func(c *config.Config) error {
		c.Repos = []config.Repo{{Source: "https://github.com/acme/api", Base: "main"}}
		return nil
	})
	if code, body := k.do("POST", "/api/next/acme/api/take", "{}"); code != http.StatusOK || !strings.Contains(body, `"user":true`) {
		t.Fatalf("taking it: %d %s", code, body)
	}
	_, body := k.do("POST", "/api/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"take_release","arguments":{"repo":"acme/api"}}}`,
		mcp.SessionHeader, "s-1")
	if !strings.Contains(body, `"isError":true`) || !strings.Contains(body, "held by the user, from kamar's app on test since") {
		t.Errorf("a session took it: %s", body)
	}
	if code, body := k.do("GET", "/api/next/acme/api", ""); code != http.StatusOK || !strings.Contains(body, `"you":true`) {
		t.Errorf("the page: %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/next/acme/api/check", `{"item":"pull:1"}`); code != http.StatusBadRequest {
		t.Errorf("checking an unknown item: %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/next/acme/api/drop", "{}"); code != http.StatusOK || !strings.Contains(body, `"let_go":true`) {
		t.Errorf("letting it go: %d %s", code, body)
	}
}

func TestTheNextReleaseOfARepositoryThatShipsOnMergeAndOfOneWithTags(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Config.Update(func(c *config.Config) error {
		c.Repos = []config.Repo{{Source: "https://github.com/acme/api", Base: "main"}, {Source: "https://github.com/17tayyy/kamar", Base: "main"}}
		return nil
	})
	k.s.Tools.Version = "abc1234"
	installed := time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)
	k.s.Tools.Update = func() upgrade.Status { return upgrade.Status{Installed: "abc1234", InstalledAt: &installed} }
	merged := time.Now().Add(-time.Hour)
	for _, repo := range []string{"acme/api", "17tayyy/kamar"} {
		k.s.Store.SavePull(store.Pull{Repo: repo, Pull: github.Pull{Number: 2, Title: "Prices", Base: "main", Merged: &merged}})
	}
	k.s.Store.SaveRelease(store.Release{Repo: "acme/api", Name: "v1.0.0", At: merged.Add(-time.Hour)})
	if code, body := k.do("POST", "/api/worker/claim", `{"machine":"desk","version":"old7777","slots":0}`); code != http.StatusOK {
		t.Fatalf("claiming: %d %s", code, body)
	}

	var v struct {
		Deploys string `json:"deploys"`
		OnMerge bool   `json:"on_merge"`
		Pulls   []struct{ Number int }
		Running *struct {
			Commit, From string
			Since        *time.Time
			Workers      []struct{ Machine, Version string }
		}
	}
	code, body := k.do("GET", "/api/next/17tayyy/kamar", "")
	json.Unmarshal([]byte(body), &v)
	if code != http.StatusOK || !v.OnMerge || v.Deploys != "merge" || len(v.Pulls) != 0 || v.Running == nil || v.Running.Commit != "abc1234" ||
		v.Running.From != "update" || !v.Running.Since.Equal(installed) || len(v.Running.Workers) != 1 || v.Running.Workers[0].Version != "old7777" {
		t.Errorf("kamar's repository: %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/next/17tayyy/kamar/take", "{}"); code == http.StatusOK || !strings.Contains(body, "no release to prepare") {
		t.Errorf("taking kamar's release: %d %s", code, body)
	}

	v.Running, v.OnMerge, v.Pulls = nil, false, nil
	code, body = k.do("GET", "/api/next/acme/api", "")
	json.Unmarshal([]byte(body), &v)
	if code != http.StatusOK || v.OnMerge || v.Deploys != "tag" || v.Running != nil || len(v.Pulls) != 1 || v.Pulls[0].Number != 2 {
		t.Errorf("a repository with tags: %d %s", code, body)
	}

	code, body = k.do("POST", "/api/settings/repos/update", `{"source":"https://github.com/acme/api","base":"main","release":{"on_merge":true}}`)
	var s settingsView
	json.Unmarshal([]byte(body), &s)
	if code != http.StatusOK || !s.Repos[0].ShipsOnMerge || !s.Repos[1].ShipsOnMerge {
		t.Fatalf("turning on_merge on: %d %s", code, body)
	}
	if yaml, _ := os.ReadFile(k.s.Config.Path()); !strings.Contains(string(yaml), "on_merge: true") || strings.Count(string(yaml), "on_merge") != 1 {
		t.Errorf("kamar.yaml:\n%s", yaml)
	}
	if _, body := k.do("GET", "/api/next/acme/api", ""); !strings.Contains(body, `"on_merge":true`) || !strings.Contains(body, `"pulls":[]`) {
		t.Errorf("after turning it on: %s", body)
	}
}
