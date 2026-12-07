package api

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/store"
)

func TestLinkingTheIssueWithFixesIsASettingOfEachRepository(t *testing.T) {
	k := setup(t)
	k.pair()
	source := k.s.Config.Get().Repos[0].Source
	if ct := k.s.claimed(context.Background(), store.Task{Source: source}); ct.NoFixes || !k.s.Config.Get().Repos[0].LinksFixes() {
		t.Fatalf("by default a repository does not link its issues: %+v", ct)
	}
	if code, body := k.do("POST", "/api/settings/repos/update", `{"source":"`+source+`","fixes":false}`); code != 200 {
		t.Fatalf("turning it off: %d %s", code, body)
	}
	if yaml, _ := os.ReadFile(k.s.Config.Path()); !strings.Contains(string(yaml), "fixes: false") {
		t.Errorf("kamar.yaml does not say it:\n%s", yaml)
	}
	if ct := k.s.claimed(context.Background(), store.Task{Source: source}); !ct.NoFixes {
		t.Errorf("a computer that runs a task of it is not told: %+v", ct)
	}
	k.do("POST", "/api/settings/repos/update", `{"source":"`+source+`"}`)
	if r := k.s.Config.Get().Repos[0]; r.LinksFixes() {
		t.Errorf("an update without it turned it on: %+v", r.Fixes)
	}
	k.do("POST", "/api/settings/repos/update", `{"source":"`+source+`","fixes":true}`)
	if r := k.s.Config.Get().Repos[0]; !r.LinksFixes() || r.Fixes != nil {
		t.Errorf("turning it on again: %+v", r.Fixes)
	}
}

func TestMarkingARepositoryPublicIsASettingOfEachRepository(t *testing.T) {
	k := setup(t)
	k.pair()
	source := k.s.Config.Get().Repos[0].Source
	if ct := k.s.claimed(context.Background(), store.Task{Source: source}); ct.Public {
		t.Fatalf("by default a repository is marked public: %+v", ct)
	}
	if code, body := k.do("POST", "/api/settings/repos/update", `{"source":"`+source+`","public":true}`); code != 200 || !strings.Contains(body, `"public":true`) {
		t.Fatalf("marking it: %d %s", code, body)
	}
	if yaml, _ := os.ReadFile(k.s.Config.Path()); !strings.Contains(string(yaml), "public: true") {
		t.Errorf("kamar.yaml does not say it:\n%s", yaml)
	}
	if ct := k.s.claimed(context.Background(), store.Task{Source: source}); !ct.Public {
		t.Errorf("a computer that runs a task of it is not told: %+v", ct)
	}
	k.do("POST", "/api/settings/repos/update", `{"source":"`+source+`"}`)
	if !k.s.Config.Get().Repos[0].Public {
		t.Error("an update without it unmarked it")
	}
	k.do("POST", "/api/settings/repos/update", `{"source":"`+source+`","public":false}`)
	if r := k.s.Config.Get().Repos[0]; r.Public {
		t.Error("unmarking it did not")
	}
}

func TestAComputerRunsATaskWithTheRoundsOfTheSettings(t *testing.T) {
	k := setup(t)
	k.pair()
	source := k.s.Config.Get().Repos[0].Source
	if ct := k.s.claimed(context.Background(), store.Task{Source: source}); ct.Rounds != 2 {
		t.Fatalf("by default a computer is told %d rounds", ct.Rounds)
	}
	if code, body := k.do("POST", "/api/settings", `{"rounds":4}`); code != 200 {
		t.Fatalf("setting 4 rounds: %d %s", code, body)
	}
	if ct := k.s.claimed(context.Background(), store.Task{Source: source}); ct.Rounds != 4 {
		t.Errorf("a computer that runs a task is told %d rounds, not 4", ct.Rounds)
	}
	for _, body := range []string{`{"rounds":0}`, `{"rounds":11}`} {
		if code, _ := k.do("POST", "/api/settings", body); code != 400 {
			t.Errorf("%s: %d", body, code)
		}
	}
}
