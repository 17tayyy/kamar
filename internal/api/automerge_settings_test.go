package api

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

func TestRepoAutoMergeThroughTheSettings(t *testing.T) {
	k := setup(t)
	k.pair()
	pull := store.Pull{Repo: "acme/api", TaskID: "t1", Pull: github.Pull{Number: 7, State: "open", HeadSHA: "abc"},
		Files: []github.File{{Path: "deploy/run.sh", Additions: 200, Deletions: 50}}}
	misses := func() []string {
		var codes []string
		for _, m := range watch.Assess(k.s.Store, k.s.Config.Get().Repos[0], pull).Missing {
			codes = append(codes, m.Code)
		}
		return codes
	}
	if v := watch.Assess(k.s.Store, k.s.Config.Get().Repos[0], pull); v.Mode != config.AutoMergeOff {
		t.Fatalf("before: %+v", v)
	}
	if got := misses(); slices.Contains(got, watch.MissProtected) || slices.Contains(got, watch.MissSize) {
		t.Fatalf("with the defaults it misses %v", got)
	}

	code, body := k.do("POST", "/api/settings/repos/update", `{"source":"/code/api","gates":["go test ./..."],"automerge":"safe","automerge_lines":200,"automerge_protected":[" deploy/** ",""]}`)
	var v settingsView
	json.Unmarshal([]byte(body), &v)
	if code != 200 || v.Repos[0].AutoMerge != "safe" || v.Repos[0].AutoMergeLines != 200 || !slices.Equal(v.Repos[0].AutoMergeProtected, []string{"deploy/**"}) {
		t.Fatalf("turning it on: %d %s", code, body)
	}
	if v.AutoMerge.Lines != config.DefaultAutoMergeLines || !slices.Equal(v.AutoMerge.Protected, config.DefaultProtected) {
		t.Errorf("defaults: %+v", v.AutoMerge)
	}
	yaml, _ := os.ReadFile(k.s.Config.Path())
	for _, want := range []string{"automerge: safe", "automerge_protected:\n      - deploy/**", "automerge_lines: 200"} {
		if !strings.Contains(string(yaml), want) {
			t.Errorf("kamar.yaml lacks %q:\n%s", want, yaml)
		}
	}
	if v := watch.Assess(k.s.Store, k.s.Config.Get().Repos[0], pull); v.Mode != config.AutoMergeSafe {
		t.Errorf("after turning it on: %+v", v)
	}
	if got := misses(); !slices.Contains(got, watch.MissProtected) || !slices.Contains(got, watch.MissSize) {
		t.Errorf("with its own paths and lines it misses %v", got)
	}

	// An app that does not send them leaves them as they are.
	k.do("POST", "/api/settings/repos/update", `{"source":"/code/api","base":"main"}`)
	if r := k.s.Config.Get().Repos[0]; !r.MergesSafe() || r.AutoMergeLines != 200 || r.Base != "main" {
		t.Errorf("an update without them: %+v", r)
	}

	// Turning it off, with the defaults back, leaves nothing of it in kamar.yaml.
	k.do("POST", "/api/settings/repos/update", `{"source":"/code/api","automerge":"off","automerge_lines":400,"automerge_protected":[]}`)
	if r := k.s.Config.Get().Repos[0]; r.MergesSafe() || r.AutoMergeLines != 0 || r.AutoMergeProtected != nil {
		t.Errorf("turning it off: %+v", r)
	}
	yaml, _ = os.ReadFile(k.s.Config.Path())
	if strings.Contains(string(yaml), "automerge") {
		t.Errorf("kamar.yaml still says automerge:\n%s", yaml)
	}
}

func TestRepoGatesLastRun(t *testing.T) {
	k := setup(t)
	k.pair()
	older, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "older"})
	k.s.Store.Finish(older.ID, store.Done, json.RawMessage(`{"Rounds":[{"Gates":[{"Gate":{"Name":"go"},"OK":true},{"Gate":{"Name":"lint"},"OK":true}]}]}`), "")
	newer, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "newer"})
	k.s.Store.Finish(newer.ID, store.Failed, json.RawMessage(`{"Rounds":[{"Gates":[{"Gate":{"Name":"go"},"OK":true}]},{"Gates":[{"Gate":{"Name":"go"},"OK":false},{"Gate":{"Name":"lint"},"OK":true,"Skipped":"the change touches none of web/**"}]},{}]}`), "")
	other, _ := k.s.Store.Add(store.Task{Source: "/code/web", Text: "elsewhere"})
	k.s.Store.Finish(other.ID, store.Done, json.RawMessage(`{"Rounds":[{"Gates":[{"Gate":{"Name":"go"},"OK":true}]}]}`), "")

	_, body := k.do("GET", "/api/settings", "")
	var v settingsView
	json.Unmarshal([]byte(body), &v)
	last := v.Repos[0].Last
	if g := last["go"]; g.OK || g.Task != newer.ID || g.At.IsZero() {
		t.Errorf("go: %+v", g)
	}
	if g := last["lint"]; !g.OK || g.Task != older.ID {
		t.Errorf("lint: %+v", g)
	}
}
