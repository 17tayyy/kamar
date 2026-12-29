package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

type workRead struct {
	Task *struct {
		ID     string `json:"id"`
		State  string `json:"state"`
		Rounds []struct {
			Number   int `json:"number"`
			Evidence []struct {
				Name string `json:"name"`
				URL  string `json:"url"`
			} `json:"evidence"`
			Review *struct {
				Approved bool `json:"approved"`
			} `json:"review"`
		} `json:"rounds"`
	} `json:"task"`
	Pull *struct {
		Pull  string `json:"pull"`
		State string `json:"state"`
		Brief *struct {
			Risks []struct {
				Level string `json:"level"`
			} `json:"risks"`
		} `json:"brief"`
	} `json:"pull"`
	Lines *struct {
		Additions int `json:"additions"`
		Deletions int `json:"deletions"`
	} `json:"lines"`
	Decisions *struct {
		Questions []struct {
			ID string `json:"id"`
		} `json:"questions"`
	} `json:"decisions"`
}

func (k *kit) work(id string) workRead {
	k.t.Helper()
	code, body := k.do("GET", "/api/work/"+id, "")
	var v workRead
	if err := json.Unmarshal([]byte(body), &v); code != http.StatusOK || err != nil {
		k.t.Fatalf("the work %s = %d %s", id, code, body)
	}
	return v
}

func TestAWorkComesWholeInOneAnswer(t *testing.T) {
	k := setupLists(t)
	k.s.Tools.Data = k.s.Data
	report := reportJSON(t, factory.Report{Rounds: []factory.Round{
		{Number: 1, Review: &factory.Review{Summary: "Not yet.", Findings: []factory.Finding{{File: "a.go", Severity: "major", Problem: "It loses the cart"}}}},
		{Number: 2, Evidence: []factory.EvidenceFile{{Name: "cart.png", Kind: "image", Size: 12}}, Review: &factory.Review{Summary: "Good."}},
	}})
	k.addRaw("00000001", store.Done, report, time.Now().Add(-time.Hour), map[string]any{"pr_number": 7, "pr_url": "https://github.com/acme/api/pull/7"})
	kept := factory.EvidenceDir(k.s.Data, "00000001", 2)
	if err := os.MkdirAll(kept, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kept, "cart.png"), []byte("a picture"), 0o600); err != nil {
		t.Fatal(err)
	}
	brief, err := json.Marshal(factory.Brief{Summary: "It keeps the cart.", Why: "It got lost.", Risks: []factory.BriefRisk{{Level: "high", What: "It moves the payments"}},
		Decisions: []factory.BriefDecision{{What: "The cart lives a month", Instead: "A week", Kind: "product"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := k.s.Store.SavePull(store.Pull{Repo: "acme/api", TaskID: "00000001", Pull: github.Pull{Number: 7, Title: "Keep the cart", State: "open", HeadSHA: "abc"},
		Files: []github.File{{Path: "a.go", Additions: 3}}}); err != nil {
		t.Fatal(err)
	}
	if err := k.s.Store.SetBrief("acme/api", 7, "abc", brief); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"00000001", "acme/api/7"} {
		v := k.work(id)
		if v.Task == nil || v.Task.ID != "00000001" || len(v.Task.Rounds) != 2 {
			t.Fatalf("%s: the task = %+v", id, v.Task)
		}
		if r := v.Task.Rounds[1]; r.Review == nil || !r.Review.Approved || len(r.Evidence) != 1 || r.Evidence[0].URL == "" {
			t.Errorf("%s: its last round = %+v", id, r)
		}
		if v.Pull == nil || v.Pull.Pull != "acme/api#7" || v.Pull.Brief == nil || v.Pull.Brief.Risks[0].Level != "high" {
			t.Errorf("%s: its pull request = %+v", id, v.Pull)
		}
		if v.Decisions == nil || len(v.Decisions.Questions) != 1 {
			t.Errorf("%s: its decisions = %+v", id, v.Decisions)
		}
	}
}

func TestAWorkIsSomeoneElsesPullRequestToo(t *testing.T) {
	k := setupLists(t)
	k.pull(9, "", "abc")
	if v := k.work("acme/api/9"); v.Task != nil || v.Pull == nil || v.Pull.State != "open" || v.Decisions != nil {
		t.Errorf("someone else's = %+v", v)
	}
}

func TestARunningWorkSaysItsLinesOnceItChangedSome(t *testing.T) {
	k := setupLists(t)
	k.addRaw("00000001", store.Running, "", time.Now(), nil)
	if v := k.work("00000001"); v.Lines != nil {
		t.Errorf("before it changes anything = %+v", v.Lines)
	}
	if err := k.s.Store.LiveChanges("00000001", json.RawMessage(`{"files":[{"path":"a.go","additions":3,"deletions":1}]}`)); err != nil {
		t.Fatal(err)
	}
	if v := k.work("00000001"); v.Lines == nil || v.Lines.Additions != 3 || v.Lines.Deletions != 1 {
		t.Errorf("once it changed some = %+v", v.Lines)
	}
	// What a round before left counts too, until its new run says its own.
	k.addRaw("00000002", store.Running, reportJSON(t, factory.Report{Changes: []repo.Change{{Path: "b.go", Additions: 2}}}), time.Now(), nil)
	if v := k.work("00000002"); v.Lines == nil || v.Lines.Additions != 2 {
		t.Errorf("after a round before = %+v", v.Lines)
	}
}

func TestAWorkWithNoPullRequestHasOnlyItsTask(t *testing.T) {
	k := setupLists(t)
	k.addRaw("00000001", store.Backlog, "", time.Now(), nil)
	// kamar has not read this one's pull request from GitHub yet.
	k.addRaw("00000002", store.Done, "", time.Now(), map[string]any{"pr_number": 8, "pr_url": "https://github.com/acme/api/pull/8"})
	for _, id := range []string{"00000001", "00000002"} {
		if v := k.work(id); v.Task == nil || v.Task.ID != id || v.Pull != nil {
			t.Errorf("%s = %+v", id, v)
		}
	}
	for _, id := range []string{"none", "acme/api/99"} {
		if code, body := k.do("GET", "/api/work/"+id, ""); code != http.StatusNotFound {
			t.Errorf("%s = %d %s", id, code, body)
		}
	}
}
